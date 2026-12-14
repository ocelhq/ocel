package command

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/telemetry"
)

type sentEvent struct {
	Event      string         `json:"event"`
	DistinctID string         `json:"distinct_id"`
	Properties map[string]any `json:"properties"`
}

func collectTelemetry(t *testing.T) *[]sentEvent {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	for _, name := range []string{"OCEL_TELEMETRY", "DO_NOT_TRACK", "CI"} {
		t.Setenv(name, "")
	}
	var events []sentEvent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Batch []sentEvent `json:"batch"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Authorization") != "Bearer phc_test" {
			t.Errorf("%s %s: %v", r.Method, r.URL, err)
		}
		events = append(events, body.Batch...)
	}))
	telemetry.Key, telemetry.Host = "phc_test", server.URL
	t.Cleanup(func() {
		server.Close()
		telemetry.Key, telemetry.Host = "", ""
	})
	return &events
}

func TestEachDeploySendsOneEventAndOnlyTheFirstPrintsTheNotice(t *testing.T) {
	events := collectTelemetry(t)
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)

	_, first, _ := runOcel(t, "deploy", "-p", "fake")
	_, second, _ := runOcel(t, "deploy", "-p", "fake")
	if !strings.HasPrefix(first, "ocel sends anonymous usage data") || !strings.Contains(first, "OCEL_TELEMETRY=0") {
		t.Errorf("the first deploy doesn't say what is sent:\n%s", first)
	}
	if strings.Contains(second, "usage data") {
		t.Errorf("the second deploy says it again:\n%s", second)
	}

	if len(*events) != 2 {
		t.Fatalf("%d events, want one for each deploy", len(*events))
	}
	got := (*events)[0]
	if got.Event != "command" || got.DistinctID == "" || got.DistinctID != (*events)[1].DistinctID {
		t.Errorf("got %+v, then %+v", got, (*events)[1])
	}
	for property, want := range map[string]any{"command": "deploy", "succeeded": true, "error_code": "", "failed_step": "", "provider": "fake", "framework": "express", "ci": false} {
		if got.Properties[property] != want {
			t.Errorf("%s = %v, want %v", property, got.Properties[property], want)
		}
	}
}

func TestAFailureSendsItsCodeAndStepAndNothingAboutTheApp(t *testing.T) {
	events := collectTelemetry(t)
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)
	if err := os.WriteFile("package.json", []byte(`{"name": "secret-app", "type": "module", "scripts": {"build": "echo secret-output >&2; exit 2"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	runOcel(t, "deploy", "-p", "fake")

	if len(*events) != 1 {
		t.Fatalf("%d events, want 1", len(*events))
	}
	got := (*events)[0].Properties
	if got["succeeded"] != false || got["error_code"] != "build_failed" || got["failed_step"] != "npm run build" {
		t.Errorf("got %v", got)
	}
	if took, _ := got["duration_ms"].(float64); took < 1 {
		t.Errorf("a build that ran npm took %v ms", got["duration_ms"])
	}
	raw, _ := json.Marshal(*events)
	for _, private := range []string{"secret", here, "exit status"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("%q was sent:\n%s", private, raw)
		}
	}
	var properties []string
	for name := range got {
		properties = append(properties, name)
	}
	slices.Sort(properties)
	want := []string{"$geoip_disable", "arch", "ci", "command", "duration_ms", "error_code", "failed_step", "framework", "os", "provider", "succeeded", "version"}
	if !slices.Equal(properties, want) {
		t.Errorf("sends %v, and the telemetry page in www lists %v", properties, want)
	}
}

func TestAnUnsupportedFrameworkIsSent(t *testing.T) {
	events := collectTelemetry(t)
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)
	if err := os.WriteFile("ocel.json", []byte(`{"framework": "hono"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runOcel(t, "deploy", "-p", "fake")
	if len(*events) != 1 || (*events)[0].Properties["error_code"] != "framework_unsupported" || (*events)[0].Properties["framework"] != "hono" {
		t.Errorf("got %+v", *events)
	}
}

func TestAMistypedProviderIsNotSent(t *testing.T) {
	events := collectTelemetry(t)
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)
	runOcel(t, "deploy", "-p", "my-company")
	if len(*events) != 1 || (*events)[0].Properties["provider"] != "" {
		t.Errorf("got %+v", *events)
	}
}

func TestNothingIsSentWhenTurnedOff(t *testing.T) {
	for name, value := range map[string]string{"OCEL_TELEMETRY": "0", "DO_NOT_TRACK": "1"} {
		t.Run(name, func(t *testing.T) {
			events := collectTelemetry(t)
			t.Setenv(name, value)
			useOnlyTheFakeProvider(t)
			enterExpressApp(t)
			_, stderr, _ := runOcel(t, "deploy", "-p", "fake")
			if len(*events) != 0 || strings.Contains(stderr, "usage data") {
				t.Errorf("sent %+v\n%s", *events, stderr)
			}
			if left, _ := os.ReadDir(os.Getenv("HOME")); len(left) != 0 {
				t.Errorf("wrote %v in the home directory", left)
			}
		})
	}
}

func TestDebugPrintsWhatWouldBeSent(t *testing.T) {
	events := collectTelemetry(t)
	t.Setenv("OCEL_TELEMETRY", "debug")
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)
	_, stderr, _ := runOcel(t, "deploy", "-p", "fake")
	if len(*events) != 0 || !strings.Contains(stderr, `"command":"deploy"`) {
		t.Errorf("sent %+v\n%s", *events, stderr)
	}
}

func TestHelpSendsNothing(t *testing.T) {
	events := collectTelemetry(t)
	for _, args := range [][]string{{}, {"--version"}, {"deploy", "--help"}, {"deplo"}} {
		runOcel(t, args...)
	}
	if len(*events) != 0 {
		t.Errorf("got %+v", *events)
	}
}

func TestAnUnreachableTelemetryServerChangesNothing(t *testing.T) {
	collectTelemetry(t)
	telemetry.Host = "http://127.0.0.1:1"
	useOnlyTheFakeProvider(t)
	enterExpressApp(t)
	stdout, stderr, exitCode := runOcel(t, "deploy", "-p", "fake")
	if exitCode != 0 || stdout == "" || strings.Contains(stderr, "127.0.0.1") {
		t.Errorf("exit %d, stdout %q\n%s", exitCode, stdout, stderr)
	}
}
