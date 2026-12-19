package node

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/build"
)

func TestInstall(t *testing.T) {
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
