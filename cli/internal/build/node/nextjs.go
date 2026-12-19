package node

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/source"
	nextjsadapter "github.com/ocelhq/ocel/packages/nextjs-adapter"
	nextjsruntime "github.com/ocelhq/ocel/packages/nextjs-runtime"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
)

const (
	oldestNextjsMajor = 16
	oldestNextjsMinor = 2
)

type nextjsBuild struct {
	Root        string   `json:"root"`
	RuntimeDir  string   `json:"runtimeDir"`
	Files       []string `json:"files"`
	StaticFiles []struct {
		File string `json:"file"`
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"staticFiles"`
	MaxDuration int               `json:"maxDuration"`
	Edge        *buildoutput.Edge `json:"edge"`

	app []byte
}

type nextjsRefusal struct {
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

func Nextjs() build.Builder { return buildNextjs }

func buildNextjs(ctx context.Context, in build.Input) (buildoutput.Output, error) {
	ws, err := findWorkspace(in.AppDir, "next")
	if err != nil {
		return buildoutput.Output{}, err
	}
	dir, err := source.Read(in.AppDir)
	if err != nil {
		return buildoutput.Output{}, err
	}
	if err := checkNextjsCanBuild(dir, in.Entrypoint); err != nil {
		return buildoutput.Output{}, err
	}
	built, err := runNextjsBuild(ctx, in, ws.manager)
	if err != nil {
		return buildoutput.Output{}, err
	}
	external, err := configuredExternals(dir)
	if err != nil {
		return buildoutput.Output{}, err
	}
	built.Files, err = external.nextjsFiles(built.Files)
	if err != nil {
		return buildoutput.Output{}, err
	}
	if err := install(ctx, in, external); err != nil {
		return buildoutput.Output{}, err
	}
	return writeNextjs(in, built)
}

func (e externals) nextjsFiles(files []string) ([]string, error) {
	compatible := map[string]bool{"": true}
	kept := files[:0]
	for _, file := range files {
		_, root := owningPackage(file)
		if _, seen := compatible[root]; !seen {
			var pkg struct{ OS, CPU, Libc platformList }
			if err := readJSON(filepath.Join(root, "package.json"), &pkg); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			compatible[root] = pkg.OS.allows("linux") && pkg.CPU.allows("arm64") && pkg.Libc.allows("glibc")
		}
		if compatible[root] {
			kept = append(kept, file)
		}
	}
	return e.filterTrace(kept, nativeExternals)
}

type platformList []string

func (p *platformList) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*p = platformList{value}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(p))
}

func (p platformList) allows(target string) bool {
	if len(p) == 1 && p[0] == "any" {
		return true
	}
	restricted, matched := false, false
	for _, value := range p {
		if value == "!"+target {
			return false
		}
		if !strings.HasPrefix(value, "!") {
			restricted = true
			matched = matched || value == target
		}
	}
	return !restricted || matched
}

func checkNextjsCanBuild(dir source.Dir, entrypoint string) error {
	if entrypoint != "" {
		return failure.New(failure.InvalidConfig, "\"entrypoint\" in ocel.json doesn't apply to a Next.js app").WithHint("remove it")
	}
	if dir.Package.Scripts["build"] == "" {
		return failure.New(failure.BuildFailed, "package.json has no \"build\" script").WithHint("add \"build\": \"next build\" to its scripts")
	}
	installed, _ := findUp(dir.Path, filepath.Join("node_modules", "next", "package.json"))
	raw, err := os.ReadFile(filepath.Join(installed, "node_modules", "next", "package.json"))
	if err != nil {
		return err
	}
	var next struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	if !isNextjsSupported(next.Version) {
		return failure.New(failure.FrameworkUnsupported, "Next.js %s is too old; ocel needs %d.%d or newer", next.Version, oldestNextjsMajor, oldestNextjsMinor).
			WithHint("upgrade it with npx next upgrade")
	}
	return nil
}

func isNextjsSupported(version string) bool {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 3 {
		return false
	}
	major, majorErr := strconv.Atoi(parts[0])
	minor, minorErr := strconv.Atoi(parts[1])
	if majorErr != nil || minorErr != nil {
		return false
	}
	return major > oldestNextjsMajor || major == oldestNextjsMajor && minor >= oldestNextjsMinor
}

func runNextjsBuild(ctx context.Context, in build.Input, manager string) (nextjsBuild, error) {
	script, err := nextjsadapter.Script()
	if err != nil {
		return nextjsBuild{}, err
	}
	dir, err := os.MkdirTemp("", "ocel-nextjs-")
	if err != nil {
		return nextjsBuild{}, err
	}
	defer os.RemoveAll(dir)
	adapter := filepath.Join(dir, "adapter.mjs")
	if err := os.WriteFile(adapter, script, 0o600); err != nil {
		return nextjsBuild{}, err
	}

	if err := runBuildScript(ctx, in, manager, "NEXT_ADAPTER_PATH="+adapter, "OCEL_NEXTJS_BUILD_DIR="+dir, "OCEL_NEXTJS_CACHE_DIR="+in.CacheDir, "NEXT_DEPLOYMENT_ID="+in.Release); err != nil {
		var refusal nextjsRefusal
		if readJSON(filepath.Join(dir, "refusal.json"), &refusal) == nil {
			return nextjsBuild{}, failure.New(failure.FrameworkUnsupported, "%s", refusal.Message).WithHint("%s", refusal.Hint)
		}
		return nextjsBuild{}, err
	}

	var built nextjsBuild
	err = readJSON(filepath.Join(dir, "build.json"), &built)
	if errors.Is(err, fs.ErrNotExist) {
		return nextjsBuild{}, failure.New(failure.BuildFailed, "the build script didn't build this app for ocel").
			WithHint("make sure it runs \"next build\", and remove adapterPath from the Next.js config")
	}
	if err != nil {
		return nextjsBuild{}, err
	}
	built.app, err = os.ReadFile(filepath.Join(dir, "app.json"))
	return built, err
}

func writeNextjs(in build.Input, built nextjsBuild) (buildoutput.Output, error) {
	links, err := copyFiles(built.Files, built.Root, in.FunctionDir)
	if err != nil {
		return buildoutput.Output{}, err
	}
	server, err := nextjsruntime.Server()
	if err != nil {
		return buildoutput.Output{}, err
	}
	runtimeDir := filepath.Join(in.FunctionDir, filepath.FromSlash(built.RuntimeDir))
	if err := writeFile(filepath.Join(runtimeDir, "app.json"), built.app); err != nil {
		return buildoutput.Output{}, err
	}
	if err := writeFile(filepath.Join(runtimeDir, "server.mjs"), server); err != nil {
		return buildoutput.Output{}, err
	}

	output := buildoutput.Output{Function: nodeFunction(filepath.Join(built.RuntimeDir, "server.mjs"), relative(built.Root, in.AppDir))}
	output.Function.Links = links
	output.Function.MaxDuration = built.MaxDuration
	output.Edge = built.Edge
	for _, file := range built.StaticFiles {
		if err := copyFile(file.File, filepath.Join(in.StaticDir, filepath.FromSlash(file.Path))); err != nil {
			return buildoutput.Output{}, err
		}
		output.Static = append(output.Static, buildoutput.StaticFile{Path: file.Path, ContentType: file.Type})
	}
	return output, nil
}

func readJSON(path string, value any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}
