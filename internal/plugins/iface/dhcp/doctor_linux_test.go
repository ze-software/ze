// Design: docs/features/interfaces.md -- DHCPv6 DAD unreported diagnostic wording

//go:build linux

package ifacedhcp

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
)

// TestDHCPv6DADUnreportedMessageUpdated verifies AC-2 (Decision C-6): dadUnreported
// keeps CodeDoctorIfaceStateUnread and its DAD-outcome explanation while removing
// the stale claim that operators must switch to the kernel iface backend.
func TestDHCPv6DADUnreportedMessageUpdated(t *testing.T) {
	r := newV6Rig(t, dHCPConfig{PDRequested: true})
	r.srv.serve = leaseServer(leaseLongPD, false, false)
	r.backend.dadUnreported = true
	r.startWorker()
	r.runUntil(3 * time.Second)

	r.logs.mu.Lock()
	records := append([]capturedLog(nil), r.logs.records...)
	r.logs.mu.Unlock()

	var matched []capturedLog
	for _, rec := range records {
		if rec.level == slog.LevelWarn && rec.attrs["code"] == iface.CodeDoctorIfaceStateUnread {
			matched = append(matched, rec)
		}
	}
	require.Len(t, matched, 1, "expected one Warn coded %s", iface.CodeDoctorIfaceStateUnread)
	assert.Contains(t, matched[0].msg, "duplicate address detection outcome")
	assert.Contains(t, matched[0].msg, "ze show doctor")
	assert.NotContains(t, matched[0].msg, "kernel iface backend")
	assert.NotContains(t, matched[0].msg, "kernel backend")
}
