// Design: docs/architecture/doctor-and-health-checks.md -- doctor event reporting for bgp-announce.
// Related: registry.go -- timed announcement expiry and withdraw-withheld logging.
// Related: register_doctor_codes.go -- codeDoctorBGPTimedWithdrawRefused registration.

package announce

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
)

type doctorLogBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *doctorLogBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *doctorLogBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureAnnounceLogs(t *testing.T, level slog.Level) *doctorLogBuf {
	t.Helper()
	buf := &doctorLogBuf{}
	l := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: level}))
	prev := announceLogger
	announceLogger = func() *slog.Logger { return l }
	t.Cleanup(func() { announceLogger = prev })
	return buf
}

// TestDoctorTimedWithdrawRefusedRaisesEventAndLogsCode proves AC-35: when a
// timed announcement expires and its automatic withdrawal is refused, the
// registry raises a transient error event under doctor-bgp-timed-withdraw-refused
// whose Fix names the manual withdraw command for that route, and logs Error
// carrying the registered doctor code.
//
// VALIDATES: AC-35 (cmd/announce/registry.go).
// PREVENTS: a refused timed withdrawal silently stranding an untracked route on a peer.
func TestDoctorTimedWithdrawRefusedRaisesEventAndLogsCode(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	meta := diagnostic.Lookup(codeDoctorBGPTimedWithdrawRefused)
	require.NotNil(t, meta, "codeDoctorBGPTimedWithdrawRefused must be registered")
	assert.Equal(t, codeDoctorBGPTimedWithdrawRefused, meta.Code)

	logs := captureAnnounceLogs(t, slog.LevelWarn)

	refusal := errors.New("bus filter refused bgp:update from endpoint")
	r := NewRegistry(func(_ *selector.Selector, _ types.NLRIBatch, _ plugin.Sender) error {
		return refusal
	})

	pfx4 := netip.MustParsePrefix("198.51.100.0/24")
	batch4 := types.NLRIBatch{
		Family: family.IPv4Unicast,
		NLRIs:  []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, pfx4, 0, false)},
	}
	id4, err := r.Announce("mitigation", "ddos", selector.ParseDefault("192.0.2.1"), batch4, "cli", plugin.OperatorSender(), 0)
	require.NoError(t, err)
	r.withdrawEntryByTimer(id4)

	errs := report.Errors(0)
	require.Len(t, errs, 1)
	assert.Equal(t, reportSourceBGPAnnounce, errs[0].Source)
	assert.Equal(t, codeDoctorBGPTimedWithdrawRefused, errs[0].Code)
	assert.Equal(t, report.SeverityError, errs[0].Severity)
	assert.Contains(t, errs[0].Message, refusal.Error())
	assert.Contains(t, errs[0].Message, "192.0.2.1")
	assert.Equal(t, "ze send bgp 192.0.2.1 update text nlri del 198.51.100.0/24", errs[0].Fix)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPTimedWithdrawRefused)

	// Non-IPv4-unicast uses the `mp <family> del` withdraw syntax.
	pfx6 := netip.MustParsePrefix("2001:db8::/32")
	batch6 := types.NLRIBatch{
		Family: family.IPv6Unicast,
		NLRIs:  []nlri.NLRI{nlri.NewINET(family.IPv6Unicast, pfx6, 0, false)},
	}
	id6, err := r.Announce("mitigation", "v6", selector.ParseDefault("192.0.2.2"), batch6, "cli", plugin.OperatorSender(), 0)
	require.NoError(t, err)
	r.withdrawEntryByTimer(id6)

	errs = report.Errors(0)
	require.Len(t, errs, 2)
	assert.Equal(t, "ze send bgp 192.0.2.2 update text mp ipv6/unicast del 2001:db8::/32", errs[0].Fix)
}

// TestDoctorTimedWithdrawAcceptedIsClean proves a timed announcement whose
// automatic withdrawal succeeds raises no doctor event and emits no error log.
//
// VALIDATES: AC-35 negative path (healthy expiry).
// PREVENTS: false-positive error events on normal timed announcement expiry.
func TestDoctorTimedWithdrawAcceptedIsClean(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	logs := captureAnnounceLogs(t, slog.LevelWarn)
	r := NewRegistry(func(_ *selector.Selector, _ types.NLRIBatch, _ plugin.Sender) error {
		return nil
	})
	id, err := r.Announce("mitigation", "ok", selector.ParseDefault("192.0.2.1"),
		types.NLRIBatch{Family: family.IPv4Unicast}, "cli", plugin.OperatorSender(), 0)
	require.NoError(t, err)
	r.withdrawEntryByTimer(id)

	assert.Empty(t, report.Errors(0))
	assert.Empty(t, logs.String())
}

// TestDoctorWithdrawWithheldLoggedAtInfo proves AC-84: an RFC 4271 withheld
// withdrawal (route never advertised on the session) succeeds and logs at Info,
// never Warn or Error.
//
// VALIDATES: AC-84 (cmd/announce/registry.go).
// PREVENTS: a successful withdraw-withheld outcome appearing as an uncovered Warn site.
func TestDoctorWithdrawWithheldLoggedAtInfo(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	logs := captureAnnounceLogs(t, slog.LevelInfo)
	r := NewRegistry(func(_ *selector.Selector, _ types.NLRIBatch, _ plugin.Sender) error {
		return route.ErrWithdrawWithheld
	})
	_, err := r.Announce("mitigation", "never-sent", selector.ParseDefault("192.0.2.1"),
		types.NLRIBatch{Family: family.IPv4Unicast}, "cli", plugin.OperatorSender(), time.Hour)
	require.NoError(t, err)

	n, err := r.withdrawAll("192.0.2.1")
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Empty(t, report.Errors(0))
	assert.Contains(t, logs.String(), "level=INFO")
	assert.Contains(t, logs.String(), "withdraw withheld")
	assert.NotContains(t, logs.String(), "level=WARN")
	assert.NotContains(t, logs.String(), "level=ERROR")
}

// TestDoctorWithdrawHeldForRIBLoggedAtInfo proves that a direct withdrawal held
// back for the RIB's selected route succeeds cleanly across batch, by-ID, and
// timer expiry paths without raising a doctor error.
//
// VALIDATES: spec item 15 (route.ErrWithdrawHeldForRIB handling in cmd/announce/registry.go).
// PREVENTS: a RIB-held direct withdrawal failing as a hard error or doctor fault.
func TestDoctorWithdrawHeldForRIBLoggedAtInfo(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	logs := captureAnnounceLogs(t, slog.LevelInfo)
	r := NewRegistry(func(_ *selector.Selector, _ types.NLRIBatch, _ plugin.Sender) error {
		return route.ErrWithdrawHeldForRIB
	})

	_, err := r.Announce("mitigation", "batch", selector.ParseDefault("192.0.2.1"),
		types.NLRIBatch{Family: family.IPv4Unicast}, "cli", plugin.OperatorSender(), time.Hour)
	require.NoError(t, err)
	n, err := r.withdrawAll("192.0.2.1")
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	idByID, err := r.Announce("mitigation", "by-id", selector.ParseDefault("192.0.2.1"),
		types.NLRIBatch{Family: family.IPv4Unicast}, "cli", plugin.OperatorSender(), time.Hour)
	require.NoError(t, err)
	found, err := r.withdrawEntryByID("192.0.2.1", idByID)
	require.NoError(t, err)
	assert.True(t, found)

	idTimer, err := r.Announce("mitigation", "timer", selector.ParseDefault("192.0.2.1"),
		types.NLRIBatch{Family: family.IPv4Unicast}, "cli", plugin.OperatorSender(), 0)
	require.NoError(t, err)
	r.withdrawEntryByTimer(idTimer)

	assert.Empty(t, report.Errors(0))
	assert.Contains(t, logs.String(), "level=INFO")
	assert.Contains(t, logs.String(), "held back for RIB selected route")
	assert.NotContains(t, logs.String(), "level=WARN")
	assert.NotContains(t, logs.String(), "level=ERROR")
}
