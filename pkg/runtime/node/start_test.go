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

const likeFastify = `
import http from "node:http";
const app = {
  server: http.createServer((req, res) => res.end("hello")),
  ready: () => new Promise((resolve) => setTimeout(resolve, 20)),
  listen: async () => {
    await app.ready();
    await new Promise((resolve, reject) => app.server.once("error", reject).listen(3000, "localhost", resolve));
  },
};
`

func TestStart(t *testing.T) {
	t.Run("serves an app on the given address", func(t *testing.T) {
		const handler = `(req, res) => res.end("hello")`
		for name, app := range map[string]struct{ file, source string }{
			"listens on a fixed port":       {"app.js", `import http from "node:http"; http.createServer(` + handler + `).listen(3000)`},
			"listens on a fixed host":       {"app.js", `import http from "node:http"; http.createServer(` + handler + `).listen(3000, "localhost", () => {})`},
			"listens after startup work":    {"app.js", `import http from "node:http"; setTimeout(() => http.createServer(` + handler + `).listen(3000), 50)`},
			"default export":                {"app.js", `export default ` + handler},
			"export named app":              {"app.js", `export const app = ` + handler},
			"commonjs export":               {"app.cjs", `module.exports = ` + handler},
			"commonjs export of itself":     {"app.cjs", `module.exports = ` + handler + `; module.exports.default = module.exports`},
			"listens only when run alone":   {"app.cjs", `const app = ` + handler + `; if (require.main === module) require("http").createServer(app).listen(3000); module.exports = app`},
			"exported http server":          {"app.js", `import http from "node:http"; export default http.createServer(` + handler + `)`},
			"exports, then listens later":   {"app.js", `import http from "node:http"; const app = ` + handler + `; setTimeout(() => http.createServer(app).listen(process.env.PORT), 50); export default app`},
			"reads its working directory":   {"app.js", `import fs from "node:fs"; export default (req, res) => res.end(fs.readFileSync("views/hello.txt"))`},
			"exports an app like Koa's":     {"app.js", `import http from "node:http"; export default { listen: (...args) => http.createServer(` + handler + `).listen(...args) }`},
			"exports an app like Hono's":    {"app.js", `export default { fetch: () => new Response("hello") }`},
			"exports Fastify":               {"app.js", likeFastify + `export default app`},
			"exports Fastify, listening":    {"app.js", likeFastify + `app.listen(); export default app`},
			"exports Fastify, then listens": {"app.js", likeFastify + `setTimeout(() => app.listen(), 100); export default app`},
		} {
			t.Run(name, func(t *testing.T) {
				address, log, _ := startApp(t, app.file, app.source)
				if got := get(address); got != "hello" {
					t.Errorf("got %q, want hello; log:\n%s", got, log)
				}
			})
		}
	})
	t.Run("an app that throws shows its error once", func(t *testing.T) {
		_, log, wait := startApp(t, "app.js", `throw new Error("the database is missing")`)
		if err := wait(); err == nil {
			t.Error("the process succeeded")
		}
		if strings.Count(log.String(), "the database is missing") != 1 || !strings.Contains(log.String(), "app/app.js:1") || strings.Contains(log.String(), "never") {
			t.Errorf("got %q", log)
		}
	})
	t.Run("an app that never listens says so", func(t *testing.T) {
		_, log, wait := startApp(t, "app.js", `export const unrelated = 1`)
		if err := wait(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(log.String(), "app/app.js neither called listen() nor exported an app") {
			t.Errorf("got %q", log)
		}
	})
	t.Run("an app that answers web requests", func(t *testing.T) {
		address, log, _ := startApp(t, "app.js", `
export default {
  async fetch(request) {
    const { pathname, search } = new URL(request.url);
    if (pathname === "/echo") return new Response(request.body, { status: 201, headers: { "x-sent": request.headers.get("x-sent") } });
    if (pathname === "/cookies") return new Response(null, { status: 204, headers: [["set-cookie", "a=1; Path=/, x"], ["set-cookie", "b=2"]] });
    if (pathname === "/broken") throw new Error("the database is missing");
    if (pathname === "/stream") {
      return new Response(new ReadableStream({
        async start(controller) {
          controller.enqueue(new TextEncoder().encode("first"));
          await new Promise((resolve) => request.signal.addEventListener("abort", resolve));
          console.log("the visitor left");
        },
      }));
    }
    return new Response(request.method + " " + pathname + search);
  },
};`)
		get(address)
		send := func(method, path, body string) *http.Response {
			t.Helper()
			request, err := http.NewRequestWithContext(t.Context(), method, "http://"+address+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("X-Sent", "yes")
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			t.Cleanup(func() { response.Body.Close() })
			return response
		}
		read := func(response *http.Response) string {
			raw, _ := io.ReadAll(response.Body)
			return string(raw)
		}

		if got := read(send("GET", "//a%2Fb?q=1&q=2", "")); got != "GET //a%2Fb?q=1&q=2" {
			t.Errorf("the address arrived as %q", got)
		}
		large := strings.Repeat("x", 3<<20)
		if echo := send("POST", "/echo", large); echo.StatusCode != http.StatusCreated || echo.Header.Get("X-Sent") != "yes" || read(echo) != large {
			t.Errorf("/echo answered %s %v", echo.Status, echo.Header)
		}
		if cookies := send("GET", "/cookies", ""); cookies.StatusCode != http.StatusNoContent || len(cookies.Header.Values("Set-Cookie")) != 2 {
			t.Errorf("/cookies answered %s %v", cookies.Status, cookies.Header)
		}
		if broken := send("GET", "/broken", ""); broken.StatusCode != http.StatusInternalServerError || strings.Contains(read(broken), "database") {
			t.Errorf("/broken answered %s", broken.Status)
		}
		if !eventuallyLogged(log, "the database is missing") {
			t.Errorf("the error never reached the log:\n%s", log)
		}
		stream, first := send("GET", "/stream", ""), make([]byte, len("first"))
		if _, err := io.ReadFull(stream.Body, first); err != nil || string(first) != "first" {
			t.Errorf("/stream began with %q, %v", first, err)
		}
		stream.Body.Close()
		if !eventuallyLogged(log, "the visitor left") {
			t.Error("the app never learnt that the visitor left")
		}
	})
}

func eventuallyLogged(log *bytes.Buffer, text string) bool {
	for range 100 {
		if strings.Contains(log.String(), text) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
