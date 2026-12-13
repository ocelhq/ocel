package node

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func startApp(t *testing.T, name, source string) (address string, log *bytes.Buffer, wait func() error) {
	t.Helper()
	root := t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address = listener.Addr().String()
	listener.Close()

	for path, content := range map[string]string{
		"start.mjs":           Start,
		"run.mjs":             `import { start } from "./start.mjs"; await start({ root: import.meta.dirname, entrypoint: "app/` + name + `", workingDirectory: "app", address: process.env.ADDRESS });`,
		"app/package.json":    `{"type": "module"}`,
		"app/" + name:         source,
		"app/views/hello.txt": "hello",
	} {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	log = &bytes.Buffer{}
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(root, "run.mjs"))
	cmd.Env = append(os.Environ(), "ADDRESS="+address)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return address, log, cmd.Wait
}

func get(address string) string {
	for range 100 {
		if res, err := http.Get("http://" + address); err == nil {
			defer res.Body.Close()
			raw, _ := io.ReadAll(res.Body)
			return string(raw)
		}
		time.Sleep(30 * time.Millisecond)
	}
	return ""
}

func TestAnAppIsServedOnTheGivenAddress(t *testing.T) {
	const handler = `(req, res) => res.end("hello")`
	for name, app := range map[string]struct{ file, source string }{
		"listens on a fixed port":     {"app.js", `import http from "node:http"; http.createServer(` + handler + `).listen(3000)`},
		"listens on a fixed host":     {"app.js", `import http from "node:http"; http.createServer(` + handler + `).listen(3000, "localhost", () => {})`},
		"listens after startup work":  {"app.js", `import http from "node:http"; setTimeout(() => http.createServer(` + handler + `).listen(3000), 50)`},
		"default export":              {"app.js", `export default ` + handler},
		"export named app":            {"app.js", `export const app = ` + handler},
		"commonjs export":             {"app.cjs", `module.exports = ` + handler},
		"commonjs export of itself":   {"app.cjs", `module.exports = ` + handler + `; module.exports.default = module.exports`},
		"listens only when run alone": {"app.cjs", `const app = ` + handler + `; if (require.main === module) require("http").createServer(app).listen(3000); module.exports = app`},
		"exported http server":        {"app.js", `import http from "node:http"; export default http.createServer(` + handler + `)`},
		"exports, then listens later": {"app.js", `import http from "node:http"; const app = ` + handler + `; setTimeout(() => http.createServer(app).listen(process.env.PORT), 50); export default app`},
		"reads its working directory": {"app.js", `import fs from "node:fs"; export default (req, res) => res.end(fs.readFileSync("views/hello.txt"))`},
	} {
		t.Run(name, func(t *testing.T) {
			address, log, _ := startApp(t, app.file, app.source)
			if got := get(address); got != "hello" {
				t.Errorf("got %q, want hello; log:\n%s", got, log)
			}
		})
	}
}

func TestAnAppThatThrowsShowsItsErrorOnce(t *testing.T) {
	_, log, wait := startApp(t, "app.js", `throw new Error("the database is missing")`)
	if err := wait(); err == nil {
		t.Error("the process succeeded")
	}
	if strings.Count(log.String(), "the database is missing") != 1 || !strings.Contains(log.String(), "app/app.js:1") || strings.Contains(log.String(), "never") {
		t.Errorf("got %q", log)
	}
}

func TestAnAppThatNeverListensSaysSo(t *testing.T) {
	_, log, wait := startApp(t, "app.js", `export const unrelated = 1`)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "app/app.js neither called listen() nor exported an app") {
		t.Errorf("got %q", log)
	}
}
