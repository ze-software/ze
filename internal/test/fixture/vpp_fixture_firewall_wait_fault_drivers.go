// Design: docs/functional-tests.md -- fault, late-refusal, and Ze-started VPP commit fixture drivers for VPP firewall link-hold tests
// Related: vpp_fixture_firewall_wait.go -- shared daemon/stub rig and interface event observer
// Related: vpp_fixture_firewall_wait_log.go -- stub JSONL log parsers and ordering assertions
// Related: vpp_fixture_firewall_wait_drivers.go -- boot, commit, restart, pending, and plugin-restart drivers
// Related: register_vpp_firewall_wait.go -- fixture name registrations

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppFWBeforeRestart = "before Ze restarts"
	vppFWTermExtraDrop = `                term drop-extra {
                    when { protocol udp; destination-port 9999; }
                    then { drop; }
                }
`
)

// vppFWLateRefusal proves AC-8: a firewall commit queued while VPP is
// disconnected is refused when VPP reconnects; Ze falls back to the previous
// firewall, binds it before raising the waiting link, reports
// doctor-firewall-late-refusal naming the fix before restart, and clears the
// finding on the next accepted commit.
func vppFWLateRefusal(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-late-refusal"); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "vpp-fw-late-refuse-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup
	refuseFile := filepath.Join(dir, "refuse-once")

	fwGood := vppFWTableBlock(vppFWTermSSH)
	fwBad := vppFWTableBlock(vppFWTermSSH + vppFWTermExtraDrop)

	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body: vppFWConfigBody(vppFWDummyLo0, fwGood),
	})
	if err != nil {
		return err
	}
	defer stop()

	if _, _, err := vppFWWaitBootLinks(ctx, rig, 1); err != nil {
		return err
	}

	prevConnects := rig.connectCount()
	prevDisconnects := rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}

	// Queue a new firewall rule while VPP is disconnected (same VPP plugins,
	// so the commit queues immediately without replacing the VPP manager).
	if err := rig.reloaded(ctx, vppFWConfigBody(vppFWDummyLo0, fwBad)); err != nil {
		return fmt.Errorf("queue rule commit while VPP disconnected: %w", err)
	}
	if _, err := rig.awaitFinding(ctx, vppFWCodePending); err != nil {
		return err
	}

	// Fresh stub refuses the first acl_add_replace (the queued fwBad), then
	// accepts the fallback pass carrying fwGood.
	if err := os.WriteFile(refuseFile, nil, 0o600); err != nil {
		return err
	}
	if err := rig.startFreshStub(ctx, vppMsgACLAddReplace+":refuse-once:while="+refuseFile); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}

	// Fallback must apply the previous firewall and raise lo0 after binding it.
	if _, _, err := vppFWWaitBootLinks(ctx, rig, 1); err != nil {
		return fmt.Errorf("fallback after late refusal: %w", err)
	}
	finding, err := rig.awaitFinding(ctx, vppFWCodeLateRefusal, "edge")
	if err != nil {
		return err
	}
	if err := vppFWAssertFixNotPluginRestart(finding, vppFWCodeLateRefusal); err != nil {
		return err
	}
	fix, _ := finding[vppFWFieldFix].(string)
	if !strings.Contains(fix, vppFWBeforeRestart) {
		return fmt.Errorf("%s fix must warn %q, got %q", vppFWCodeLateRefusal, vppFWBeforeRestart, fix)
	}

	// Next accepted commit clears doctor-firewall-late-refusal.
	if err := rig.reloaded(ctx, vppFWConfigBody(vppFWDummyLo0, fwGood)); err != nil {
		return fmt.Errorf("repair commit after late refusal: %w", err)
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodeLateRefusal); err != nil {
		return err
	}
	return importSay("late refusal fell back to previous firewall, raised links after binding ACLs, and reported doctor-firewall-late-refusal")
}

// vppFWExternalCommits proves AC-9 on Ze-started VPP:
//   - (a) with lo0, lo0.100, and IPIP tunnel t0 waiting under a refused
//     firewall apply and ze-hold/deny bound on t0, a commit removing
//     `wireguard` replaces the manager and restarts VPP, binds ACLs, and raises
//     all three (parent before VLAN).
//   - (b) with lo0, lo0.100, and IPIP tunnel t0 waiting under a refused
//     firewall apply and ze-hold/deny bound on t0, a commit removing
//     `firewall { backend vpp; }` replaces the manager and restarts VPP without
//     ACL/policer plugins, raising all three links (parent before its VLAN)
//     without ACLs (or detaching any deny ACL first).
func vppFWExternalCommits(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-external-commits"); err != nil {
		return err
	}
	if err := vppFWExternalCommitRemoveLimit(ctx); err != nil {
		return err
	}
	if err := vppFWExternalCommitRemoveFirewall(ctx); err != nil {
		return err
	}
	return importSay("Ze-started VPP preserved waiting links across manager replacement, raised them after limit removal and firewall removal, and cleared the tunnel deny ACL first")
}

func vppFWExternalCommitRemoveLimit(ctx context.Context) error {
	fwPlain := vppFWTableBlock(vppFWTermSSH)
	ifacesA := vppFWDummyLo0VLAN + vppFWTunnelT0

	// Boot Ze-started VPP with lo0, lo0.100, and t0 plus wireguard enabled so
	// removing wireguard later forces a VPP manager replacement and restart.
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body:     vppFWConfigBody(ifacesA, fwPlain),
		vppExtra: "plugins { wireguard true; }",
	})
	if err != nil {
		return err
	}
	defer stop()

	if _, _, err := vppFWWaitBootLinks(ctx, rig, 3); err != nil {
		return fmt.Errorf("part (a) initial boot: %w", err)
	}

	// Refuse the firewall ACL after ze-hold/deny is bound on t0 so all three
	// links wait admin-down with doctor-firewall-reapply active.
	refuseFile := filepath.Join(rig.dir, "refuse-acl")
	if err := os.WriteFile(refuseFile, nil, 0o600); err != nil {
		return err
	}
	prevConnects := rig.connectCount()
	prevDisconnects := rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}
	if err := rig.startFreshStub(ctx, vppMsgACLAddReplace+":retval=-1:after=1:while="+refuseFile); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}

	waitEntriesA, err := rig.awaitLog(ctx, 15, 150, "part (a) waiting for lo0, VLAN, and tunnel creation", func(log []plugin16VPPEntry) bool {
		_, hasLo := vppFWLastCreatedIndex(log, vppMsgCreateLoopback, 0)
		_, hasVLAN := vppFWLastCreatedIndex(log, vppMsgCreateVLANSubif, 0)
		_, hasTun := vppFWLastCreatedIndex(log, vppMsgIPIPAddTunnel, 0)
		return hasLo && hasVLAN && hasTun
	})
	if err != nil {
		return err
	}
	lo0Idx, _ := vppFWLastCreatedIndex(waitEntriesA, vppMsgCreateLoopback, 0)
	vlan0Idx, _ := vppFWLastCreatedIndex(waitEntriesA, vppMsgCreateVLANSubif, 0)
	tun0Idx, _ := vppFWLastCreatedIndex(waitEntriesA, vppMsgIPIPAddTunnel, 0)

	if _, err := rig.awaitFinding(ctx, vppFWCodeReapply); err != nil {
		return fmt.Errorf("part (a) expected reapply failure finding: %w", err)
	}
	entriesNow, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if err := vppFWAssertNoAdminUpAfter(entriesNow, lo0Idx, vlan0Idx, tun0Idx); err != nil {
		return fmt.Errorf("part (a) links went up while ACL apply failed: %w", err)
	}
	if !slices.ContainsFunc(entriesNow, func(e plugin16VPPEntry) bool {
		return vppEntryBindsNonEmptyACLTo(e, tun0Idx)
	}) {
		return fmt.Errorf("part (a) tunnel sw_if_index=%d missing deny ACL bind while reapply failed", tun0Idx)
	}

	// Commit (a): clear ACL fault and remove wireguard plugin -> manager
	// replaced and VPP restarted with rotated log.
	if err := os.Remove(refuseFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rig.stubSeq++
	var logName textbuf.Buffer
	nextLog := filepath.Join(rig.dir, logName.Str("vpp-requests-").Int(int64(rig.stubSeq)).Str(".jsonl").String())
	if err := rig.bundle.setLogAndArgs(nextLog); err != nil {
		return err
	}
	rig.stubLog = nextLog
	rig.vppExtra = ""
	prevConnects = rig.connectCount()
	if err := rig.reloaded(ctx, vppFWConfigBody(ifacesA, fwPlain)); err != nil {
		return fmt.Errorf("commit (a) replace manager: %w", err)
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return fmt.Errorf("commit (a) VPP restart connect: %w", err)
	}
	entriesA, _, err := vppFWWaitBootLinks(ctx, rig, 3)
	if err != nil {
		return fmt.Errorf("commit (a): %w", err)
	}
	if err := vppFWAssertParentUpBeforeVLAN(entriesA); err != nil {
		return fmt.Errorf("commit (a): %w", err)
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodeReapply); err != nil {
		return fmt.Errorf("commit (a): %w", err)
	}
	return nil
}

func vppFWExternalCommitRemoveFirewall(ctx context.Context) error {
	fwPlain := vppFWTableBlock(vppFWTermSSH)
	ifaces := vppFWDummyLo0VLAN + vppFWTunnelT0

	// Boot Ze-started VPP with lo0, lo0.100, and IPIP tunnel t0.
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body: vppFWConfigBody(ifaces, fwPlain),
	})
	if err != nil {
		return err
	}
	defer stop()

	if _, _, err := vppFWWaitBootLinks(ctx, rig, 3); err != nil {
		return fmt.Errorf("part (b) initial boot: %w", err)
	}

	// Refuse the firewall ACL after ze-hold/deny is bound on t0 so all three
	// links wait admin-down with doctor-firewall-reapply active.
	refuseFile := filepath.Join(rig.dir, "refuse-acl")
	if err := os.WriteFile(refuseFile, nil, 0o600); err != nil {
		return err
	}
	prevConnects := rig.connectCount()
	prevDisconnects := rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}
	if err := rig.startFreshStub(ctx, vppMsgACLAddReplace+":retval=-1:after=1:while="+refuseFile); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}

	waitEntries, err := rig.awaitLog(ctx, 15, 150, "part (b) waiting for lo0, VLAN, and tunnel t0 creation", func(log []plugin16VPPEntry) bool {
		_, hasLo := vppFWLastCreatedIndex(log, vppMsgCreateLoopback, 0)
		_, hasVLAN := vppFWLastCreatedIndex(log, vppMsgCreateVLANSubif, 0)
		_, hasTun := vppFWLastCreatedIndex(log, vppMsgIPIPAddTunnel, 0)
		return hasLo && hasVLAN && hasTun
	})
	if err != nil {
		return err
	}
	loIdx, _ := vppFWLastCreatedIndex(waitEntries, vppMsgCreateLoopback, 0)
	vlanIdx, _ := vppFWLastCreatedIndex(waitEntries, vppMsgCreateVLANSubif, 0)
	tunIdx, _ := vppFWLastCreatedIndex(waitEntries, vppMsgIPIPAddTunnel, 0)

	if _, err := rig.awaitFinding(ctx, vppFWCodeReapply); err != nil {
		return fmt.Errorf("part (b) expected reapply failure finding: %w", err)
	}
	entriesBeforeRemove, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if err := vppFWAssertNoAdminUpAfter(entriesBeforeRemove, loIdx, vlanIdx, tunIdx); err != nil {
		return fmt.Errorf("part (b) links went up while ACL apply failed: %w", err)
	}
	hasDenyBind := slices.ContainsFunc(entriesBeforeRemove, func(e plugin16VPPEntry) bool {
		return vppEntryBindsNonEmptyACLTo(e, tunIdx)
	})
	if !hasDenyBind {
		return fmt.Errorf("part (b) tunnel sw_if_index=%d missing deny ACL bind while reapply failed", tunIdx)
	}

	// Commit (b): clear ACL fault and remove firewall { backend vpp; }
	// completely -> manager replaced and VPP restarted without firewall plugins
	// on a rotated stub log.
	if err := os.Remove(refuseFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rig.stubSeq++
	var logName textbuf.Buffer
	nextLog := filepath.Join(rig.dir, logName.Str("vpp-requests-").Int(int64(rig.stubSeq)).Str(".jsonl").String())
	if err := rig.bundle.setLogAndArgs(nextLog); err != nil {
		return err
	}
	rig.stubLog = nextLog
	prevConnects = rig.connectCount()
	if err := rig.reloaded(ctx, vppFWConfigBody(ifaces, "")); err != nil {
		return fmt.Errorf("commit (b) remove firewall: %w", err)
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return fmt.Errorf("commit (b) VPP restart connect: %w", err)
	}
	entriesB, err := rig.awaitLog(ctx, 20, 200, "commit (b) waiting for lo0, lo0.100, and t0 admin-up", func(log []plugin16VPPEntry) bool {
		created := vppFWCreatedIndexes(log)
		return len(created) >= 3 && vppFWAllAdminUp(log, created...)
	})
	if err != nil {
		return err
	}
	tunIdx2, ok := vppFWLastCreatedIndex(entriesB, vppMsgIPIPAddTunnel, 0)
	if !ok {
		return errors.New("commit (b): tunnel t0 create missing from restarted VPP log")
	}
	if slices.ContainsFunc(entriesB, func(e plugin16VPPEntry) bool {
		return vppEntryBindsNonEmptyACLTo(e, tunIdx2)
	}) {
		if err := vppFWAssertDenyACLRemovedBeforeUp(entriesB, 0, tunIdx2); err != nil {
			return fmt.Errorf("commit (b): %w", err)
		}
	} else {
		for i, entry := range entriesB {
			if entry.Message == vppMsgACLAddReplace {
				return fmt.Errorf("commit (b): entry %d: unexpected acl_add_replace after firewall removal", i)
			}
			if vppEntryIsNonEmptyACLBind(entry) {
				return fmt.Errorf("commit (b): entry %d: unexpected non-empty acl_interface_set_acl_list after firewall removal", i)
			}
		}
	}
	if err := vppFWAssertParentUpBeforeVLAN(entriesB); err != nil {
		return fmt.Errorf("commit (b): %w", err)
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodeReapply); err != nil {
		return fmt.Errorf("commit (b): %w", err)
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodePending); err != nil {
		return fmt.Errorf("commit (b): %w", err)
	}
	return nil
}

// vppFWOneUnanswered proves AC-20 and AC-21:
//   - Run 1: after VPP restarts and leaves acl_add_replace unanswered, no
//     interface/down event is published, doctor-firewall-reapply reports "no
//     answer", and after VPP answers again the automatic 30s retry binds ACLs
//     and raises the link with no operator command and zero interface/down.
//   - Run 2: after VPP restarts and refuses acl_add_replace, the observer sees
//     exactly one interface/down for the link, the link stays down, and no
//     timer retries the refusal.
func vppFWOneUnanswered(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-one-unanswered"); err != nil {
		return err
	}
	body := vppFWConfigBody(vppFWDummyLo0, vppFWTableBlock(vppFWTermSSH))
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body:         body,
		withObserver: true,
	})
	if err != nil {
		return err
	}
	defer stop()

	if _, _, err := vppFWWaitBootLinks(ctx, rig, 1); err != nil {
		return err
	}

	// Run 1: unanswered ACL request after VPP restart.
	silenceFile := filepath.Join(rig.dir, "silent-acl")
	if err := os.WriteFile(silenceFile, nil, 0o600); err != nil {
		return err
	}
	eventsBeforeRun1, err := vppFWReadIfaceEvents(rig.eventLog)
	if err != nil {
		return err
	}
	run1EventOffset := len(eventsBeforeRun1)

	prevConnects := rig.connectCount()
	prevDisconnects := rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}
	if err := rig.startFreshStub(ctx, vppMsgACLAddReplace+":no-reply:while="+silenceFile); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}

	// Wait until the stub logged a withheld acl_add_replace on the new process.
	withheldLog, err := rig.awaitLog(ctx, 15, 150, "Run 1: waiting for withheld acl_add_replace", func(log []plugin16VPPEntry) bool {
		return slices.ContainsFunc(log, func(e plugin16VPPEntry) bool {
			return e.Message == vppMsgACLAddReplace && e.Fields[vppFieldWithheld] == true
		})
	})
	if err != nil {
		return err
	}
	if err := vppFWAssertNoAdminUpAfter(withheldLog); err != nil {
		return fmt.Errorf("Run 1: link went admin-up while ACL was unanswered: %w", err)
	}
	finding1, err := rig.awaitFinding(ctx, vppFWCodeReapply, vppFWNoAnswerPhrase)
	if err != nil {
		return fmt.Errorf("Run 1: %w", err)
	}
	if err := vppFWAssertFixNotPluginRestart(finding1, vppFWCodeReapply); err != nil {
		return fmt.Errorf("Run 1: %w", err)
	}

	eventsMidRun1, err := vppFWReadIfaceEvents(rig.eventLog)
	if err != nil {
		return err
	}
	if downs := vppFWCountDownEvents(eventsMidRun1[run1EventOffset:], vppFWNameLo0); downs != 0 {
		return fmt.Errorf("Run 1: observer saw %d interface/down events for lo0 while retrying, want 0 (%v)", downs, eventsMidRun1[run1EventOffset:])
	}

	// Clear the silence file and wait for the automatic 30s retry with no command.
	if err := os.Remove(silenceFile); err != nil {
		return err
	}
	recoveredEntries, err := rig.awaitLog(ctx, 55, 500, "Run 1: waiting for automatic 30s retry to bind ACL and raise lo0", func(log []plugin16VPPEntry) bool {
		created := vppFWCreatedIndexes(log)
		if len(created) == 0 {
			return false
		}
		return vppFWAllBoundAndUp(log, created...)
	})
	if err != nil {
		return err
	}
	if err := vppFWAssertACLBeforeAdminUp(recoveredEntries); err != nil {
		return fmt.Errorf("Run 1 recovery: %w", err)
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodeReapply); err != nil {
		return fmt.Errorf("Run 1 recovery: %w", err)
	}
	eventsAfterRun1, err := vppFWReadIfaceEvents(rig.eventLog)
	if err != nil {
		return err
	}
	if downs := vppFWCountDownEvents(eventsAfterRun1[run1EventOffset:], vppFWNameLo0); downs != 0 {
		return fmt.Errorf("Run 1: observer saw %d interface/down events for lo0 across restart and recovery, want 0 (%v)", downs, eventsAfterRun1[run1EventOffset:])
	}

	// Run 2: refused ACL request after VPP restart -> one interface/down, no retry.
	refuseFile := filepath.Join(rig.dir, "refuse-acl")
	if err := os.WriteFile(refuseFile, nil, 0o600); err != nil {
		return err
	}
	run2EventOffset := len(eventsAfterRun1)
	prevConnects = rig.connectCount()
	prevDisconnects = rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}
	if err := rig.startFreshStub(ctx, vppMsgACLAddReplace+":refuse:while="+refuseFile); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}

	if _, err := rig.awaitLog(ctx, 15, 150, "Run 2: waiting for refused acl_add_replace", func(log []plugin16VPPEntry) bool {
		return slices.ContainsFunc(log, func(e plugin16VPPEntry) bool {
			return e.Message == vppMsgACLAddReplace && e.Fields[vppFieldRefused] == true
		})
	}); err != nil {
		return err
	}
	finding2, err := rig.awaitFinding(ctx, vppFWCodeReapply)
	if err != nil {
		return fmt.Errorf("Run 2: %w", err)
	}
	if err := vppFWAssertFixNotPluginRestart(finding2, vppFWCodeReapply); err != nil {
		return fmt.Errorf("Run 2: %w", err)
	}
	if strings.Contains(vppFWFindingMessage(finding2), vppFWNoAnswerPhrase) {
		return fmt.Errorf("Run 2: refused apply misreported as no answer: %s", vppFWFindingMessage(finding2))
	}

	eventsRun2, err := rig.awaitIfaceEvents(ctx, "Run 2: waiting for one interface/down after refusal", func(events []vppFWIfaceEvent) bool {
		return vppFWCountDownEvents(events[run2EventOffset:], vppFWNameLo0) >= 1
	})
	if err != nil {
		return err
	}
	if downs := vppFWCountDownEvents(eventsRun2[run2EventOffset:], vppFWNameLo0); downs != 1 {
		return fmt.Errorf("Run 2: observer saw %d interface/down events for lo0 after refusal, want 1 (%v)", downs, eventsRun2[run2EventOffset:])
	}

	refusedLogBefore, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if err := vppFWAssertNoAdminUpAfter(refusedLogBefore); err != nil {
		return fmt.Errorf("Run 2: link went admin-up despite refused ACL: %w", err)
	}
	attemptsBefore := vppFWCountACLAddReplace(refusedLogBefore, 0)
	if attemptsBefore == 0 {
		return errors.New("Run 2: expected at least one refused acl_add_replace in stub log")
	}

	// Confirm the daemon stays responsive and schedules no further retry attempts.
	if _, err := rig.ask(ctx, cmdShowVersion); err != nil {
		return fmt.Errorf("Run 2: daemon unresponsive after refusal: %w", err)
	}
	refusedLogAfter, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if attemptsAfter := vppFWCountACLAddReplace(refusedLogAfter, 0); attemptsAfter != attemptsBefore {
		return fmt.Errorf("Run 2: stub logged %d acl_add_replace attempts after refusal (was %d); refusal must not retry", attemptsAfter, attemptsBefore)
	}
	return importSay("unanswered ACL retried automatically with zero interface/down, and refused ACL published one interface/down with no retry")
}

// vppEntryBindsNonEmptyACLTo reports whether entry binds at least one ACL to
// swIfIndex.
func vppEntryBindsNonEmptyACLTo(entry plugin16VPPEntry, swIfIndex uint32) bool {
	idx, ok := vppEntryUint32(entry, vppFieldSwIfIndex)
	if !ok {
		return false
	}
	if idx != swIfIndex {
		return false
	}
	return vppEntryIsNonEmptyACLBind(entry)
}
