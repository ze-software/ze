// Design: docs/architecture/vpp-direct-start.md -- an adopted VPP that lacks a plugin which the configuration enables.
package vpp

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// firewallNeed is a feature like those of the firewall: VPP must not run without plugin.
func firewallNeed(t *testing.T, name, plugin string) startupFeature {
	t.Helper()
	feature := startupNeed(t, name, plugin)
	feature.neededBy = "the firewall"
	return feature
}

func adoptedWarning(t *testing.T) (message, fix string, present bool) {
	t.Helper()
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code != doctorVPPModuleMissingCode {
			continue
		}
		if warnings[i].Subject == adoptedVPPSubject {
			return warnings[i].Message, warnings[i].Fix, true
		}
	}
	return "", "", false
}

// VALIDATES: AC-30: an old VPP without a plugin of the firewall is ended before Ze asks
// or programs anything in it and before the ready event, and VPP is started after its
// end. It is known from start-modules, and for a VPP without that list from its answer.
// PREVENTS: a VPP that forwards without the rules of the firewall.
func TestAdoptedVPPWithoutTheFirewallPluginIsReplaced(t *testing.T) {
	for _, plugin := range []string{"acl_plugin.so", "nat_plugin.so", "policer_plugin.so"} {
		for _, unit := range []string{"", commitTestUnit} {
			for _, listed := range []bool{true, false} {
				name := plugin + map[string]string{"": " without systemd", commitTestUnit: " in its unit"}[unit] +
					map[bool]string{true: "", false: " and without a list"}[listed]
				t.Run(name, func(t *testing.T) {
					events := captureVPPEvents(t)
					rig := newOldVPPRig(t, firewallNeed(t, "probe", plugin))
					if unit != "" {
						rig.holdInUnit(t, unit)
					}
					rig.give(t, plugin)
					if !listed {
						if err := os.Remove(rig.files.path(vppStartModulesFile)); err != nil {
							t.Fatal(err)
						}
						rig.api.absent = []string{"probe_request"}
					}
					_, err := rig.start(t)
					rig.requireStartAfterTheEnd(t, err)
					if !rig.old.isDead() {
						t.Error("the VPP without the plugin still runs")
					}
					if got := rig.commands(); len(got) != 0 {
						t.Errorf("the VPP without the plugin got %q", got)
					}
					if got := eventNames(events()); len(got) != 0 {
						t.Errorf("the VPP without the plugin made the events %q", got)
					}
					if _, _, present := adoptedWarning(t); present {
						t.Error("a VPP that Ze replaced is reported as one that stays")
					}
				})
			}
		}
	}
}

// VALIDATES: AC-30: only the answer that VPP knows none of the messages says that the
// plugin is absent. A timeout, a lost connection, a connection lost during that answer and
// a plugin with messages of another layout end no VPP, and that VPP is not used.
// PREVENTS: an outage because one question got no answer.
func TestNoAnswerIsNoAbsentPlugin(t *testing.T) {
	unknown := &api.CompatibilityError{IncompatibleMessages: []string{"probe_request"}}
	for name, prepare := range map[string]func(*oldVPPRig){
		"timeout":         func(rig *oldVPPRig) { rig.apiAnswer = func() error { return context.DeadlineExceeded } },
		"lost connection": func(rig *oldVPPRig) { rig.apiAnswer = func() error { return io.EOF } },
		"lost during the answer": func(rig *oldVPPRig) {
			rig.apiAnswer = func() error {
				rig.m.connector.Close()
				return unknown
			}
		},
		"another layout": func(rig *oldVPPRig) {
			feature := rig.m.settings.startup[0]
			runtime := *feature.runtime
			runtime.messages = append(slices.Clone(runtime.messages), startupAPIMessage{name: "probe_reply", crc: "1234abcd"})
			rig.m.settings.startup[0].runtime = &runtime
			rig.api.absent = []string{"probe_request"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			events := captureVPPEvents(t)
			rig := newOldVPPRig(t, firewallNeed(t, "probe", "acl_plugin.so"))
			if err := os.Remove(rig.files.path(vppStartModulesFile)); err != nil {
				t.Fatal(err)
			}
			prepare(rig)
			if _, err := rig.start(t); err == nil {
				t.Error("a VPP that may lack the plugin of the firewall was used")
			}
			rig.requireUntouched(t)
			if slices.Contains(eventNames(events()), vppevents.EventConnected) {
				t.Error("that VPP was published as ready")
			}
		})
	}
}

// VALIDATES: AC-30: a VPP that lacks another plugin is used, with the same process. Ze
// does not ask it for the messages of that plugin, says that LCP is off when the LCP
// plugin is the absent one, and warns with the text of the spec's example 15, on the
// report bus and in ze doctor. The end of a refused start does not end that warning.
// PREVENTS: an outage for a plugin that nothing needs to forward safely, and an LCP
// command to a VPP that does not know it.
func TestAdoptedVPPMayLackAPlugin(t *testing.T) {
	rig := newOldVPPRig(t, startupNeed(t, "other", "gre_plugin.so"), startupNeed(t, "tunnel", "vxlan_plugin.so"))
	rig.api.absent = []string{"tunnel_request"}
	rig.give(t, "vxlan_plugin.so")
	if _, err := rig.start(t); err != nil {
		t.Fatalf("a VPP without vxlan_plugin.so was not used: %v", err)
	}
	rig.requireUntouched(t)
	if want := []string{"other_request"}; !slices.Equal(rig.api.asked, want) {
		t.Errorf("that VPP was asked for %q, want %q", rig.api.asked, want)
	}

	const problem = "VPP runs without vxlan_plugin.so, which the configuration enables"
	clearStartRefusalReports()
	message, fix, present := adoptedWarning(t)
	if !present {
		t.Fatal("the report bus does not carry the warning")
	}
	if !strings.HasPrefix(message, problem) || fix != "ze request restart" {
		t.Errorf("the warning is %q with the fix %q", message, fix)
	}
	report.ClearWarning(processReportSource, doctorVPPModuleMissingCode, adoptedVPPSubject)

	realInode := pidfdInodeFn
	t.Cleanup(func() { pidfdInodeFn = realInode })
	pidfdInodeFn = func(int) (uint64, error) { return checkTestInode, nil }
	var conf bytes.Buffer
	if err := GenerateStartupConf(&conf, rig.m.settings, CPUInventory{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.files.path(vppStartupConfFile), conf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	findings := absentPluginFindings(rig.files)
	if len(findings) != 1 {
		t.Fatalf("ze doctor reports %+v, want one finding", findings)
	}
	if got := findings[0]; got.Severity != diagnostic.SeverityWarning || got.Code != doctorVPPModuleMissingCode ||
		got.Fix != fix || !strings.HasPrefix(got.Message, problem) {
		t.Errorf("ze doctor reports %+v", got)
	}
}

// VALIDATES: AC-30: the LCP plugin is the absent one, in start-modules and, without that
// list, in what VPP answers. Ze uses that VPP and says that it has no LCP.
// PREVENTS: an interface that fails because VPP refuses each LCP command.
func TestAdoptedVPPWithoutLCPGetsNoLCPCommand(t *testing.T) {
	for name, listed := range map[string]bool{"in the list": true, "in the answer": false} {
		t.Run(name, func(t *testing.T) {
			before, set := GetActiveLCPSettings()
			t.Cleanup(func() { setActiveLCPSettings(before, set) })
			rig := newOldVPPRig(t)
			rig.m.settings.LCP.Enabled = true
			setActiveLCPSettings(rig.m.settings.LCP, true)
			rig.give(t, pluginLinuxCP)
			if !listed {
				if err := os.Remove(rig.files.path(vppStartModulesFile)); err != nil {
					t.Fatal(err)
				}
				rig.api.absent = []string{"lcp_osi_proto_enable", "lcp_osi_proto_enable_reply"}
			}
			if _, err := rig.start(t); err != nil {
				t.Fatalf("a VPP without LCP was not used: %v", err)
			}
			rig.requireUntouched(t)
			if lcp, ok := GetActiveLCPSettings(); !ok || lcp.Enabled {
				t.Errorf("Ze says that LCP is %v (known: %v)", lcp.Enabled, ok)
			}
		})
	}
}

// VALIDATES: AC-30: a commit that the running VPP can take live is accepted without a
// question to an absent plugin. One that makes the firewall need that plugin replaces
// VPP, although startup.conf would not change.
// PREVENTS: a commit that fails for a plugin it does not touch, and a first firewall rule
// that no VPP applies.
func TestLiveCommitSkipsAnAbsentPlugin(t *testing.T) {
	const plugin = "policer_plugin.so"
	vpp := &startupLiveVPP{absent: []string{"traffic_request", "pppoe_request", "limit_request"}}
	connector := vpp.connector()
	runtime, runs := startupLifecycleTestRuntime(t)
	if err := runtime.Install(startupNeedSettings(startupNeed(t, "traffic", plugin))); err != nil {
		t.Fatal(err)
	}
	started := startupLifecycleCall(runtime.Start)
	first := <-runs
	first.requirements.setAbsent([]string{plugin})
	first.ready <- first.requirements.check(t.Context(), connector)
	if err := <-started; err != nil {
		t.Fatal(err)
	}

	if err := runtime.Install(startupNeedSettings(startupNeed(t, "pppoe", plugin))); err != nil {
		t.Fatalf("a commit that VPP can take live: %v", err)
	}
	requireNoReplacement(t, first, runs)
	if len(vpp.asked) != 0 {
		t.Errorf("VPP was asked for %q of a plugin that it lacks", vpp.asked)
	}

	applied := startupLifecycleCall(func() error {
		return runtime.Install(startupNeedSettings(startupNeed(t, "pppoe", plugin), firewallNeed(t, "limit", plugin)))
	})
	select {
	case second := <-runs:
		second.ready <- nil
	case err := <-applied:
		t.Fatalf("the commit answers %v and kept a VPP without the plugin of the firewall", err)
	}
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: AC-30: the warning ends when a VPP with every enabled plugin is in use, and
// when VPP is disabled.
// PREVENTS: a warning that no restart ends.
func TestAbsentPluginWarningEndsWithTheRestart(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *oldVPPRig, *activeVPPInstance){
		"restart": func(t *testing.T, rig *oldVPPRig, active *activeVPPInstance) {
			if err := rig.m.stopAndCleanupActive(t.Context(), active); err != nil {
				t.Fatal(err)
			}
			// The next VPP, under the same PID, which was given every plugin.
			rig.old = &signalTestDescriptor{identity: rig.old.identity}
			rig.process = rig.old
			rig.give(t)
			if _, err := rig.start(t); err != nil {
				t.Fatal(err)
			}
		},
		"disabled": func(_ *testing.T, rig *oldVPPRig, _ *activeVPPInstance) { forgetVPPStart(rig.files) },
	} {
		t.Run(name, func(t *testing.T) {
			rig := newOldVPPRig(t, startupNeed(t, "tunnel", "vxlan_plugin.so"))
			rig.give(t, "vxlan_plugin.so")
			active, err := rig.start(t)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, present := adoptedWarning(t); !present {
				t.Fatal("the report bus does not carry the warning")
			}
			end(t, rig, active)
			if message, _, present := adoptedWarning(t); present {
				t.Errorf("the report bus still carries %q", message)
			}
		})
	}
}

// VALIDATES: who needs a plugin reaches the settings and the check over all features.
// PREVENTS: a registration whose NeededBy is dropped, which lets VPP run without it.
func TestStartupFeatureKeepsWhoNeedsIt(t *testing.T) {
	feature, err := newStartupFeature("probe", StartupFeature{Plugin: "probe_plugin.so", NeededBy: "the firewall",
		Enabled: func(*config.Tree) (bool, error) { return true, nil }})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := parseStartupSections(startupLifecycleSections("probe"), []startupFeature{feature})
	if err != nil {
		t.Fatal(err)
	}
	want := []neededPlugin{{plugin: "probe_plugin.so", neededBy: "the firewall"}}
	if got := settings.neededPlugins([]string{"probe_plugin.so"}); !slices.Equal(got, want) {
		t.Errorf("the settings need %+v, want %+v", got, want)
	}
	if got := settings.neededPlugins([]string{"other_plugin.so"}); len(got) != 0 {
		t.Errorf("another absent plugin gives %+v", got)
	}
}
