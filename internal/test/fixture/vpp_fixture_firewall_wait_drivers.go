// Design: docs/functional-tests.md -- boot, commit, restart, pending, and plugin-restart fixture drivers for VPP firewall link-hold tests
// Related: vpp_fixture_firewall_wait.go -- shared stub/daemon rig and config builders
// Related: vpp_fixture_firewall_wait_log.go -- stub JSONL log parsers and ordering assertions
// Related: vpp_fixture_firewall_wait_fault_drivers.go -- late-refusal, Ze-started VPP, and unanswered-ACL drivers
// Related: register_vpp_firewall_wait.go -- fixture name registrations invoked by test/vpp/vpp-firewall-*.ci

package fixture

import (
	"context"
	"errors"
	"fmt"
)

// vppFWWaitBootLinks waits until at least wantCount created interfaces appear
// in the stub log, each bound with a non-empty ACL and raised admin-up, then
// verifies strict ACL-before-admin-up ordering.
func vppFWWaitBootLinks(ctx context.Context, rig *vppFWRig, wantCount int) ([]plugin16VPPEntry, []uint32, error) {
	entries, err := rig.awaitLog(ctx, 25, 250, "waiting for boot interfaces to be bound and raised", func(log []plugin16VPPEntry) bool {
		created := vppFWCreatedIndexes(log)
		if len(created) < wantCount {
			return false
		}
		return vppFWAllBoundAndUp(log, created...)
	})
	if err != nil {
		return nil, nil, err
	}
	if err := vppFWAssertACLBeforeAdminUp(entries); err != nil {
		return nil, nil, err
	}
	return entries, vppFWCreatedIndexes(entries), nil
}

// vppFWLinksWaitBoot proves AC-1 and AC-17 at boot: every VPP link (loopback
// and its VLAN sub-interface) gets its firewall ACL bound before admin-up, and
// the parent goes admin-up before its VLAN.
func vppFWLinksWaitBoot(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-links-wait-boot"); err != nil {
		return err
	}
	body := vppFWConfigBody(vppFWDummyLo0VLAN, vppFWTableBlock(vppFWTermSSH))
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{body: body})
	if err != nil {
		return err
	}
	defer stop()

	entries, _, err := vppFWWaitBootLinks(ctx, rig, 2)
	if err != nil {
		return err
	}
	if err := vppFWAssertParentUpBeforeVLAN(entries); err != nil {
		return err
	}
	return importSay("boot bound firewall ACLs before setting VPP links up")
}

// vppFWLinksWaitCommit proves AC-3 and AC-4: a commit adding an interface with
// no firewall change binds ACLs before raising the new link (leaving existing
// links up), and a commit adding an interface plus a new firewall rule writes
// and binds the new ACL before raising the new link.
func vppFWLinksWaitCommit(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-links-wait-commit"); err != nil {
		return err
	}
	fwBase := vppFWTableBlock(vppFWTermSSH)
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body: vppFWConfigBody(vppFWDummyLo0, fwBase),
	})
	if err != nil {
		return err
	}
	defer stop()

	bootEntries, bootIndexes, err := vppFWWaitBootLinks(ctx, rig, 1)
	if err != nil {
		return err
	}
	lo0Idx := bootIndexes[0]
	oldRuleCount := vppFWMaxACLRuleCount(bootEntries, 0)
	afterBoot := len(bootEntries)

	// AC-3: add lo1 with no firewall change.
	if err := rig.reloaded(ctx, vppFWConfigBody(vppFWDummyLo0+vppFWDummyLo1, fwBase)); err != nil {
		return err
	}
	ac3Entries, err := rig.awaitLog(ctx, 20, 200, "AC-3: waiting for lo1 ACL bind and admin-up", func(log []plugin16VPPEntry) bool {
		lo1Idx, ok := vppFWLastCreatedIndex(log, vppMsgCreateLoopback, afterBoot)
		if !ok {
			return false
		}
		return vppFWAllBoundAndUp(log[afterBoot:], lo1Idx)
	})
	if err != nil {
		return err
	}
	lo1Idx, ok := vppFWLastCreatedIndex(ac3Entries, vppMsgCreateLoopback, afterBoot)
	if !ok {
		return errors.New("AC-3: lo1 create_loopback missing from stub log")
	}
	if err := vppFWAssertACLBeforeAdminUp(ac3Entries[afterBoot:], lo1Idx); err != nil {
		return fmt.Errorf("AC-3: %w", err)
	}
	if err := vppFWAssertNoAdminDownAfter(ac3Entries, afterBoot, lo0Idx); err != nil {
		return fmt.Errorf("AC-3 existing link disturbed: %w", err)
	}

	// AC-4: add lo2 and a new firewall term in the same commit.
	afterAC3 := len(ac3Entries)
	fwUpdated := vppFWTableBlock(vppFWTermSSH + vppFWTermDenyTelnet)
	if err := rig.reloaded(ctx, vppFWConfigBody(vppFWDummyLo0+vppFWDummyLo1+vppFWDummyLo2, fwUpdated)); err != nil {
		return err
	}
	ac4Entries, err := rig.awaitLog(ctx, 20, 200, "AC-4: waiting for lo2 new ACL bind and admin-up", func(log []plugin16VPPEntry) bool {
		lo2Idx, ok := vppFWLastCreatedIndex(log, vppMsgCreateLoopback, afterAC3)
		if !ok {
			return false
		}
		return vppFWAllBoundAndUp(log[afterAC3:], lo2Idx)
	})
	if err != nil {
		return err
	}
	lo2Idx, ok := vppFWLastCreatedIndex(ac4Entries, vppMsgCreateLoopback, afterAC3)
	if !ok {
		return errors.New("AC-4: lo2 create_loopback missing from stub log")
	}
	if err := vppFWAssertNewACLBoundBeforeUp(ac4Entries[afterAC3:], lo2Idx, oldRuleCount); err != nil {
		return fmt.Errorf("AC-4: %w", err)
	}
	return importSay("commit bound firewall ACLs before setting newly added VPP links up")
}

// vppFWLinksWaitRestart proves AC-5: after VPP is killed and a fresh process
// starts on the same socket, Ze recreates the links, binds firewall ACLs before
// raising each link, and raises the parent before its VLAN.
func vppFWLinksWaitRestart(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-links-wait-restart"); err != nil {
		return err
	}
	body := vppFWConfigBody(vppFWDummyLo0VLAN, vppFWTableBlock(vppFWTermSSH))
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{body: body})
	if err != nil {
		return err
	}
	defer stop()

	if _, _, err := vppFWWaitBootLinks(ctx, rig, 2); err != nil {
		return err
	}

	prevConnects := rig.connectCount()
	prevDisconnects := rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}
	if err := rig.startFreshStub(ctx); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}

	entries, _, err := vppFWWaitBootLinks(ctx, rig, 2)
	if err != nil {
		return fmt.Errorf("after VPP restart: %w", err)
	}
	if err := vppFWAssertParentUpBeforeVLAN(entries); err != nil {
		return fmt.Errorf("after VPP restart: %w", err)
	}
	return importSay("VPP restart bound firewall ACLs before setting VPP links up")
}

// vppFWPending proves AC-6 and AC-7: a firewall commit made while VPP is
// disconnected succeeds without waiting, raises doctor-firewall-pending, and
// applies the queued rules before raising links once VPP connects again.
func vppFWPending(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-pending"); err != nil {
		return err
	}
	fwInitial := vppFWTableBlock(vppFWTermSSH)
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body: vppFWConfigBody(vppFWDummyLo0, fwInitial),
	})
	if err != nil {
		return err
	}
	defer stop()

	bootEntries, _, err := vppFWWaitBootLinks(ctx, rig, 1)
	if err != nil {
		return err
	}
	oldRuleCount := vppFWMaxACLRuleCount(bootEntries, 0)

	prevConnects := rig.connectCount()
	prevDisconnects := rig.disconnectCount()
	rig.stopStub()
	if err := rig.awaitDisconnected(ctx, prevDisconnects); err != nil {
		return err
	}

	// Commit a new rule while VPP is disconnected: must queue and succeed.
	fwQueued := vppFWTableBlock(vppFWTermSSH + vppFWTermDNS)
	if err := rig.reloaded(ctx, vppFWConfigBody(vppFWDummyLo0, fwQueued)); err != nil {
		return fmt.Errorf("commit while VPP disconnected: %w", err)
	}
	if _, err := rig.awaitFinding(ctx, vppFWCodePending); err != nil {
		return err
	}

	if err := rig.startFreshStub(ctx); err != nil {
		return err
	}
	if err := rig.awaitConnected(ctx, prevConnects); err != nil {
		return err
	}
	entries, _, err := vppFWWaitBootLinks(ctx, rig, 1)
	if err != nil {
		return fmt.Errorf("after reconnect: %w", err)
	}
	if got := vppFWMaxACLRuleCount(entries, 0); got <= oldRuleCount {
		return fmt.Errorf("reconnected VPP received rule_count=%d, want > %d (queued rule not applied)", got, oldRuleCount)
	}
	if err := rig.awaitNoFinding(ctx, vppFWCodePending); err != nil {
		return err
	}
	return importSay("firewall commit queued while VPP disconnected, reported pending, and applied on reconnect")
}

// vppFWNoneNoWait proves AC-9 when no VPP firewall is configured: interfaces go
// admin-up in the interface pass with zero firewall ACL messages.
func vppFWNoneNoWait(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-none-no-wait"); err != nil {
		return err
	}
	body := vppFWConfigBody(vppFWDummyLo0, "")
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{body: body})
	if err != nil {
		return err
	}
	defer stop()

	entries, err := rig.awaitLog(ctx, 25, 250, "waiting for lo0 admin-up without firewall", func(log []plugin16VPPEntry) bool {
		created := vppFWCreatedIndexes(log)
		if len(created) == 0 {
			return false
		}
		return vppFWAllAdminUp(log, created...)
	})
	if err != nil {
		return err
	}
	if err := vppFWAssertNoACLBind(entries); err != nil {
		return err
	}
	return importSay("without VPP firewall, links went up immediately with zero ACL calls")
}

// vppFWLinksWaitPluginRestart proves AC-16: `request plugin restart firewall`
// flushes ACLs without taking already-up links down, re-applies the configured
// rules on restart, and holds a newly added link down until its ACL is bound.
func vppFWLinksWaitPluginRestart(ctx context.Context, args []string) error {
	if err := vppFWRequireNoArgs(args, "vpp-firewall-links-wait-plugin-restart"); err != nil {
		return err
	}
	fw := vppFWTableBlock(vppFWTermSSH)
	rig, stop, err := startVPPFWRig(ctx, vppFWStartOpts{
		body: vppFWConfigBody(vppFWDummyLo0, fw),
	})
	if err != nil {
		return err
	}
	defer stop()

	bootEntries, bootIndexes, err := vppFWWaitBootLinks(ctx, rig, 1)
	if err != nil {
		return err
	}
	lo0Idx := bootIndexes[0]
	beforeRestart := len(bootEntries)

	if _, err := rig.ask(ctx, "request plugin restart firewall"); err != nil {
		return fmt.Errorf("restart firewall plugin: %w", err)
	}
	restartEntries, err := rig.awaitLog(ctx, 20, 200, "waiting for firewall flush and rebind after plugin restart", func(log []plugin16VPPEntry) bool {
		return vppFWHasFlushThenRebind(log[beforeRestart:], lo0Idx)
	})
	if err != nil {
		return err
	}
	if err := vppFWAssertNoAdminDownAfter(restartEntries, beforeRestart, lo0Idx); err != nil {
		return fmt.Errorf("already-up link taken down during plugin restart: %w", err)
	}

	// After the restart, a newly added link must still wait for its ACL.
	afterRestart := len(restartEntries)
	if err := rig.reloaded(ctx, vppFWConfigBody(vppFWDummyLo0+vppFWDummyLo1, fw)); err != nil {
		return err
	}
	addedEntries, err := rig.awaitLog(ctx, 20, 200, "waiting for post-restart lo1 ACL bind and admin-up", func(log []plugin16VPPEntry) bool {
		lo1Idx, ok := vppFWLastCreatedIndex(log, vppMsgCreateLoopback, afterRestart)
		if !ok {
			return false
		}
		return vppFWAllBoundAndUp(log[afterRestart:], lo1Idx)
	})
	if err != nil {
		return err
	}
	lo1Idx, ok := vppFWLastCreatedIndex(addedEntries, vppMsgCreateLoopback, afterRestart)
	if !ok {
		return errors.New("post-restart lo1 create_loopback missing from stub log")
	}
	if err := vppFWAssertACLBeforeAdminUp(addedEntries[afterRestart:], lo1Idx); err != nil {
		return fmt.Errorf("after plugin restart: %w", err)
	}
	return importSay("firewall plugin restart flushed without downing up links, rebound rules, and held new links until filtered")
}
