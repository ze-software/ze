// Related: actions.go -- `./le doc coverage` command dispatch
//
// VALIDATES: `./le doc coverage report` dispatches through the registered
// command handler and produces a structured coverage report.
// PREVENTS: an unregistered or stub-only `./le doc coverage` command passing
// without producing real coverage data.
package doccoverage

import (
	"encoding/json"
	"strings"
	"testing"
)

type textRenderer interface {
	Text() string
}

func TestDocCoverageReportAction(t *testing.T) {
	payload, code := Answer([]string{"report"})
	if code != 0 {
		t.Fatalf("Answer([report]) exit code = %d, want 0 (payload=%v)", code, payload)
	}
	if payload == nil {
		t.Fatal("Answer([report]) returned nil payload, want structured coverage report")
	}
	renderer, ok := payload.(textRenderer)
	if !ok {
		t.Fatalf("Answer([report]) payload %T does not implement Text() string", payload)
	}
	if strings.TrimSpace(renderer.Text()) == "" {
		t.Fatal("Answer([report]) rendered empty text")
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal(report): %v", err)
	}
	if !strings.Contains(string(encoded), "subsystems") {
		t.Fatalf("JSON coverage report missing subsystems key: %s", encoded)
	}
}
