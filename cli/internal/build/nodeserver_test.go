package build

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

func TestNodeServerAnswersOnTheAssignedPort(t *testing.T) {
	const handler = `(req, res) => res.end("hello")`
	for name, app := range map[string]files{
		"listens on a fixed port":     {"app.js": `import http from "node:http"; http.createServer(` + handler + `).listen(3000)`},
		"listens after startup work":  {"app.js": `import http from "node:http"; setTimeout(() => http.createServer(` + handler + `).listen(3000), 50)`},
		"default export":              {"app.ts": `export default ` + handler},
		"export named app":            {"app.ts": `export const app = ` + handler},
		"commonjs export":             {"app.cjs": `module.exports = ` + handler},
		"commonjs export of itself":   {"app.cjs": `module.exports = ` + handler + `; module.exports.default = module.exports`},
		"exported http server":        {"app.js": `import http from "node:http"; export default http.createServer(` + handler + `)`},
		"exports, then listens later": {"app.js": `import http from "node:http"; const app = ` + handler + `; setTimeout(() => http.createServer(app).listen(process.env.PORT), 50); export default app`},
		"declares its own __dirname":  {"app.js": `import { createRequire } from "node:module"; const require = createRequire(import.meta.url); const __dirname = "x"; export default (req, res) => res.end(__dirname && typeof require === "function" ? "hello" : "")`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeFiles(t, app)
			entry := scriptIn(t, dir)
			if err := bundleNodeServer(dir, entry, dir); err != nil {
				t.Fatal(err)
			}
			if got := getFromServer(t, dir); got != "hello" {
				t.Errorf("got %q, want hello", got)
			}
		})
	}
}

func TestNodeServerSaysWhyItNeverStarted(t *testing.T) {
	dir := writeFiles(t, files{"app.js": `export const unrelated = 1`})
	if err := bundleNodeServer(dir, "app.js", dir); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "node", filepath.Join(dir, outputEntry)).CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "app.js neither called listen() nor exported an app") {
		t.Errorf("got %q", out)
	}
}

func TestExpressBuildScriptRunsBeforeTheEntrypointIsFound(t *testing.T) {
	dir := writeFiles(t, files{
		"package.json":                      `{"scripts": {"build": "node generate.cjs"}, "dependencies": {"express": "5"}}`,
		"generate.cjs":                      `require("fs").writeFileSync("server.js", 'import express from "express"; console.log("generated")')`,
		"node_modules/express/package.json": `{"main": "index.js"}`,
		"node_modules/express/index.js":     "",
	})
	outputDir := filepath.Join(dir, ".ocel", "output", "api")

	var log bytes.Buffer
	if err := Run(t.Context(), NodeServer("express", []string{"server.js"}), Input{AppDir: dir, OutputDir: outputDir, Log: &log}); err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(filepath.Join(outputDir, outputEntry))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(entry), "generated") || !strings.Contains(log.String(), "Entrypoint: server.js") {
		t.Errorf("the generated server was not built; log:\n%s", log.String())
	}
}

func scriptIn(t *testing.T, dir string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "app.*"))
	if err != nil || len(found) != 1 {
		t.Fatalf("got %v, %v", found, err)
	}
	return filepath.Base(found[0])
}

func getFromServer(t *testing.T, dir string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_, port, _ := net.SplitHostPort(address)
	listener.Close()

	var log bytes.Buffer
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(dir, outputEntry))
	cmd.Env = append(os.Environ(), "PORT="+port)
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	time.Sleep(300 * time.Millisecond)
	var body string
	for range 50 {
		res, err := http.Get("http://" + address)
		if err == nil {
			raw, _ := io.ReadAll(res.Body)
			res.Body.Close()
			body = string(raw)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if body == "" {
		t.Log(log.String())
	}
	return body
}
