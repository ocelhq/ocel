package node

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/ocelhq/ocel/pkg/failure"
)

type program struct {
	file     string
	compiled []byte
	external []string
}

var typeScriptExtension = regexp.MustCompile(`\.([cm]?)ts$`)

func isTypeScript(file string) bool { return typeScriptExtension.MatchString(file) }

func compile(appDir, entrypoint string, external externals) (program, error) {
	bundle := external != nil
	file := filepath.Join(appDir, entrypoint)
	format := moduleFormat(appDir, entrypoint)
	var banner, define map[string]string
	if bundle && format == api.FormatESModule {
		banner = map[string]string{"js": `const require = (await import("node:module")).createRequire(import.meta.url);`}
		define = map[string]string{"__dirname": "import.meta.dirname", "__filename": "import.meta.filename"}
	}
	resolved := map[string]string{}
	result := api.Build(api.BuildOptions{
		AbsWorkingDir: appDir,
		EntryPoints:   []string{file},
		Outfile:       typeScriptExtension.ReplaceAllString(file, ".${1}js"),
		Bundle:        true,
		Platform:      api.PlatformNode,
		Format:        format,
		Banner:        banner,
		Define:        define,
		Engines:       []api.Engine{{Name: api.EngineNode, Version: "24"}},
		Plugins:       []api.Plugin{resolvePackages(external, resolved)},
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
	for manifest, name := range resolved {
		if err := external.add(name, manifest); err != nil {
			return program{}, err
		}
	}
	return program{
		file:     result.OutputFiles[0].Path,
		compiled: result.OutputFiles[0].Contents,
		external: external.excludedFromBundleTrace(),
	}, nil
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

func resolvePackages(external externals, resolved map[string]string) api.Plugin {
	bundle := external != nil
	type resolving struct{}
	var mu sync.Mutex
	loaders := map[string]bool{}
	return api.Plugin{Name: "runtime-packages", Setup: func(b api.PluginBuild) {
		if bundle {
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
				for part := range strings.SplitSeq(filepath.ToSlash(args.Path), "/") {
					if privateName.MatchString(strings.ToLower(part)) {
						return api.OnLoadResult{}, fmt.Errorf("cannot bundle private file %s", args.Path)
					}
				}
				return api.OnLoadResult{}, nil
			})
		}
		b.OnResolve(api.OnResolveOptions{Filter: `^[^./]`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if _, ok := args.PluginData.(resolving); ok || args.Kind == api.ResolveEntryPoint {
				return api.OnResolveResult{}, nil
			}
			name := packageName.FindString(args.Path)
			if bundle && slices.Contains(macOSOnly, name) && strings.Contains(filepath.ToSlash(args.Importer), nodeModules) {
				return api.OnResolveResult{Path: args.Path, External: true}, nil
			}
			found := b.Resolve(args.Path, api.ResolveOptions{Importer: args.Importer, ResolveDir: args.ResolveDir, Kind: args.Kind, PluginData: resolving{}})
			if len(found.Errors) > 0 || found.External {
				return api.OnResolveResult{}, nil
			}
			owner, root := owningPackage(found.Path)
			if owner == "" {
				return api.OnResolveResult{}, nil
			}
			if bundle {
				if owner != name {
					return api.OnResolveResult{}, nil
				}
				manifest := filepath.Join(root, "package.json")
				mu.Lock()
				defer mu.Unlock()
				if !external.includes(name) && filepath.Ext(found.Path) != ".node" {
					if _, seen := loaders[root]; !seen {
						loaders[root] = loadsTargetBinding(manifest, name)
					}
					if !loaders[root] {
						return api.OnResolveResult{}, nil
					}
				}
				resolved[manifest] = name
			}
			return api.OnResolveResult{Path: args.Path, External: true}, nil
		})
	}}
}

func loadsTargetBinding(manifest, name string) bool {
	var pkg packageManifest
	if readJSON(manifest, &pkg) != nil || pkg.Name != name || !pkg.compatible() {
		return false
	}
	for dep := range pkg.OptionalDependencies {
		if targetBinding.MatchString(dep) {
			return true
		}
	}
	return false
}
