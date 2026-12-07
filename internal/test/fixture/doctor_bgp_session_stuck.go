// Design: docs/architecture/doctor-and-health-checks.md -- recent events: the report bus in show doctor
// Related: plugin_fixture_06.go -- registers this fixture under plugin/doctor-bgp-session-stuck

package fixture

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// doctorBGPSessionStuckAttempts bounds the poll of `show doctor`: the .ci sets
// the stuck delay to two seconds, and the poll waits up to 30 seconds for the
// row (fixture06PollDelay apart).
const doctorBGPSessionStuckAttempts = 120

// fixtureDoctorBGPSessionStuck polls `show doctor` on a daemon whose only peer
// never answers, until recent-events answers the bus warning of the stuck
// session under its doctor code, naming the peer, with the fix the raise
// carried (the command that shows the peer).
func fixtureDoctorBGPSessionStuck(ctx context.Context, p *sdk.Plugin) error {
	const code = "doctor-bgp-session-stuck"
	const fix = "ze show bgp peer | limit peer " + addrLoopback + " | extensive"
	var last map[string]any
	var row map[string]any
	Poll(ctx, doctorBGPSessionStuckAttempts, fixture06PollDelay, func() bool {
		data, err := fixture06DispatchObject(ctx, p, "show doctor")
		if err != nil {
			return false
		}
		last = data
		var found bool
		row, found = doctorRowWithCode(data, code)
		return found
	})
	if row == nil {
		return fmt.Errorf("show doctor has no %s row; last answer %v", code, last)
	}
	message, _ := row["message"].(string)
	if !strings.Contains(message, addrLoopback) {
		return fmt.Errorf("%s row does not name the peer %s: %v", code, addrLoopback, row)
	}
	if row["fix"] != fix {
		return fmt.Errorf("%s row fix is %v, want %q: %v", code, row["fix"], fix, row)
	}
	var tb textbuf.Buffer
	_, err := os.Stderr.WriteString(tb.Str("OK: show doctor reports ").Str(code).Str(" for ").Str(addrLoopback).Str(" with fix ").Str(fix).Byte('\n').String())
	return err
}

// doctorRowWithCode answers the first diagnostic of a `show doctor` answer
// whose code is code, and whether one is.
func doctorRowWithCode(data map[string]any, code string) (map[string]any, bool) {
	diagnostics, ok := data["diagnostics"].([]any)
	if !ok {
		return nil, false
	}
	for _, raw := range diagnostics {
		entry, isObject := raw.(map[string]any)
		if !isObject {
			continue
		}
		if entry["code"] == code {
			return entry, true
		}
	}
	return nil, false
}
