// Design: docs/features/dns-resolver.md -- where the router's servers come from
// Related: ra_rdnss.go -- discardWarnDue

package iface

import (
	"log/slog"
	"testing"
	"time"
)

// VALIDATES: discarded RDNSS options log one line in each interval for an interface.
// PREVENTS: a host on the link filling the log with bad options.
func TestDiscardedOptionsLogOneLineInEachInterval(t *testing.T) {
	p := newRARDNSS(nil, slog.New(slog.DiscardHandler))
	start := time.Unix(1_000_000, 0)
	for _, step := range []struct {
		device string
		after  time.Duration
		want   bool
	}{
		{"eth0", 0, true},
		{"eth0", discardWarnInterval - 1, false},
		{"eth1", discardWarnInterval - 1, true},
		{"eth0", discardWarnInterval, true},
	} {
		if got := p.discardWarnDue(step.device, start.Add(step.after)); got != step.want {
			t.Errorf("%s after %s: line %v, want %v", step.device, step.after, got, step.want)
		}
	}
}
