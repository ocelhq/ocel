package telemetry

import (
	"encoding/json"
	"maps"
	"os"
	"runtime"
	"time"

	"github.com/google/uuid"

	"github.com/ocelhq/ocel/cli/internal/agentenv"
	"github.com/ocelhq/ocel/cli/internal/userconfig"
	"github.com/ocelhq/ocel/pkg/version"
)

const timeFormat = "2006-01-02T15:04:05.000Z07:00"

type event struct {
	Name       string         `json:"event"`
	UUID       uuid.UUID      `json:"uuid"`
	DistinctID string         `json:"distinct_id"`
	Timestamp  string         `json:"timestamp"`
	Options    options        `json:"options"`
	Properties map[string]any `json:"properties"`
}

type options struct {
	ProcessPersonProfile bool `json:"process_person_profile"`
}

func newEvent(name string, properties map[string]any) (event, error) {
	installID, err := userconfig.EnsureInstallID()
	if err != nil {
		return event{}, err
	}
	agent, ci := agentenv.Detect(os.Getenv)
	properties = maps.Clone(properties)
	maps.Copy(properties, map[string]any{
		"cli_version":    version.String(),
		"os":             runtime.GOOS,
		"arch":           runtime.GOARCH,
		"agent":          agent,
		"ci":             ci,
		"install_method": installMethod(),
		"$geoip_disable": true,
	})
	return event{
		Name:       name,
		UUID:       uuid.Must(uuid.NewV7()),
		DistinctID: installID,
		Timestamp:  time.Now().UTC().Format(timeFormat),
		Properties: properties,
	}, nil
}

func installMethod() string {
	if os.Getenv("OCEL_INSTALL_METHOD") == "npm" {
		return "npm"
	}
	return "binary"
}

func (e event) String() string {
	raw, _ := json.Marshal(e)
	return string(raw)
}
