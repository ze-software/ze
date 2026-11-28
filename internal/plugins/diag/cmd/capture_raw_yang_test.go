// Design: capture_raw.go -- the three action words each select a handler
//
// Drive each action offered by the command model through its handler and
// check the action echoed to the operator.

package cmd

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"

	// The blank import registers ze-diag-cmd with the loader, which declares
	// the leaf read below.
	_ "github.com/ze-software/ze/internal/plugins/diag/yang"
)

const captureRawActionLeaf = "show/capture/raw/action"

// VALIDATES: every declared action reaches its own handler and an unknown
// action is refused even when a caller bypasses schema validation.
func TestCaptureRawActionsMatchTheModel(t *testing.T) {
	model, err := configyang.EnumValues(captureRawActionLeaf)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", captureRawActionLeaf, err)
	}

	for _, action := range model {
		resp, err := handleCaptureRaw(nil, commandtest.Args(action))
		if err != nil {
			t.Fatalf("action %q: %v", action, err)
		}
		if resp.Status != plugin.StatusDone {
			t.Errorf("%q is offered at %s and the handler refused it: %s", action, captureRawActionLeaf, resp.Error)
			continue
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("action %q answered %T, not a plugin.Map", action, resp.Data)
		}
		if data[keyAction] != action {
			t.Errorf("action %q echoed %v, so the word reaches no arm of its own", action, data[keyAction])
		}
	}

	resp, err := handleCaptureRaw(nil, commandtest.Args("pause"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != plugin.StatusError {
		t.Errorf("pause is offered by no leaf and the handler answered %v rather than refusing it", resp.Status)
	}
}
