package buildoutput

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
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
	MaxDuration      int    `json:"maxDuration,omitempty"`

	Links map[string]string `json:"links,omitempty"`
}

type Output struct {
	Function Function
	Static   []StaticFile
	Edge     *Edge
}

type Edge struct {
	Immutable      []string          `json:"immutable"`
	Shared         []string          `json:"shared"`
	Never          []Rule            `json:"never"`
	VaryBy         []string          `json:"varyBy"`
	AlsoVary       []RequestParts    `json:"alsoVary"`
	PrivateCookies []string          `json:"privateCookies"`
	Release        ReleaseParameters `json:"release"`
}

type RequestParts struct {
	Path   string   `json:"path"`
	Query  []string `json:"query"`
	Accept []string `json:"accept"`
}

type ReleaseParameters struct {
	Header string `json:"header"`
	Query  string `json:"query"`
}

type Rule struct {
	Path    string      `json:"path"`
	Has     []Condition `json:"has,omitempty"`
	Missing []Condition `json:"missing,omitempty"`
}

type Condition struct {
	Type  string `json:"type"`
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
}

type StaticFile struct {
	Path        string
	ContentType string
}

type config struct {
	Version   int                 `json:"version"`
	Routes    []route             `json:"routes"`
	Overrides map[string]override `json:"overrides,omitempty"`
	Edge      *Edge               `json:"edge,omitempty"`
}

type override struct {
	ContentType string `json:"contentType"`
}

type route struct {
	Source      string `json:"src"`
	Destination string `json:"dest"`
}

func FunctionDir(dir string) string {
	return filepath.Join(dir, "functions", "index.func")
}

func StaticDir(dir string) string {
	return filepath.Join(dir, "static")
}

func CacheDir(dir string) string {
	return filepath.Join(dir, "cache")
}

func Write(dir string, output Output) error {
	if err := writeJSON(filepath.Join(FunctionDir(dir), FunctionConfigFile), output.Function); err != nil {
		return err
	}
	overrides := map[string]override{}
	for _, file := range output.Static {
		overrides[file.Path] = override{ContentType: file.ContentType}
	}
	return writeJSON(filepath.Join(dir, configFile), config{
		Version:   version,
		Routes:    []route{{Source: "/.*", Destination: "/index"}},
		Overrides: overrides,
		Edge:      output.Edge,
	})
}

func Read(dir string) (Output, error) {
	var cfg config
	if err := readJSON(filepath.Join(dir, configFile), &cfg); err != nil {
		return Output{}, err
	}
	if cfg.Version != version {
		return Output{}, fmt.Errorf("build output version is %d, want %d", cfg.Version, version)
	}

	output := Output{Edge: cfg.Edge}
	function := &output.Function
	if err := readJSON(filepath.Join(FunctionDir(dir), FunctionConfigFile), function); err != nil {
		return Output{}, err
	}
	for _, name := range []string{function.Handler, filepath.Join(function.WorkingDirectory, ".")} {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return Output{}, fmt.Errorf("build output names %q, which is outside the function", name)
		}
	}
	for link, target := range function.Links {
		if !filepath.IsLocal(filepath.FromSlash(link)) || !filepath.IsLocal(filepath.FromSlash(path.Join(path.Dir(link), target))) {
			return Output{}, fmt.Errorf("build output links %q to %q, which is outside the function", link, target)
		}
	}
	if _, err := os.Stat(filepath.Join(FunctionDir(dir), filepath.FromSlash(function.Handler))); err != nil {
		return Output{}, fmt.Errorf("build output has no handler: %w", err)
	}

	for _, path := range slices.Sorted(maps.Keys(cfg.Overrides)) {
		local := filepath.FromSlash(path)
		if !filepath.IsLocal(local) {
			return Output{}, fmt.Errorf("build output names %q, which is outside its static files", path)
		}
		if _, err := os.Stat(filepath.Join(StaticDir(dir), local)); err != nil {
			return Output{}, fmt.Errorf("build output is missing a static file: %w", err)
		}
		output.Static = append(output.Static, StaticFile{Path: path, ContentType: cfg.Overrides[path].ContentType})
	}
	return output, nil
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
