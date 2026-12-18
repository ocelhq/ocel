package node

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/ocelhq/ocel/pkg/failure"
)

type program struct {
	file     string
	compiled []byte
}

var typeScriptExtension = regexp.MustCompile(`\.([cm]?)ts$`)

func isTypeScript(file string) bool { return typeScriptExtension.MatchString(file) }

func compile(appDir, entrypoint string, external *externals) (program, error) {
	bundle := external != nil
	file := filepath.Join(appDir, entrypoint)
	format := moduleFormat(appDir, entrypoint)
	var banner map[string]string
	if bundle && format == api.FormatESModule {
		banner = map[string]string{"js": `import { createRequire as __ocelRequire } from "node:module";
import { fileURLToPath as __ocelPath } from "node:url";
const require = __ocelRequire(import.meta.url), __filename = __ocelPath(import.meta.url), __dirname = __ocelPath(new URL(".", import.meta.url));`}
	}
	result := api.Build(api.BuildOptions{
		AbsWorkingDir: appDir,
		EntryPoints:   []string{file},
		Outfile:       typeScriptExtension.ReplaceAllString(file, ".${1}js"),
		Bundle:        true,
		Platform:      api.PlatformNode,
		Format:        format,
		Banner:        banner,
		Engines:       []api.Engine{{Name: api.EngineNode, Version: "24"}},
		Plugins:       []api.Plugin{resolvePackages(external)},
		LogLevel:      api.LogLevelSilent,
	})
	if len(result.Errors) > 0 {
		messages := api.FormatMessages(result.Errors, api.FormatMessagesOptions{})
		hint := buildHint
		if strings.HasPrefix(result.Errors[0].Text, "Could not resolve") {
			hint = "install missing packages and build workspace dependencies first"
		}
		return program{}, failure.New(failure.BuildFailed, "can't compile %s", entrypoint).WithHint("%s", hint).WithOutput(strings.Join(messages, ""))
	}
	if !bundle {
		return program{file: file}, nil
	}
	return program{file: result.OutputFiles[0].Path, compiled: result.OutputFiles[0].Contents}, nil
}

func moduleFormat(appDir, entrypoint string) api.Format {
	switch filepath.Ext(entrypoint) {
	case ".mts", ".mjs":
		return api.FormatESModule
	case ".cts", ".cjs":
		return api.FormatCommonJS
	}
	if nearestPackageIsModule(filepath.Dir(filepath.Join(appDir, entrypoint))) {
		return api.FormatESModule
	}
	return api.FormatCommonJS
}

func resolvePackages(external *externals) api.Plugin {
	bundle := external != nil
	type resolving struct{}
	var mu sync.Mutex
	return api.Plugin{Name: "runtime-packages", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: `^[^./]`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if _, ok := args.PluginData.(resolving); ok || args.Kind == api.ResolveEntryPoint {
				return api.OnResolveResult{}, nil
			}
			name := packageName.FindString(args.Path)
			if bundle && name == "fsevents" && strings.Contains(filepath.ToSlash(args.Importer), "/node_modules/") {
				return api.OnResolveResult{Path: args.Path, External: true}, nil
			}
			if bundle && !external.names[name] {
				return api.OnResolveResult{}, nil
			}
			found := b.Resolve(args.Path, api.ResolveOptions{Importer: args.Importer, ResolveDir: args.ResolveDir, Kind: args.Kind, PluginData: resolving{}})
			if len(found.Errors) > 0 || found.External {
				return api.OnResolveResult{}, nil
			}
			if bundle {
				mu.Lock()
				defer mu.Unlock()
				if err := external.add(name, args.ResolveDir); err != nil {
					return api.OnResolveResult{}, err
				}
			} else if !strings.Contains(filepath.ToSlash(found.Path), "/node_modules/") {
				return api.OnResolveResult{}, nil
			}
			return api.OnResolveResult{Path: args.Path, External: true}, nil
		})
	}}
}
