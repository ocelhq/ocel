package main

import (
	"encoding/json"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/ocelhq/ocel/"

func TestImports(t *testing.T) {
	t.Run("go one way", func(t *testing.T) {
		cmd := exec.Command("go", "list", "-json=ImportPath,Imports,TestImports,XTestImports", module+"...")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for decoder := json.NewDecoder(strings.NewReader(string(out))); ; seen++ {
			var found struct {
				ImportPath                         string
				Imports, TestImports, XTestImports []string
			}
			if err := decoder.Decode(&found); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			for _, imported := range slices.Concat(found.Imports, found.TestImports, found.XTestImports) {
				if why := refuseImport(found.ImportPath, imported); why != "" {
					t.Errorf("%s imports %s: %s", found.ImportPath, imported, why)
				}
			}
		}
		if seen == 0 {
			t.Fatal("go list found no packages")
		}
	})
}

func refuseImport(from, to string) string {
	from, to = strings.TrimPrefix(from, module), strings.TrimPrefix(to, module)
	fromArea, _, _ := strings.Cut(from, "/")
	toArea, _, _ := strings.Cut(to, "/")
	switch {
	case fromArea == "pkg" && (toArea == "cli" || toArea == "platform"):
		return "pkg is shared by everything and imports only itself"
	case fromArea == "packages" && slices.Contains([]string{"cli", "pkg", "platform"}, toArea):
		return "packages hold JavaScript and the Go that embeds it"
	case fromArea == "platform" && toArea == "cli":
		return "a platform never depends on the CLI"
	case fromArea == "platform" && toArea == "platform" && vendor(from) != vendor(to):
		return "platforms never import each other"
	case strings.HasPrefix(to, "github.com/aws/") && !strings.HasPrefix(from, "platform/aws"):
		return "only platform/aws talks to AWS"
	}
	return ""
}

func vendor(path string) string { return strings.Split(path, "/")[1] }

func TestRefuseImport(t *testing.T) {
	for _, pair := range [][2]string{
		{module + "pkg/provider", module + "platform/aws"},
		{module + "platform/aws", module + "cli/internal/deploy"},
		{module + "platform/gcp", module + "platform/aws/naming"},
		{module + "packages/node-tracer", module + "pkg/failure"},
		{module + "cli/internal/deploy", "github.com/aws/aws-sdk-go-v2/aws"},
	} {
		if refuseImport(pair[0], pair[1]) == "" {
			t.Errorf("%s may import %s", pair[0], pair[1])
		}
	}
}
