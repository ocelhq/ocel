//go:build aws

package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws"
	"github.com/ocelhq/ocel/platform/aws/awstest"
)

func TestDeploy(t *testing.T) {
	t.Run("apps deploy to AWS", func(t *testing.T) {
		ocel, err := filepath.Abs("../bin/ocel")
		if err != nil {
			t.Fatal(err)
		}
		awstest.DeleteBucketIfCreatedHere(t)

		for _, app := range []struct {
			name, dir, message string
			install            []string
			also               func(t *testing.T, url string)
		}{
			{name: "express", dir: ".", message: "src/message.ts", install: []string{"npm", "ci"}},
			{name: "hono", dir: ".", message: "src/message.ts", install: []string{"npm", "ci"}},
			{name: "nest", dir: ".", message: "src/message.ts", install: []string{"npm", "ci"}},
			{name: "monorepo", dir: "apps/api", message: "packages/greeting/message.ts", install: []string{"pnpm", "install", "--frozen-lockfile"}, also: servesAnImage},
		} {
			t.Run(app.name, func(t *testing.T) {
				root := filepath.Join(t.TempDir(), app.name)
				if err := os.CopyFS(root, os.DirFS(filepath.Join("apps", app.name))); err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(root, app.dir)
				useNewProject(t, dir, app.name)
				run(t, root, app.install...)

				url := run(t, dir, ocel, "deploy")
				wantBody(t, url+"/", "one")
				servesHTTP(t, url)
				if app.also != nil {
					app.also(t, url)
				}

				write(t, filepath.Join(root, app.message), `export const message: string = "two";`)
				if again := run(t, dir, ocel, "deploy"); again != url {
					t.Errorf("the URL moved from %s to %s", url, again)
				}
				wantBody(t, url+"/", "two")
			})
		}
	})
}

func useNewProject(t *testing.T, dir, app string) {
	t.Helper()
	name := fmt.Sprintf("test-%s-%d", app, time.Now().Unix())
	config, err := json.Marshal(map[string]string{"provider": "aws", "name": name})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "ocel.json"), string(config))

	p, err := aws.Open(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		app := provider.AppID{Project: provider.ProjectID{Name: name, Environment: "production"}, Name: name}
		if err := p.DestroyApp(context.Background(), app); err != nil {
			t.Error(err)
		}
	})
}

func servesHTTP(t *testing.T, url string) {
	t.Helper()
	wantBody(t, url+"/echo/a%2Fb/c%20d?q=1&q=2", "/echo/a%2Fb/c%20d?q=1&q=2")

	const threeMegabytes = 3 << 20
	sent := send(t, http.MethodPost, url+"/length", bytes.NewReader(make([]byte, threeMegabytes)))
	if got := body(t, sent); got != fmt.Sprint(threeMegabytes) {
		t.Errorf("the app received %s bytes, want %d", got, threeMegabytes)
	}

	if cookies := send(t, http.MethodGet, url+"/cookies", nil); cookies.StatusCode != http.StatusNoContent || len(cookies.Cookies()) != 2 {
		t.Errorf("/cookies answered %s with %v", cookies.Status, cookies.Cookies())
	}
	if missing := send(t, http.MethodGet, url+"/missing", nil); missing.StatusCode != http.StatusNotFound {
		t.Errorf("/missing answered %s", missing.Status)
	}

	stream := send(t, http.MethodGet, url+"/stream", nil)
	started, first := time.Now(), make([]byte, len("first\n"))
	if _, err := io.ReadFull(stream.Body, first); err != nil || time.Since(started) > time.Second {
		t.Errorf("read %q after %s, %v", first, time.Since(started), err)
	}
	if rest := body(t, stream); rest != "second\n" || time.Since(started) < time.Second {
		t.Errorf("then read %q after %s", rest, time.Since(started))
	}
}

func servesAnImage(t *testing.T, url string) {
	t.Helper()
	if got := body(t, send(t, http.MethodGet, url+"/image", nil)); !strings.HasPrefix(got, "\x89PNG") {
		t.Errorf("/image answered %.200q", got)
	}
}

func wantBody(t *testing.T, url, want string) {
	t.Helper()
	if got := body(t, send(t, http.MethodGet, url, nil)); got != want {
		t.Errorf("%s answered %.200q, want %q", url, got, want)
	}
}

func send(t *testing.T, method, url string, content io.Reader) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, content)
	if err != nil {
		t.Fatal(err)
	}
	if content != nil {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return response
}

func body(t *testing.T, response *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func run(t *testing.T, dir string, command ...string) (stdout string) {
	t.Helper()
	var out, log bytes.Buffer
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &out, &log
	err := cmd.Run()
	t.Logf("%s\n%s", strings.Join(command, " "), log.String())
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return strings.TrimSpace(out.String())
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
