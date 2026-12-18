package fake

import (
	"fmt"
	"strings"

	"github.com/indrasvat/gh-hound/internal/model"
)

// The terminal fixtures drive the timestamp toggle through the same
// resolver and key paths as an ordinary failure or finished watch.
const (
	ScenarioFailureAnnotations Scenario = "failure_annotations"
	ScenarioWatchDone          Scenario = "watch_done"
)

const terminalFailureLog = `2026-12-18T17:42:53.1142190Z govulncheck ./...
2026-12-18T17:42:53.1142200Z potential vulnerability in internal/settings/settings.go:273
2026-12-18T17:42:53.1142210Z ##[error]dependency called from internal/settings/config.go:155
2026-12-18T17:42:53.1142220Z ##[error]Process completed with exit code 1`

func terminalFailureAnnotations() []model.Annotation {
	warning := model.Annotation{
		Level: "warning", Path: ".github", StartLine: 273,
		Message: "internal/settings/settings.go:273: using a deprecated option",
	}
	return []model.Annotation{warning, warning, {
		Level: "notice", Message: "scan used the default advisory database",
	}}
}

func terminalWatchLog() string {
	var rows []string
	for i := range 64 {
		rows = append(rows, fmt.Sprintf("2026-12-18T17:43:02.%07dZ ok    example/release/check%02d 0.214s", i, i+1))
	}
	return strings.Join(rows, "\n")
}
