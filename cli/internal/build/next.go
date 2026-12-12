package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

func Next(ctx context.Context, in Input) error {
	if in.Entrypoint != "" {
		return errors.New("Next.js has no entrypoint; remove \"entrypoint\" from the app in ocel.json")
	}

	nextDir := filepath.Join(in.AppDir, ".next")
	standalone := filepath.Join(nextDir, "standalone")
	if err := os.RemoveAll(standalone); err != nil {
		return err
	}

	if err := runBuildScript(ctx, in.AppDir, in.Log, "NEXT_PRIVATE_STANDALONE=1"); err != nil {
		return err
	}
	if _, err := os.Stat(standalone); errors.Is(err, fs.ErrNotExist) {
		return errors.New(`the build wrote no .next/standalone; "build" in package.json must run "next build", and next.config must not set "output" or "distDir"`)
	}

	relativeAppDir, err := readRelativeAppDir(nextDir)
	if err != nil {
		return err
	}
	serverDir := filepath.Join(in.OutputDir, relativeAppDir)
	for _, copied := range []struct{ from, to string }{
		{standalone, in.OutputDir},
		{filepath.Join(nextDir, "static"), filepath.Join(serverDir, ".next", "static")},
		{filepath.Join(in.AppDir, "public"), filepath.Join(serverDir, "public")},
	} {
		if err := copyDir(copied.from, copied.to); err != nil {
			return err
		}
	}

	server := "./" + path.Join(filepath.ToSlash(relativeAppDir), "server.js")
	entry := fmt.Sprintf("process.env.HOSTNAME = \"0.0.0.0\";\nawait import(%q);\n", server)
	return os.WriteFile(filepath.Join(in.OutputDir, outputEntry), []byte(entry), 0o644)
}

func readRelativeAppDir(nextDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(nextDir, "required-server-files.json"))
	if err != nil {
		return "", err
	}
	var files struct {
		RelativeAppDir string `json:"relativeAppDir"`
	}
	if err := json.Unmarshal(raw, &files); err != nil {
		return "", fmt.Errorf("required-server-files.json: %w", err)
	}
	return files.RelativeAppDir, nil
}

func copyDir(from, to string) error {
	if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return os.CopyFS(to, os.DirFS(from))
}
