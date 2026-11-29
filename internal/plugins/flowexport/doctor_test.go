package flowexport

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

func conntrackEnabledTree() *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	return tree
}

// stubConntrackAvailable overrides the runtime probe for the test and restores it.
func stubConntrackAvailable(t *testing.T, avail bool) {
	t.Helper()
	prev := nfConntrackAvailable
	nfConntrackAvailable = func() bool { return avail }
	t.Cleanup(func() { nfConntrackAvailable = prev })
}

func TestCheckConntrackTrackingWarnsWhenUnavailable(t *testing.T) {
	// VALIDATES: conntrack export enabled + nf_conntrack unavailable ->
	// doctor-flowexport-conntrack-unavailable (the silent generic-flood gap).
	stubConntrackAvailable(t, false)
	diags := checkConntrackTracking(registry.DoctorCheckContext{Tree: conntrackEnabledTree()})
	require.Len(t, diags, 1)
	assert.Equal(t, "doctor-flowexport-conntrack-unavailable", diags[0].Code)
	assert.Equal(t, "warning", diags[0].Severity)
}

func TestCheckConntrackTrackingSilentWhenAvailable(t *testing.T) {
	stubConntrackAvailable(t, true)
	assert.Empty(t, checkConntrackTracking(registry.DoctorCheckContext{Tree: conntrackEnabledTree()}))
}

func TestCheckConntrackTrackingSilentWhenDisabledOrAbsent(t *testing.T) {
	stubConntrackAvailable(t, false)
	// conntrack export disabled -> no warning even if unavailable.
	off := config.NewTree()
	off.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "false")
	assert.Empty(t, checkConntrackTracking(registry.DoctorCheckContext{Tree: off}))
	// flow-export absent, empty tree, nil tree -> no warning.
	assert.Empty(t, checkConntrackTracking(registry.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkConntrackTracking(registry.DoctorCheckContext{Tree: nil}))
}

func TestConntrackDoctorCheckRegistered(t *testing.T) {
	found := false
	for _, c := range registry.PluginDoctorChecks() {
		if c.Name == "flow-export-conntrack-tracking" {
			found = true
			break
		}
	}
	assert.True(t, found, "doctor check flow-export-conntrack-tracking not registered")
}

func TestNfConntrackAvailableImplNoPanic(t *testing.T) {
	// Smoke: the real probe returns a bool without panicking (result is
	// environment-dependent: true iff nf_conntrack is loaded on the test host).
	_ = nfConntrackAvailableImpl()
}

// collectorTree configures flow-export with one collector, so an exporter
// would be built and send an uptime.
func collectorTree() *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer("flow-export").AddListEntry("collector", "c1", config.NewTree())
	return tree
}

// stubHostBootClock overrides the boot clock read for the test and restores it.
func stubHostBootClock(t *testing.T, clock func() (time.Duration, error)) {
	t.Helper()
	t.Cleanup(SetHostBootClockForTest(clock))
}

func TestCheckBootClockWarnsWhenUnread(t *testing.T) {
	// VALIDATES: a collector configured + an unreadable host boot clock ->
	// doctor-flowexport-boot-clock-unread with a Fix and the clock's error as
	// evidence, the code exportEpoch's Warn line names.
	// PREVENTS: an uptime restarting at every reload with no doctor finding.
	stubHostBootClock(t, func() (time.Duration, error) { return 0, errors.New("clock refused") })
	diags := checkBootClock(registry.DoctorCheckContext{Tree: collectorTree()})
	require.Len(t, diags, 1)
	assert.Equal(t, "doctor-flowexport-boot-clock-unread", diags[0].Code)
	assert.Equal(t, "warning", diags[0].Severity)
	assert.NotEmpty(t, diags[0].Fix)
	assert.Contains(t, diags[0].Message, "clock refused")
}

func TestCheckBootClockSilentWhenRead(t *testing.T) {
	// VALIDATES: a readable boot clock answers no finding.
	stubHostBootClock(t, func() (time.Duration, error) { return 90 * time.Second, nil })
	assert.Empty(t, checkBootClock(registry.DoctorCheckContext{Tree: collectorTree()}))
}

func TestCheckBootClockSilentWithoutCollector(t *testing.T) {
	// VALIDATES: no collector, no flow-export section or no tree -> no
	// finding, even with the clock unreadable: no uptime is sent.
	stubHostBootClock(t, func() (time.Duration, error) { return 0, errors.New("clock refused") })
	noCollector := config.NewTree()
	noCollector.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	assert.Empty(t, checkBootClock(registry.DoctorCheckContext{Tree: noCollector}))
	assert.Empty(t, checkBootClock(registry.DoctorCheckContext{Tree: config.NewTree()}))
	assert.Empty(t, checkBootClock(registry.DoctorCheckContext{Tree: nil}))
}

func TestBootClockDoctorCheckRegistered(t *testing.T) {
	// VALIDATES: the flow-export plugin registers the check, declaring the code.
	for _, c := range registry.PluginDoctorChecks() {
		if c.Name == "flow-export-boot-clock" {
			assert.Equal(t, []string{"doctor-flowexport-boot-clock-unread"}, c.Codes)
			return
		}
	}
	t.Fatal("doctor check flow-export-boot-clock not registered")
}
