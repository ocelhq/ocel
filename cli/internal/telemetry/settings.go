package telemetry

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/userconfig"
)

var (
	Key  string
	Host string
)

const (
	notice = `ocel sends anonymous usage data: which commands run, and whether they work.
What it sends: https://ocel.dev/telemetry
To turn it off: OCEL_TELEMETRY=0`

	noticeShownSetting = "telemetry_banner_shown"
)

type mode int

const (
	off mode = iota
	on
	debug
)

func currentMode() mode {
	setting := strings.ToLower(os.Getenv("OCEL_TELEMETRY"))
	doNotTrack := strings.ToLower(os.Getenv("DO_NOT_TRACK"))
	switch {
	case setting == "0", setting == "false", setting == "off", doNotTrack == "1", doNotTrack == "true":
		return off
	case setting == "debug":
		return debug
	case Key == "", Host == "":
		return off
	default:
		return on
	}
}

func ShowNoticeOnce(show func(text string)) {
	if currentMode() != on || isNoticeShown() {
		return
	}
	if err := userconfig.Update(func(s userconfig.Settings) { s[noticeShownSetting] = json.RawMessage("true") }); err == nil {
		show(notice)
	}
}

func isNoticeShown() bool {
	var shown bool
	return json.Unmarshal(userconfig.Read()[noticeShownSetting], &shown) == nil && shown
}
