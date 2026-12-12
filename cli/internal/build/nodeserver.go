package build

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/ocelhq/ocel/cli/internal/source"
)

//go:embed nodeserver_prelude.mjs
var nodeServerPrelude string

func NodeServer(library string, candidates []string) Builder {
	return func(ctx context.Context, in Input) error {
		if err := runBuildScript(ctx, in.AppDir, in.Log); err != nil {
			return err
		}
		dir, err := source.Read(in.AppDir)
		if err != nil {
			return err
		}
		entry, err := findEntrypoint(dir, in.Entrypoint, library, candidates)
		if err != nil {
			return err
		}
		fmt.Fprintf(in.Log, "Entrypoint: %s\n", entry.file)
		if len(entry.alternatives) > 0 {
			fmt.Fprintf(in.Log, "Also found %s; set \"entrypoint\" for the app in ocel.json to use another\n", strings.Join(entry.alternatives, ", "))
		}
		return bundleNodeServer(in.AppDir, entry.file, in.OutputDir)
	}
}

func bundleNodeServer(appDir, entrypoint, outputDir string) error {
	importPath := "./" + filepath.ToSlash(filepath.Clean(entrypoint))
	result := api.Build(api.BuildOptions{
		AbsWorkingDir: appDir,
		Stdin: &api.StdinOptions{
			Contents:   fmt.Sprintf("import * as app from %q;\n__ocelServe(app, %q);\n", importPath, entrypoint),
			ResolveDir: appDir,
			Sourcefile: "ocel-entry.js",
		},
		Outfile:  filepath.Join(outputDir, outputEntry),
		Write:    true,
		Bundle:   true,
		Platform: api.PlatformNode,
		Format:   api.FormatESModule,
		Engines:  []api.Engine{{Name: api.EngineNode, Version: "24"}},
		Banner:   map[string]string{"js": nodeServerPrelude},
		LogLevel: api.LogLevelSilent,
	})
	if len(result.Errors) > 0 {
		messages := api.FormatMessages(result.Errors, api.FormatMessagesOptions{})
		return errors.New("bundle " + entrypoint + "\n" + strings.Join(messages, ""))
	}
	return nil
}
