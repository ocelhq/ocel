package node

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/pkg/failure"
)

func TestInstall(t *testing.T) {
	t.Run("a missing optional target binding fails the build before caching the installation", func(t *testing.T) {
		for _, tc := range []struct {
			name, external string
			packages       map[string]string
		}{
			{"a transitive loader has no binding tarball", "wrapper", map[string]string{"wrapper": "1.2.3", "libsql": "1.2.3", "@libsql/linux-arm64-gnu": "1.2.3"}},
			{"the registry has no binding metadata", "libsql", map[string]string{"libsql": "1.2.3"}},
			{"the registry has no binding tarball", "libsql", map[string]string{"libsql": "1.2.3", "@libsql/linux-arm64-gnu": "1.2.3"}},
			{"the binding is imported directly", "@libsql/linux-arm64-gnu", map[string]string{"@libsql/linux-arm64-gnu": "1.2.3"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				registry := serveRegistry(t, tc.packages, "@libsql/linux-arm64-gnu")
				t.Setenv("npm_config_registry", registry)
				t.Setenv("npm_config_cache", t.TempDir())
				t.Setenv("npm_config_fetch_retries", "0")
				in := build.Input{AppDir: t.TempDir(), FunctionDir: t.TempDir()}
				err := install(t.Context(), in, map[string]string{tc.external: "1.2.3"})
				var f *failure.Error
				if !errors.As(err, &f) || f.Code != failure.NativeModuleIncompatible || !strings.Contains(f.Message, "@libsql/linux-arm64-gnu") {
					t.Fatalf("got %v, want a missing binding error", err)
				}
				entries, err := os.ReadDir(filepath.Join(in.AppDir, ".ocel", "cache", "linux-arm64"))
				if err != nil || len(entries) != 0 {
					t.Fatalf("unexpected cache entries %v: %v", entries, err)
				}
			})
		}
	})
	t.Run("missing optional features and bindings for other platforms do not block installation", func(t *testing.T) {
		versions := map[string]string{"optional-peer": "1.0.0"}
		t.Setenv("npm_config_registry", serveRegistry(t, versions))
		t.Setenv("npm_config_cache", t.TempDir())
		t.Setenv("npm_config_fetch_retries", "0")
		if err := install(t.Context(), build.Input{AppDir: t.TempDir(), FunctionDir: t.TempDir()}, versions); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("concurrent cold builds reuse the same complete installation", func(t *testing.T) {
		versions := map[string]string{"driver": "1.2.3"}
		registry := serveRegistry(t, map[string]string{"driver": "1.2.3", "@driver/linux-arm64": "1.2.3"})
		var requests atomic.Int32
		ready := make(chan struct{})
		gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/driver" {
				if requests.Add(1) == 2 {
					close(ready)
				}
				select {
				case <-ready:
				case <-time.After(15 * time.Second):
					http.Error(w, "second build did not reach the registry", http.StatusRequestTimeout)
					return
				}
			}
			http.Redirect(w, r, registry+r.URL.RequestURI(), http.StatusFound)
		}))
		defer gate.Close()
		t.Setenv("npm_config_registry", gate.URL)
		t.Setenv("npm_config_cache", t.TempDir())
		t.Setenv("npm_config_fetch_retries", "0")
		app := t.TempDir()
		results := make(chan error, 2)
		for range 2 {
			in := build.Input{AppDir: app, FunctionDir: t.TempDir()}
			go func() {
				err := install(t.Context(), in, versions)
				if err == nil {
					_, err = os.Stat(filepath.Join(in.FunctionDir, "node_modules/driver/node_modules/@driver/linux-arm64/index.js"))
				}
				results <- err
			}()
		}
		for range 2 {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
	})
	t.Run("changing a scoped registry in user configuration replaces a cached installation", func(t *testing.T) {
		versions := map[string]string{"@tools/transport": "2.0.0"}
		userConfig := filepath.Join(t.TempDir(), ".npmrc")
		t.Setenv("npm_config_userconfig", userConfig)
		t.Setenv("npm_config_cache", t.TempDir())
		t.Setenv("npm_config_registry", "http://127.0.0.1:1/")
		t.Setenv("npm_config_fetch_retries", "0")
		app := t.TempDir()
		for range 2 {
			registry := serveRegistry(t, versions)
			if err := os.WriteFile(userConfig, []byte("@tools:registry="+registry+"/\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			in := build.Input{AppDir: app, FunctionDir: t.TempDir()}
			if err := install(t.Context(), in, versions); err != nil {
				t.Fatal(err)
			}
			var pkg struct{ Dist struct{ Tarball string } }
			if err := readJSON(filepath.Join(in.FunctionDir, "node_modules", "@tools", "transport", "package.json"), &pkg); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(pkg.Dist.Tarball, registry+"/") {
				t.Fatalf("installed from %s, want %s", pkg.Dist.Tarball, registry)
			}
		}
	})
	t.Run("fresh and cached installations exclude private files at every depth", func(t *testing.T) {
		versions := map[string]string{"libsql": "1.2.3"}
		registry := serveRegistry(t, map[string]string{"libsql": "1.2.3", "@libsql/linux-arm64-gnu": "1.2.3"})
		t.Setenv("npm_config_registry", registry)
		t.Setenv("npm_config_cache", t.TempDir())
		app := t.TempDir()
		for range 2 {
			in := build.Input{AppDir: app, FunctionDir: t.TempDir()}
			if err := install(t.Context(), in, versions); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"libsql", "libsql/node_modules/@libsql/linux-arm64-gnu"} {
				root := filepath.Join(in.FunctionDir, "node_modules", name)
				if _, err := os.Stat(filepath.Join(root, "index.js")); err != nil {
					t.Fatal(err)
				}
				for _, path := range []string{".netrc", "lib/.YARNRC.yml", ".git/config"} {
					if _, err := os.Lstat(filepath.Join(root, path)); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("unexpected %s/%s: %v", name, path, err)
					}
				}
			}
		}
	})
	t.Run("a project registry uses credentials from the user's npm configuration", func(t *testing.T) {
		versions := map[string]string{"@tools/transport": "2.0.0"}
		registry := serveRegistry(t, versions)
		private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test-token" {
				http.Error(w, "missing token", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, registry+r.URL.RequestURI(), http.StatusFound)
		}))
		defer private.Close()

		home := writeFiles(t, files{".npmrc": strings.TrimPrefix(private.URL, "http:") + "/:_authToken=test-token\n"})
		t.Setenv("npm_config_userconfig", filepath.Join(home, ".npmrc"))
		t.Setenv("npm_config_cache", t.TempDir())
		t.Setenv("npm_config_registry", "http://127.0.0.1:1/")
		t.Setenv("npm_config_fetch_retries", "0")
		app := writeFiles(t, files{".npmrc": "@tools:registry=" + private.URL + "/\n"})
		in := build.Input{AppDir: app, FunctionDir: t.TempDir()}
		if err := install(t.Context(), in, versions); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(in.FunctionDir, "node_modules", "@tools", "transport", "package.json")); err != nil {
			t.Fatal(err)
		}
		if configs, err := filepath.Glob(filepath.Join(app, ".ocel", "cache", "linux-arm64", "*", ".npmrc")); err != nil || len(configs) != 0 {
			t.Fatalf("cached npm configuration: %v, %v", configs, err)
		}
	})
}

func TestValidateInstall(t *testing.T) {
	const binding = "@driver/linux-arm64-gnu"
	packages := []string{"driver", binding}
	files := files{
		"driver/package.json":                  `{"name":"driver","optionalDependencies":{"@driver/linux-arm64-gnu":"1"}}`,
		"@driver/linux-arm64-gnu/package.json": `{"name":"@driver/linux-arm64-gnu","version":"1.2.3","os":"linux","cpu":"arm64"}`,
	}
	t.Run("a binding installed alongside its loader is available to both imports", func(t *testing.T) {
		if err := validateInstall(writeFiles(t, files), packages); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a root binding cannot replace a missing nested version outside its range", func(t *testing.T) {
		app := maps.Clone(files)
		app["driver/package.json"] = `{"name":"driver","optionalDependencies":{"@driver/linux-arm64-gnu":"^2.0.0"}}`
		err := validateInstall(writeFiles(t, app), packages)
		var f *failure.Error
		if !errors.As(err, &f) || f.Code != failure.NativeModuleIncompatible || !strings.Contains(f.Message, binding) {
			t.Fatalf("got %v, want a binding version error", err)
		}
	})
	t.Run("a tag can use the binding npm installed locally but cannot borrow a root version", func(t *testing.T) {
		app := maps.Clone(files)
		app["driver/package.json"] = `{"name":"driver","optionalDependencies":{"@driver/linux-arm64-gnu":"latest"}}`
		if err := validateInstall(writeFiles(t, app), packages); err == nil {
			t.Fatal("accepted a root binding without a verifiable version range")
		}
		app["driver/node_modules/@driver/linux-arm64-gnu/package.json"] = app["@driver/linux-arm64-gnu/package.json"]
		if err := validateInstall(writeFiles(t, app), packages); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a scoped transitive loader resolves its nearest ancestor binding", func(t *testing.T) {
		app := maps.Clone(files)
		app["driver/node_modules/@tools/adapter/package.json"] = `{"name":"@tools/adapter","optionalDependencies":{"@driver/linux-arm64-gnu":"^2.0.0"}}`
		app["driver/node_modules/@driver/linux-arm64-gnu/package.json"] = `{"name":"@driver/linux-arm64-gnu","version":"2.1.0"}`
		app["driver/package.json"] = `{"name":"driver"}`
		if err := validateInstall(writeFiles(t, app), packages); err != nil {
			t.Fatal(err)
		}
	})
	for name, manifest := range map[string]string{
		"the nested binding only runs on x64":                                 `{"name":"@driver/linux-arm64-gnu","cpu":"x64"}`,
		"the nested binding needs an install script to create its entrypoint": `{"name":"@driver/linux-arm64-gnu","main":"binding.node"}`,
	} {
		t.Run(name, func(t *testing.T) {
			files["driver/node_modules/@driver/linux-arm64-gnu/package.json"] = manifest
			err := validateInstall(writeFiles(t, files), packages)
			var f *failure.Error
			if !errors.As(err, &f) || f.Code != failure.NativeModuleIncompatible || !strings.Contains(f.Message, binding) {
				t.Fatalf("got %v, want a nested binding error", err)
			}
		})
	}
}
