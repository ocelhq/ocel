package node

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/ocelhq/ocel/cli/internal/clierror"
)

type program struct {
	file     string
	compiled []byte
}

var typeScriptExtension = regexp.MustCompile(`\.([cm]?)ts$`)

func isTypeScript(file string) bool { return typeScriptExtension.MatchString(file) }

func compile(appDir, entrypoint string) (program, error) {
	file := filepath.Join(appDir, entrypoint)
	result := api.Build(api.BuildOptions{
		AbsWorkingDir: appDir,
		EntryPoints:   []string{file},
		Outfile:       typeScriptExtension.ReplaceAllString(file, ".${1}js"),
		Bundle:        true,
		Platform:      api.PlatformNode,
		Format:        moduleFormat(appDir, entrypoint),
		Engines:       []api.Engine{{Name: api.EngineNode, Version: "24"}},
		Plugins:       []api.Plugin{leaveInstalledPackagesOut(appDir)},
		LogLevel:      api.LogLevelSilent,
	})
	if len(result.Errors) > 0 {
		messages := api.FormatMessages(result.Errors, api.FormatMessagesOptions{})
		return program{}, clierror.New(clierror.BuildFailed, "can't compile %s\n%s", entrypoint, strings.TrimSpace(strings.Join(messages, "")))
	}
	return program{file: result.OutputFiles[0].Path, compiled: result.OutputFiles[0].Contents}, nil
}

func moduleFormat(appDir, entrypoint string) api.Format {
	switch {
	case strings.HasSuffix(entrypoint, ".mts"):
		return api.FormatESModule
	case strings.HasSuffix(entrypoint, ".cts"):
		return api.FormatCommonJS
	case nearestPackageIsModule(filepath.Dir(filepath.Join(appDir, entrypoint))):
		return api.FormatESModule
	default:
		return api.FormatCommonJS
	}
}

func leaveInstalledPackagesOut(appDir string) api.Plugin {
	type resolving struct{}

	return api.Plugin{Name: "leave-installed-packages-out", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: `^[^./]`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if _, ok := args.PluginData.(resolving); ok || args.Kind == api.ResolveEntryPoint {
				return api.OnResolveResult{}, nil
			}
			resolve := func(from string) api.ResolveResult {
				return b.Resolve(args.Path, api.ResolveOptions{Importer: args.Importer, ResolveDir: from, Kind: args.Kind, PluginData: resolving{}})
			}
			found := resolve(args.ResolveDir)
			if len(found.Errors) > 0 || found.External {
				return api.OnResolveResult{Path: args.Path, External: true}, nil
			}
			installed := strings.Contains(filepath.ToSlash(found.Path), "/node_modules/")
			if installed && resolve(appDir).Path == found.Path {
				return api.OnResolveResult{Path: args.Path, External: true}, nil
			}
			return api.OnResolveResult{Path: found.Path, Namespace: found.Namespace}, nil
		})
	}}
}
