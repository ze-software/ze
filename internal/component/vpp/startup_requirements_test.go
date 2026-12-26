// Design: docs/research/vpp-deployment-reference.md -- startup configuration transactions
// Related: startup_lifecycle_test.go -- the lifecycle fixture these tests run

package vpp

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/config"
)

// startupLiveVPP stands for the VPP behind the API socket. It answers for every
// message except the absent ones, and records what it was asked. One goroutine
// uses it at a time.
type startupLiveVPP struct {
	absent []string
	asked  []string
}

type startupLiveConnection struct {
	*recordingConnection
	vpp *startupLiveVPP
}

func (c startupLiveConnection) NewAPIChannel() (api.Channel, error) {
	return startupLiveChannel{vpp: c.vpp}, nil
}

type startupLiveChannel struct {
	api.Channel
	vpp *startupLiveVPP
}

func (startupLiveChannel) SetReplyTimeout(time.Duration) {}

func (startupLiveChannel) Close() {}

func (c startupLiveChannel) CheckCompatiblity(messages ...api.Message) error {
	var refused []string
	for _, message := range messages {
		c.vpp.asked = append(c.vpp.asked, message.GetMessageName())
		if slices.Contains(c.vpp.absent, message.GetMessageName()) {
			refused = append(refused, message.GetMessageName())
		}
	}
	if len(refused) != 0 {
		return &api.CompatibilityError{IncompatibleMessages: refused}
	}
	return nil
}

func (v *startupLiveVPP) connector() *Connector {
	return &Connector{connected: true, generation: 1,
		conn: startupLiveConnection{recordingConnection: new(recordingConnection), vpp: v}}
}

// startupNeed is a feature that needs plugin for one message of its own, named
// after the feature.
func startupNeed(t *testing.T, name, plugin string) startupFeature {
	t.Helper()
	feature, err := newStartupFeature(name, StartupFeature{
		Plugin: plugin, Enabled: func(*config.Tree) (bool, error) { return true, nil },
		Runtime: &StartupRuntime{Messages: []api.Message{&startupProbeMessage{name: name + "_request", crc: "1234abcd"}},
			Code: "doctor-vpp-probe-plugin", Fix: "ze doctor"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return feature
}

func startupNeedSettings(features ...startupFeature) *VPPSettings {
	return &VPPSettings{Enabled: true, External: true, APISocket: "/run/vpp/api.sock", startup: features}
}

// startWithLiveVPP starts the lifecycle for settings on a VPP that passed the
// check the manager makes before readiness.
func startWithLiveVPP(t *testing.T, settings *VPPSettings, connector *Connector) (
	*vppLifecycle, *startupLifecycleProbe, <-chan *startupLifecycleProbe) {
	t.Helper()
	runtime, runs := startupLifecycleTestRuntime(t)
	if err := runtime.Install(settings); err != nil {
		t.Fatal(err)
	}
	started := startupLifecycleCall(runtime.Start)
	first := <-runs
	first.ready <- first.requirements.check(t.Context(), connector)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	return runtime, first, runs
}

func requireNoReplacement(t *testing.T, first *startupLifecycleProbe, runs <-chan *startupLifecycleProbe) {
	t.Helper()
	select {
	case <-first.stopped:
		t.Fatal("the running VPP was stopped")
	case <-runs:
		t.Fatal("another VPP was started")
	default:
	}
}

// A commit that moves the only need for a plugin from one feature to another
// asks for the VPP that already runs. The new feature's messages are checked on
// it at once, and on the VPP of a later crash restart.
//
// VALIDATES: a moved need restarts nothing and is still checked.
// PREVENTS: a forwarding outage for a commit that changes nothing in
// startup.conf, and a crash restart accepted for the settings before the move.
func TestVPPMovedPluginNeedKeepsRunningVPP(t *testing.T) {
	vpp := &startupLiveVPP{}
	connector := vpp.connector()
	before := startupNeedSettings(startupNeed(t, "first", "probe_plugin.so"))
	after := startupNeedSettings(startupNeed(t, "second", "probe_plugin.so"))
	runtime, first, runs := startWithLiveVPP(t, before, connector)

	vpp.asked = nil
	if err := runtime.Install(after); err != nil {
		t.Fatal(err)
	}
	requireNoReplacement(t, first, runs)
	if !slices.Equal(vpp.asked, []string{"second_request"}) {
		t.Fatalf("the running VPP was asked for %v", vpp.asked)
	}

	vpp.asked = nil
	if err := first.requirements.check(t.Context(), connector); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(vpp.asked, []string{"second_request"}) {
		t.Fatalf("a crash restart asked for %v", vpp.asked)
	}

	vpp.asked = nil
	if err := runtime.Install(before); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	requireNoReplacement(t, first, runs)
	if !slices.Equal(vpp.asked, []string{"first_request"}) {
		t.Fatalf("rollback asked for %v", vpp.asked)
	}
}

// VALIDATES: a running VPP that lacks a message of the new feature refuses the
// commit, and stays in use with the previous settings.
// PREVENTS: a plugin of the right name and the wrong release accepted because
// the process was not replaced.
func TestVPPMovedPluginNeedRefusedKeepsPreviousSettings(t *testing.T) {
	vpp := &startupLiveVPP{absent: []string{"second_request"}}
	connector := vpp.connector()
	before := startupNeedSettings(startupNeed(t, "first", "probe_plugin.so"))
	runtime, first, runs := startWithLiveVPP(t, before, connector)

	err := runtime.Install(startupNeedSettings(startupNeed(t, "second", "probe_plugin.so")))
	if _, incompatible := errors.AsType[*api.CompatibilityError](err); !incompatible {
		t.Fatalf("install=%v, want the message refusal", err)
	}
	requireNoReplacement(t, first, runs)
	if runtime.settings != before {
		t.Fatal("a refused candidate replaced the settings in force")
	}

	vpp.asked = nil
	if err := first.requirements.check(t.Context(), connector); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(vpp.asked, []string{"first_request"}) {
		t.Fatalf("after the refusal a crash restart asked for %v", vpp.asked)
	}
}

// Between a crash and the restart no VPP can be asked, so the move takes the
// path that waits for one.
func TestVPPMovedPluginNeedReplacesUnreachableVPP(t *testing.T) {
	connector := (&startupLiveVPP{}).connector()
	runtime, first, runs := startWithLiveVPP(t, startupNeedSettings(startupNeed(t, "first", "probe_plugin.so")), connector)
	connector.mu.Lock()
	connector.connected = false
	connector.mu.Unlock()

	installed := startupLifecycleCall(func() error {
		return runtime.Install(startupNeedSettings(startupNeed(t, "second", "probe_plugin.so")))
	})
	second := <-runs
	select {
	case <-first.stopped:
	default:
		t.Fatal("the replacement started before the old VPP stopped")
	}
	second.ready <- nil
	if err := <-installed; err != nil {
		t.Fatal(err)
	}
}

func TestStartsSameVPP(t *testing.T) {
	policer := startupNeed(t, "first", "probe_plugin.so")
	otherOwner := startupNeed(t, "second", "probe_plugin.so")
	otherPlugin := startupNeed(t, "third", "another_plugin.so")
	withSection := startupNeed(t, "fourth", "probe_plugin.so")
	withSection.section = "probe"
	withFlag := withSection
	withFlag.flags = []string{"flag"}
	otherSocket := startupNeedSettings(policer)
	otherSocket.APISocket = "/run/other/api.sock"

	for _, tc := range []struct {
		name               string
		running, candidate *VPPSettings
		same               bool
	}{
		{name: "another owner of the plugin", running: startupNeedSettings(policer), candidate: startupNeedSettings(otherOwner), same: true},
		{name: "a second owner of the plugin", running: startupNeedSettings(policer), candidate: startupNeedSettings(policer, otherOwner), same: true},
		{name: "plugins in another order", running: startupNeedSettings(policer, otherPlugin), candidate: startupNeedSettings(otherPlugin, otherOwner), same: true},
		{name: "one more plugin", running: startupNeedSettings(policer), candidate: startupNeedSettings(policer, otherPlugin)},
		{name: "one plugin fewer", running: startupNeedSettings(policer), candidate: startupNeedSettings()},
		{name: "one more section", running: startupNeedSettings(policer), candidate: startupNeedSettings(withSection)},
		{name: "another flag", running: startupNeedSettings(withSection), candidate: startupNeedSettings(withFlag)},
		{name: "another vpp block", running: startupNeedSettings(policer), candidate: otherSocket},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := startsSameVPP(tc.running, tc.candidate); got != tc.same {
				t.Fatalf("same=%v, want %v", got, tc.same)
			}
		})
	}
}

// VPP refuses a plugin that startup.conf names twice, so features that need the
// same plugin and own no section must share one block.
func TestStartupFeaturesShareOnePluginBlock(t *testing.T) {
	settings := startupNeedSettings(startupNeed(t, "first", "probe_plugin.so"), startupNeed(t, "second", "probe_plugin.so"))
	var out bytes.Buffer
	if err := GenerateStartupConf(&out, settings, testHostInventory()); err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(out.String(), "plugin probe_plugin.so"); count != 1 {
		t.Fatalf("the plugin is named %d times, want once:\n%s", count, out.String())
	}
}

// TestStartsSameVPPHotReloadStats verifies the hot-reload seam: changing
// stats.groups or stats.poll-interval keeps startsSameVPP true so managed VPP
// stays running, while changing stats.segment-size, stats.socket-path, or
// stats.per-node-counters returns false because startup.conf changes.
//
// VALIDATES: AC-2, AC-5 -- hot-reload vs restart classification in startsSameVPP.
// PREVENTS: unnecessary managed VPP restarts on telemetry-only edits or missed
// restarts when statseg startup.conf directives change.
func TestStartsSameVPPHotReloadStats(t *testing.T) {
	base := func() *VPPSettings {
		return &VPPSettings{
			Enabled:   true,
			APISocket: "/run/vpp/api.sock",
			Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
			Stats: StatsSettings{
				SegmentSize:     "512M",
				SocketPath:      "/run/vpp/stats.sock",
				PollInterval:    30,
				Groups:          nil,
				GroupsExplicit:  false,
				PerNodeCounters: false,
				ExplicitStats:   false,
			},
			LCP: LCPSettings{Enabled: true, Sync: true, AutoSubint: true},
		}
	}

	for _, tc := range []struct {
		name   string
		mutate func(*VPPSettings)
		same   bool
	}{
		{
			name: "selecting explicit groups hot-reloads",
			mutate: func(s *VPPSettings) {
				s.Stats.Groups = []string{StatGroupInterfaces, StatGroupErrors}
				s.Stats.GroupsExplicit = true
				s.Stats.ExplicitStats = true
			},
			same: true,
		},
		{
			name: "changing poll-interval hot-reloads",
			mutate: func(s *VPPSettings) {
				s.Stats.PollInterval = 10
				s.Stats.ExplicitStats = true
			},
			same: true,
		},
		{
			name: "changing segment-size restarts VPP",
			mutate: func(s *VPPSettings) {
				s.Stats.SegmentSize = "1G"
				s.Stats.ExplicitStats = true
			},
			same: false,
		},
		{
			name: "changing socket-path restarts VPP",
			mutate: func(s *VPPSettings) {
				s.Stats.SocketPath = "/run/vpp/stats2.sock"
				s.Stats.ExplicitStats = true
			},
			same: false,
		},
		{
			name: "toggling per-node-counters restarts VPP",
			mutate: func(s *VPPSettings) {
				s.Stats.PerNodeCounters = true
				s.Stats.ExplicitStats = true
			},
			same: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			running := base()
			candidate := base()
			tc.mutate(candidate)
			if got := startsSameVPP(running, candidate); got != tc.same {
				t.Fatalf("startsSameVPP() = %v, want %v", got, tc.same)
			}
		})
	}
}
