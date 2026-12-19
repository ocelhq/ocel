package command

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/flock"

	"github.com/ocelhq/ocel/cli/internal/telemetry"
	"github.com/ocelhq/ocel/cli/internal/terminal"
	"github.com/ocelhq/ocel/pkg/provider"
)

const telemetryHostVariable = "OCEL_TEST_TELEMETRY_HOST"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == telemetry.FlushCommand {
		telemetry.Key, telemetry.Host = "phc_test", os.Getenv(telemetryHostVariable)
		screen := terminal.Open(os.Stderr)
		os.Exit(Execute(context.Background(), os.Args[1:], os.Stdout, screen))
	}
	os.Exit(m.Run())
}

type sentEvent struct {
	Event      string         `json:"event"`
	UUID       string         `json:"uuid"`
	DistinctID string         `json:"distinct_id"`
	Properties map[string]any `json:"properties"`
}

type telemetryServer struct {
	home string

	mu     sync.Mutex
	status int
	events []sentEvent
}

func startTelemetryServer(t *testing.T) *telemetryServer {
	t.Helper()
	s := &telemetryServer{home: t.TempDir(), status: http.StatusOK}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "AppData", "LocalAppData"} {
		t.Setenv(name, s.home)
	}
	for _, name := range []string{"OCEL_TELEMETRY", "DO_NOT_TRACK", "OCEL_INSTALL_METHOD", "CI", "GITHUB_ACTIONS"} {
		t.Setenv(name, "")
	}
	runAsAPerson(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Batch []sentEvent `json:"batch"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Authorization") != "Bearer phc_test" {
			t.Errorf("%s %s: %v", r.Method, r.URL, err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		w.WriteHeader(s.status)
		if s.status == http.StatusOK {
			s.events = append(s.events, body.Batch...)
		}
	}))
	t.Setenv(telemetryHostVariable, server.URL)
	telemetry.Key, telemetry.Host = "phc_test", server.URL
	t.Cleanup(func() {
		server.Close()
		telemetry.Key, telemetry.Host = "", ""
	})
	return s
}

func (s *telemetryServer) answer(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

func (s *telemetryServer) waitFor(t *testing.T, count int) []sentEvent {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		s.mu.Lock()
		events := slices.Clone(s.events)
		s.mu.Unlock()
		if len(events) >= count {
			if len(events) > count {
				t.Errorf("%d events, want %d: %+v", len(events), count, events)
			}
			waitForTelemetryFlush(t, deadline)
			return events
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d events arrived, want %d", len(events), count)
		}
	}
}

func waitForTelemetryFlush(t *testing.T, deadline time.Time) {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	lock := flock.New(filepath.Join(cache, "ocel", "telemetry", "flush.lock"))
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	if locked, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !locked {
		t.Fatalf("waiting for telemetry flush: %v", err)
	}
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
}

func TestTelemetry(t *testing.T) {
	t.Run("a deploy sends the command and the deploy", func(t *testing.T) {
		server := startTelemetryServer(t)
		t.Setenv("CLAUDECODE", "1")
		t.Setenv("OCEL_INSTALL_METHOD", "npm")
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		for name, content := range map[string]string{"node_modules/express/package.json": `{"main": "index.js", "version": "5.1.0"}`, ".nvmrc": "v24.1.0\n"} {
			if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		runOcel(t, "deploy", "--verbose", "-p", "fake")

		events := server.waitFor(t, 2)
		if events[0].Event != "command_completed" || events[1].Event != "deploy_completed" || events[0].DistinctID != events[1].DistinctID || events[0].DistinctID == "" {
			t.Errorf("got %+v", events)
		}
		for i, want := range []map[string]any{
			{"command": "deploy", "exit_code": 0.0, "error_code": "", "failed_step": "", "panic_function": "", "tty": false, "provider": "fake", "agent": "claude-code", "ci": "", "install_method": "npm"},
			{"success": true, "error_code": "", "failed_step": "", "provider": "fake", "app_count": 1.0, "first_deploy": true},
		} {
			for property, value := range want {
				if events[i].Properties[property] != value {
					t.Errorf("%s: %s = %v, want %v", events[i].Event, property, events[i].Properties[property], value)
				}
			}
		}
		for property, want := range map[string]string{
			"frameworks":         `["express"]`,
			"framework_versions": `["express@5.1.0"]`,
			"runtime_versions":   `["node@24"]`,
		} {
			if got, _ := json.Marshal(events[1].Properties[property]); string(got) != want {
				t.Errorf("%s = %s, want %s", property, got, want)
			}
		}
		if flags, _ := json.Marshal(events[0].Properties["flags"]); string(flags) != `["provider","verbose"]` {
			t.Errorf("flags = %s", flags)
		}
		phases, _ := events[1].Properties["phase_ms"].(map[string]any)
		for _, phase := range []string{"Building", "Releasing", "Promoting"} {
			if _, ok := phases[phase]; !ok {
				t.Errorf("phase_ms = %v, want it to hold %s", phases, phase)
			}
		}
	})
	t.Run("only the first deploy prints the notice and is called the first", func(t *testing.T) {
		server := startTelemetryServer(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		_, first, _ := runOcel(t, "deploy", "-p", "fake")
		server.waitFor(t, 2)
		_, second, _ := runOcel(t, "deploy", "-p", "fake")
		if !strings.HasPrefix(first, "ocel sends anonymous usage data") || !strings.Contains(first, "OCEL_TELEMETRY=0") {
			t.Errorf("the first deploy doesn't say what is sent:\n%s", first)
		}
		if strings.Contains(second, "usage data") {
			t.Errorf("the second deploy says it again:\n%s", second)
		}
		events := server.waitFor(t, 4)
		if events[3].Properties["first_deploy"] != false || events[3].DistinctID != events[0].DistinctID || events[3].Properties["project_id"] != events[1].Properties["project_id"] {
			t.Errorf("got %+v", events)
		}
	})
	t.Run("a failure sends its code and step and nothing about the app", func(t *testing.T) {
		server := startTelemetryServer(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		if err := os.WriteFile("package.json", []byte(`{"name": "secret-app", "type": "module", "scripts": {"build": "node -e \"console.error('secret-output'); process.exit(2)\""}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		here, err := filepath.Abs(".")
		if err != nil {
			t.Fatal(err)
		}
		runOcel(t, "deploy", "-p", "fake")

		events := server.waitFor(t, 2)
		for _, event := range events {
			if event.Properties["error_code"] != "build_failed" || event.Properties["failed_step"] != "npm run build" {
				t.Errorf("got %+v", event)
			}
		}
		if took, _ := events[0].Properties["duration_ms"].(float64); took < 1 {
			t.Errorf("a build that ran npm took %v ms", took)
		}
		raw, _ := json.Marshal(events)
		for _, private := range []string{"secret", here, "exit status"} {
			if strings.Contains(string(raw), private) {
				t.Errorf("%q was sent:\n%s", private, raw)
			}
		}
	})
	t.Run("the telemetry page lists every property that is sent", func(t *testing.T) {
		page, err := os.ReadFile("../../../www/app/telemetry/page.tsx")
		if err != nil {
			t.Fatal(err)
		}
		server := startTelemetryServer(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		runOcel(t, "deploy", "-p", "fake")

		sent := map[string]bool{}
		const tellsPostHogToIgnoreTheLocation = "$geoip_disable"
		for _, event := range server.waitFor(t, 2) {
			for property := range event.Properties {
				sent[property] = property != tellsPostHogToIgnoreTheLocation
			}
		}
		listed := map[string]bool{}
		for _, row := range regexp.MustCompile(`(?m)^ +name: "([^"]+)"`).FindAllStringSubmatch(string(page), -1) {
			listed[row[1]] = true
			if !sent[row[1]] {
				t.Errorf("the page lists %s, which isn't sent", row[1])
			}
		}
		for property, mustBeListed := range sent {
			if mustBeListed && !listed[property] {
				t.Errorf("%s is sent, and the page doesn't list it", property)
			}
		}
	})
	t.Run("an unsupported framework is sent", func(t *testing.T) {
		server := startTelemetryServer(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		if err := os.WriteFile("ocel.json", []byte(`{"framework": "astro"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		runOcel(t, "deploy", "-p", "fake")
		deploy := server.waitFor(t, 2)[1].Properties
		if frameworks, _ := json.Marshal(deploy["frameworks"]); string(frameworks) != `["astro"]` || deploy["error_code"] != "framework_unsupported" {
			t.Errorf("got %+v", deploy)
		}
	})
	t.Run("what was mistyped is not sent", func(t *testing.T) {
		server := startTelemetryServer(t)
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		runOcel(t, "deploy", "-p", "my-company")
		server.waitFor(t, 1)
		runOcel(t, "my-company")
		events := server.waitFor(t, 2)
		if raw, _ := json.Marshal(events); strings.Contains(string(raw), "my-company") {
			t.Errorf("sent %s", raw)
		}
		if events[0].Properties["error_code"] != "unknown_provider" || events[1].Properties["command"] != "help" || events[1].Properties["exit_code"] != 2.0 {
			t.Errorf("got %+v", events)
		}
	})
	t.Run("a crash sends the function it happened in", func(t *testing.T) {
		server := startTelemetryServer(t)
		useOnlyTheFakeProvider(t)
		providers["fake"] = provider.Definition{Computes: []provider.Compute{provider.Serverless}, Open: crashOnOpen}
		enterExpressApp(t)
		runOcel(t, "deploy", "-p", "fake")
		got := server.waitFor(t, 2)[0].Properties
		if got["panic_function"] != "cli/internal/command.crashOnOpen" || got["error_code"] != "unexpected" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("what could not be sent is sent by the next command", func(t *testing.T) {
		server := startTelemetryServer(t)
		t.Setenv("CI", "true")
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		server.answer(http.StatusServiceUnavailable)
		if _, stderr, exitCode := runOcel(t, "deploy", "-p", "fake"); exitCode != 0 || strings.Contains(stderr, "503") {
			t.Errorf("exit %d\n%s", exitCode, stderr)
		}
		server.answer(http.StatusOK)
		runOcel(t, "destroy", "-p", "fake", "--yes")
		events := server.waitFor(t, 3)
		if events[0].Properties["command"] != "deploy" || events[1].Event != "deploy_completed" || events[2].Properties["command"] != "destroy" || events[2].Properties["ci"] != "ci" {
			t.Errorf("got %+v", events)
		}
	})
	t.Run("nothing is sent or kept when turned off", func(t *testing.T) {
		for name, value := range map[string]string{"OCEL_TELEMETRY": "0", "DO_NOT_TRACK": "1"} {
			t.Run(name, func(t *testing.T) {
				server := startTelemetryServer(t)
				t.Setenv(name, value)
				useOnlyTheFakeProvider(t)
				enterExpressApp(t)
				_, stderr, _ := runOcel(t, "deploy", "-p", "fake")
				if strings.Contains(stderr, "usage data") {
					t.Errorf("got\n%s", stderr)
				}
				if left, _ := os.ReadDir(server.home); len(left) != 0 {
					t.Errorf("wrote %v in the home directory", left)
				}
			})
		}
	})
	t.Run("debug prints what would be sent and keeps nothing", func(t *testing.T) {
		server := startTelemetryServer(t)
		t.Setenv("OCEL_TELEMETRY", "debug")
		useOnlyTheFakeProvider(t)
		enterExpressApp(t)
		_, stderr, _ := runOcel(t, "deploy", "-p", "fake")
		for _, event := range []string{"command_completed", "deploy_completed"} {
			if !strings.Contains(stderr, `[telemetry] {"event":"`+event+`"`) {
				t.Errorf("%s is missing from\n%s", event, stderr)
			}
		}
		if _, err := os.Stat(filepath.Join(server.home, "ocel", "telemetry")); err == nil {
			t.Error("the events were kept to be sent")
		}
	})
}

func crashOnOpen(context.Context, json.RawMessage) (provider.Provider, error) {
	panic("secret")
}
