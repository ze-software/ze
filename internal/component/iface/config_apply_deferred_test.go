package iface

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

// errFakeNotReady is the answer ifacevpp.ensureChannel gives before the GoVPP
// handshake completes, wrapped the way the real backend wraps it.
var errFakeNotReady = fmt.Errorf("ifacevpp: VPP connector not ready: %w", ErrBackendNotReady)

// clearOwedApply drops an apply a test left owed, so the package-level state
// cannot reach the next test's vpp-ready handler.
func clearOwedApply(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		applyMu.Lock()
		owedApply = deferredApply{}
		applyMu.Unlock()
	})
}

// useBootID gives the test a kernel boot ID. A system that is not Linux has none, and an
// apply then warns that it cannot record the original device values.
func useBootID(t *testing.T) {
	t.Helper()
	previous := readBootIDFunc
	readBootIDFunc = func() (string, error) { return "test-boot", nil }
	t.Cleanup(func() { readBootIDFunc = previous })
}

// logFrom returns every record the package logger was given while fn ran, as
// slog text lines. The package logger discards by default, so what a deferred
// apply tells the operator is not observable any other way.
func logFrom(t *testing.T, fn func()) string {
	t.Helper()
	var out bytes.Buffer
	previous := loggerPtr.Load()
	loggerPtr.Store(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer loggerPtr.Store(previous)

	fn()
	return out.String()
}

// TestDummyCreatedBeforeVPPConnectsWaitsForTheConnection verifies that a
// dummy whose create the backend refuses as not ready is created once vpp
// connects, instead of failing the apply.
//
// VALIDATES: a not-ready create defers the whole apply without an error, and
// the vpp-ready handler performs it in full: the loopback, its LCP pair, its
// admin state and its addresses.
// PREVENTS: the measured defect. On the memory store the daemon reached the
// interface Config stage 1 ms after vpp began connecting, CreateDummy answered
// ErrBackendNotReady, applyConfig failed the stage, and the daemon exited
// (test/plugin vpp-loopback-reapply, vpp-loopback-reload-create).
func TestDummyCreatedBeforeVPPConnectsWaitsForTheConnection(t *testing.T) {
	useBootID(t)
	clearOwedApply(t)
	fb := setupFakeBackendForTest(t)
	fb.createDummyErr = map[string]error{"dum0": errFakeNotReady}
	cfg := testConfigWithAddresses()

	var errs []error
	deferLog := logFrom(t, func() { errs = applyConfig(cfg, nil, fb) })

	require.Empty(t, errs, "a backend that is not ready yet must not fail the apply")
	require.Contains(t, deferLog, "level=INFO",
		"the operator must learn the commit did not reach the dataplane yet")
	require.Contains(t, deferLog, "the committed interface config is not in the dataplane yet")
	require.False(t, fb.created["dum0"], "nothing can be created before the backend connects")
	require.True(t, applyIsOwed(), "the refused apply must be owed to the connection")

	// The handshake completes: the backend now answers.
	fb.createDummyErr = nil
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)
	performedLog := logFrom(t, func() { reconcileOnVPPConnected(&activeCfg) })

	require.True(t, fb.created["dum0"], "the deferred dummy must be created when vpp connects")
	require.Contains(t, performedLog, `level=INFO msg="iface config: deferred apply performed`,
		"the operator must learn the deferred apply landed")
	require.NotContains(t, performedLog, "level=WARN")
	require.Equal(t, "dum0", fb.lcpPairs["dum0"], "the loopback must get its LCP pair")
	require.Equal(t, "up", fb.adminSet["dum0"], "the loopback must be brought up")
	require.ElementsMatch(t, []string{"10.0.0.1/24", "10.0.0.2/24"}, fb.addrs["dum0"])
	require.False(t, applyIsOwed(), "a performed apply is no longer owed")
}

// TestDummyCreateStillNotReadyStaysOwed verifies that a vpp event whose
// backend still refuses the apply leaves it owed for the next event.
//
// VALIDATES: an owed apply survives a pass the backend refuses again.
// PREVENTS: an early or spurious ready signal consuming the only record of
// the apply, so the dummy is never created.
func TestDummyCreateStillNotReadyStaysOwed(t *testing.T) {
	clearOwedApply(t)
	fb := setupFakeBackendForTest(t)
	fb.createDummyErr = map[string]error{"dum0": errFakeNotReady}
	cfg := testConfigWithAddresses()

	require.Empty(t, applyConfig(cfg, nil, fb))
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)
	reconcileOnVPPConnected(&activeCfg)

	require.False(t, fb.created["dum0"])
	require.True(t, applyIsOwed(), "a pass the backend refused again must leave the apply owed")
}

// TestDummyCreateFailureStillFailsTheApply verifies that only the not-ready
// answer defers: any other create error fails the apply as before.
//
// VALIDATES: a real backend error is returned and nothing is owed.
// PREVENTS: the deferral swallowing a genuine failure, which would report a
// commit as applied when its dummy can never be made.
func TestDummyCreateFailureStillFailsTheApply(t *testing.T) {
	clearOwedApply(t)
	realErr := errors.New("netlink error: rtnetlink receive: permission denied")
	fb := setupFakeBackendForTest(t)
	fb.createDummyErr = map[string]error{"dum0": realErr}

	errs := applyConfig(testConfigWithAddresses(), nil, fb)

	require.NotEmpty(t, errs)
	require.ErrorIs(t, errs[0], realErr)
	require.False(t, applyIsOwed(), "a failed apply is not owed")
}

// TestLaterApplySupersedesOwedApply verifies that an apply arriving before
// the connection replaces the owed one, and is measured against what the
// dataplane was last told rather than against the owed config.
//
// VALIDATES: the later commit's config is the one that lands, and the owed
// config is never applied on top of it.
// PREVENTS: the vpp-ready handler re-applying a config the operator has
// already replaced.
func TestLaterApplySupersedesOwedApply(t *testing.T) {
	clearOwedApply(t)
	fb := setupFakeBackendForTest(t)
	fb.createDummyErr = map[string]error{"dum0": errFakeNotReady}
	first := testConfigWithAddresses()
	require.Empty(t, applyConfig(first, nil, fb))

	fb.createDummyErr = nil
	second := &ifaceConfig{Backend: vppBackendName, Dummy: []ifaceEntry{{Name: "dum1"}}}
	require.Empty(t, applyConfig(second, first, fb))
	require.True(t, fb.created["dum1"])
	require.False(t, applyIsOwed(), "the later apply supersedes the owed one")
	require.Empty(t, second.previousManaged,
		"the owed config never reached the dataplane, so it owns nothing the later apply may prune")

	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(second)
	reconcileOnVPPConnected(&activeCfg)
	require.False(t, fb.created["dum0"], "the superseded config must never be applied")
}

// TestReconcileOnVPPConnectedKeepsTheBackend verifies that the first
// connection of the process does not replace the backend, while a reconnect
// still does.
//
// VALIDATES: EventConnected runs against the backend it finds;
// reconcileOnVPPReady (EventReconnected) still reloads it.
// PREVENTS: the owed apply's loopbacks being forgotten. The vpp backend knows
// a loopback by its ze name only through its own name map, so a second
// connect-time pass that reloaded the backend (the post-subscription hand-off
// and EventConnected can both run) made the next apply create every loopback
// again.
func TestReconcileOnVPPConnectedKeepsTheBackend(t *testing.T) {
	clearOwedApply(t)
	var factoryCalls int
	err := RegisterBackend(vppBackendName, func() (Backend, error) {
		factoryCalls++
		return &fakeBackend{ifaces: map[string]fakeIface{}}, nil
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = CloseBackend()
		backendsMu.Lock()
		delete(backends, vppBackendName)
		backendsMu.Unlock()
	})
	require.NoError(t, LoadBackend(vppBackendName))
	first := GetBackend()

	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(testConfigWithAddresses())

	reconcileOnVPPConnected(&activeCfg)
	reconcileOnVPPConnected(&activeCfg)
	require.Equal(t, 1, factoryCalls, "a connect must not reload the backend")
	require.Same(t, first, GetBackend())

	reconcileOnVPPReady(&activeCfg)
	require.Equal(t, 2, factoryCalls, "a reconnect must reload the backend")
}

// TestOwedApplyThatFailsStaysOwed verifies that an owed apply the backend
// fails with a real error, once connected, stays owed, so the next commit is
// measured against what the dataplane was last told.
//
// VALIDATES: after the failed owed apply, applyIsOwed still answers true, and
// a later apply that names the owed config as previous is measured against
// the owed apply's own previous (nil here), so it inherits nothing the owed
// config would have owned.
// PREVENTS: the failed owed apply being forgotten, after which the next
// commit treats a config that never reached the dataplane as applied and
// skips or prunes on its account.
//
// It also VALIDATES that the failure is a warning of codeDoctorIfaceVPPRestore until a commit
// reaches the dataplane.
//
// MUTATION: remove the RaiseWarningFix of the commit made before vpp connected from
// reconcileOnVPPEvent, or clearRestoreFailure from applyConfig.
func TestOwedApplyThatFailsStaysOwed(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	clearOwedApply(t)
	fb := setupFakeBackendForTest(t)
	fb.createDummyErr = map[string]error{"dum0": errFakeNotReady}
	first := testConfigWithAddresses()
	require.Empty(t, applyConfig(first, nil, fb))

	realErr := errors.New("vpp: create_loopback: VNET_API_ERROR_INVALID_VALUE")
	fb.createDummyErr = map[string]error{"dum0": realErr}
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(first)
	failedLog := logFrom(t, func() { reconcileOnVPPConnected(&activeCfg) })

	require.False(t, fb.created["dum0"])
	var verdicts []string
	for line := range strings.SplitSeq(failedLog, "\n") {
		if strings.Contains(line, "the dataplane still runs the earlier interface config") {
			verdicts = append(verdicts, line)
		}
	}
	require.Len(t, verdicts, 1, "one warning carries every error of the failed apply")
	require.Contains(t, verdicts[0], "level=WARN")
	require.Contains(t, verdicts[0], "VNET_API_ERROR_INVALID_VALUE", "the warning must name the error")
	require.Contains(t, verdicts[0], "fix=", "the warning must name the fix")
	require.Contains(t, verdicts[0], "code="+codeDoctorIfaceVPPRestore)
	require.True(t, restoreWarned(), "ze show doctor names the config that did not reach the dataplane")
	require.NotContains(t, failedLog, "deferred apply performed")
	require.True(t, applyIsOwed(), "an owed apply that failed never reached the dataplane, so it is still owed")

	fb.createDummyErr = nil
	second := &ifaceConfig{Backend: vppBackendName, Dummy: []ifaceEntry{{Name: "dum1"}}}
	require.Empty(t, applyConfig(second, first, fb))
	require.True(t, fb.created["dum1"])
	require.False(t, applyIsOwed(), "the later apply supersedes the owed one")
	require.False(t, restoreWarned(), "the later apply reached the dataplane")
	require.Empty(t, second.previousManaged,
		"the failed owed config owns nothing the later apply may prune")
}

// twoMirrorCfg is a config with two dummies, each mirroring its ingress, so a
// mirror teardown reports one error per source.
func twoMirrorCfg() *ifaceConfig {
	return &ifaceConfig{
		Backend: "kernel",
		Dummy: []ifaceEntry{
			{Name: "mir0", Units: []unitEntry{{MirrorIngress: "cap0"}}},
			{Name: "mir1", Units: []unitEntry{{MirrorIngress: "cap0"}}},
		},
	}
}

// TestMirrorStepDefersOnlyWhenEveryErrorIsNotReady verifies recordAll, the
// answer to a step that reports several errors at once: it defers when every
// error is the not-ready answer, and fails the apply when any one is real.
//
// VALIDATES: two not-ready teardown errors leave the apply owed with no
// error; one not-ready and one real error fail the apply, return the real
// error, and leave nothing owed.
// PREVENTS: a real teardown failure being hidden behind a not-ready sibling,
// which would report the commit as waiting while the kernel keeps copying
// traffic the config no longer asks for.
func TestMirrorStepDefersOnlyWhenEveryErrorIsNotReady(t *testing.T) {
	realErr := errors.New("netlink error: refused")
	current := &ifaceConfig{
		Backend: "kernel",
		Dummy: []ifaceEntry{
			{Name: "mir0", Units: []unitEntry{{}}},
			{Name: "mir1", Units: []unitEntry{{}}},
		},
	}

	t.Run("all not ready", func(t *testing.T) {
		clearOwedApply(t)
		b := &fakeBackend{}
		previous := twoMirrorCfg()
		require.Empty(t, applyConfig(previous, nil, b))
		b.removeMirrorErr = map[string]error{"mir0": errFakeNotReady, "mir1": errFakeNotReady}

		require.Empty(t, applyConfig(current, previous, b))
		require.True(t, applyIsOwed())
	})

	t.Run("one real", func(t *testing.T) {
		clearOwedApply(t)
		b := &fakeBackend{}
		previous := twoMirrorCfg()
		require.Empty(t, applyConfig(previous, nil, b))
		b.removeMirrorErr = map[string]error{"mir0": errFakeNotReady, "mir1": realErr}

		errs := applyConfig(current, previous, b)
		require.NotEmpty(t, errs, "a real teardown failure must fail the apply")
		require.True(t, slices.ContainsFunc(errs, func(e error) bool { return errors.Is(e, realErr) }))
		require.False(t, applyIsOwed(), "a failed apply is not owed")
	})
}

// callCountingBackend wraps fakeBackend and counts every backend invocation so
// tests can prove a guarded reconcile issued zero calls.
type callCountingBackend struct {
	*fakeBackend
	calls int
}

func (b *callCountingBackend) ListInterfaces() ([]InterfaceInfo, error) {
	b.calls++
	return b.fakeBackend.ListInterfaces()
}

func (b *callCountingBackend) GetInterface(name string) (*InterfaceInfo, error) {
	b.calls++
	return b.fakeBackend.GetInterface(name)
}

func (b *callCountingBackend) GetLink(name string) (*InterfaceInfo, error) {
	b.calls++
	return b.fakeBackend.GetLink(name)
}

func (b *callCountingBackend) CreateDummy(name string) error {
	b.calls++
	return b.fakeBackend.CreateDummy(name)
}

func (b *callCountingBackend) AddAddress(ifaceName, cidr string) error {
	b.calls++
	return b.fakeBackend.AddAddress(ifaceName, cidr)
}

func (b *callCountingBackend) RemoveAddress(ifaceName, cidr string) error {
	b.calls++
	return b.fakeBackend.RemoveAddress(ifaceName, cidr)
}

// TestRegistryReconcileWaitsForOwedApply verifies AC-2: while applyIsOwed() is
// true, reconcileOnRegistryChange returns immediately without touching the
// backend or warning, and applyOwedConfig installs the registered owned
// address once VPP connects; when applyIsOwed() is false,
// reconcileOnRegistryChange reconciles immediately.
//
// VALIDATES: AC-2 -- owed apply suppresses registry-driven reconciles until
// VPP connects and applyOwedConfig lands the deferred config together with
// ownedAddresses(); non-owed registry changes still apply immediately.
// PREVENTS: registry mutations during a deferred VPP apply issuing backend
// calls and WARN logs against devices that have not yet been created.
func TestRegistryReconcileWaitsForOwedApply(t *testing.T) {
	useBootID(t)
	clearOwedApply(t)
	resetAddressOwners(t)

	fb := &fakeBackend{ifaces: map[string]fakeIface{}}
	cb := &callCountingBackend{fakeBackend: fb}
	backendName := "test-" + t.Name()
	require.NoError(t, RegisterBackend(backendName, func() (Backend, error) { return cb, nil }))
	t.Cleanup(func() {
		_ = CloseBackend()
		backendsMu.Lock()
		delete(backends, backendName)
		backendsMu.Unlock()
	})
	require.NoError(t, LoadBackend(backendName))

	const owner = "test-owed-apply-owner"
	t.Cleanup(func() { UnregisterOwnedAddresses(owner) })

	// Defer an apply on ErrBackendNotReady so applyIsOwed() becomes true.
	fb.createDummyErr = map[string]error{"dum0": errFakeNotReady}
	cfg := testConfigWithAddresses()
	require.Empty(t, applyConfig(cfg, nil, cb))
	require.True(t, applyIsOwed(), "deferred apply must mark applyIsOwed()")

	// Register an owned address while the apply is owed, then invoke
	// reconcileOnRegistryChange directly.
	require.NoError(t, RegisterOwnedAddresses("dum0", owner, []string{"192.0.2.10/32"}))
	var activeCfg atomic.Pointer[ifaceConfig]
	activeCfg.Store(cfg)

	cb.calls = 0
	registryLog := logFrom(t, func() { reconcileOnRegistryChange(&activeCfg) })

	require.Zero(t, cb.calls, "reconcileOnRegistryChange must issue zero backend calls while applyIsOwed() is true")
	require.NotContains(t, registryLog, "level=WARN", "reconcileOnRegistryChange must emit no WARN logs while applyIsOwed() is true")
	require.True(t, applyIsOwed(), "owed apply must stay intact after skipped registry reconcile")
	require.False(t, fb.created["dum0"])
	require.Empty(t, fb.addrs["dum0"])

	// VPP connects: applyOwedConfig runs and installs both the deferred config
	// addresses and the live ownedAddresses() snapshot.
	fb.createDummyErr = nil
	connectLog := logFrom(t, func() { reconcileOnVPPConnected(&activeCfg) })
	require.NotContains(t, connectLog, "level=WARN")
	require.False(t, applyIsOwed(), "applyOwedConfig must clear applyIsOwed() on success")
	require.True(t, fb.created["dum0"])
	require.ElementsMatch(t, []string{"10.0.0.1/24", "10.0.0.2/24", "192.0.2.10/32"}, fb.addrs["dum0"])

	// Negative control: once applyIsOwed() is false, a new registry mutation
	// reconciles immediately and installs the newly registered address.
	require.NoError(t, RegisterOwnedAddresses("dum0", owner, []string{"192.0.2.10/32", "192.0.2.11/32"}))
	cb.calls = 0
	afterLog := logFrom(t, func() { reconcileOnRegistryChange(&activeCfg) })
	require.NotContains(t, afterLog, "level=WARN")
	require.Positive(t, cb.calls, "reconcileOnRegistryChange must reconcile immediately when applyIsOwed() is false")
	require.ElementsMatch(t, []string{"10.0.0.1/24", "10.0.0.2/24", "192.0.2.10/32", "192.0.2.11/32"}, fb.addrs["dum0"])
}
