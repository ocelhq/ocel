package buildoutput

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	configFile         = "config.json"
	FunctionConfigFile = ".vc-config.json"

	RuntimeNode24 = "nodejs24.x"

	version = 3
)

type Function struct {
	Runtime          string `json:"runtime"`
	Handler          string `json:"handler"`
	LauncherType     string `json:"launcherType,omitempty"`
	WorkingDirectory string `json:"workingDirectory,omitempty"`
}

type config struct {
	Version int     `json:"version"`
	Routes  []route `json:"routes"`
}

type route struct {
	Source      string `json:"src"`
	Destination string `json:"dest"`
}

func FunctionDir(dir string) string {
	return filepath.Join(dir, "functions", "index.func")
}

func Write(dir string, function Function) error {
	if err := writeJSON(filepath.Join(FunctionDir(dir), FunctionConfigFile), function); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, configFile), config{
		Version: version,
		Routes:  []route{{Source: "/.*", Destination: "/index"}},
	})
}

func Read(dir string) (Function, error) {
	var cfg config
	if err := readJSON(filepath.Join(dir, configFile), &cfg); err != nil {
		return Function{}, err
	}
	if cfg.Version != version {
		return Function{}, fmt.Errorf("build output version is %d, want %d", cfg.Version, version)
	}

	var function Function
	if err := readJSON(filepath.Join(FunctionDir(dir), FunctionConfigFile), &function); err != nil {
		return Function{}, err
	}
	for _, path := range []string{function.Handler, filepath.Join(function.WorkingDirectory, ".")} {
		if !filepath.IsLocal(filepath.FromSlash(path)) {
			return Function{}, fmt.Errorf("build output names %q, which is outside the function", path)
		}
	}
	if _, err := os.Stat(filepath.Join(FunctionDir(dir), filepath.FromSlash(function.Handler))); err != nil {
		return Function{}, fmt.Errorf("build output has no handler: %w", err)
	}
	return function, nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func readJSON(path string, value any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read build output: %w", err)
	}
	if err := json.Unmarshal(raw, value); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}
