//go:build linux

package firewallvpp

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/env"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestVppReplyTimeoutBounds covers the boundary table for the VPP reply
// deadline: range 1..60s, default 10s, mirroring the kernel firewall backend.
//
// VALIDATES: fixit-firewall-concurrency-deadlock D-2 for the second backend --
// the deadline is always bounded and cannot be configured away.
//
// PREVENTS: restoring govpp's own default. core.DefaultReplyTimeout is 0, which
// govpp documents as "disabled": every ReceiveReply then blocks forever, and
// ApplyAll holds the process-wide reconcileMu across it.
func TestVppReplyTimeoutBounds(t *testing.T) {
	for _, tt := range []struct {
		name string
		set  string
		want time.Duration
	}{
		{"unset uses the default", "", 10 * time.Second},
		{"last valid high", "60s", 60 * time.Second},
		{"invalid above clamps down", "61s", 60 * time.Second},
		{"last valid low", "1s", 1 * time.Second},
		{"zero clamps up, never disables the bound", "0s", 1 * time.Second},
		{"negative clamps up", "-5s", 1 * time.Second},
		{"unparseable falls back to the default", "banana", 10 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ze.firewall.vpp.reply-timeout", tt.set)
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			got := vppReplyTimeout()
			if got != tt.want {
				t.Errorf("vppReplyTimeout() = %s, want %s", got, tt.want)
			}
			if got < minReplyTimeout || got > maxReplyTimeout {
				t.Errorf("vppReplyTimeout() = %s, outside the %s..%s bound", got, minReplyTimeout, maxReplyTimeout)
			}
		})
	}
}

// recordingChannel is an api.Channel that records the reply timeout set on it.
// Only SetReplyTimeout carries behavior; the rest satisfy the interface.
type recordingChannel struct {
	timeout time.Duration
	set     bool
}

func (c *recordingChannel) SetReplyTimeout(d time.Duration) { c.timeout, c.set = d, true }
func (c *recordingChannel) SendRequest(api.Message) api.RequestCtx {
	panic("unused")
}
func (c *recordingChannel) SendMultiRequest(api.Message) api.MultiRequestCtx { panic("unused") }
func (c *recordingChannel) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	panic("unused")
}
func (c *recordingChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *recordingChannel) Close()                                 {}

// TestNewGovppOpsBindsReplyTimeout proves the deadline is applied to the
// channel Apply actually sends on, through the constructor Apply uses.
//
// VALIDATES: AC-10 for the vpp backend -- every binary-API reply is bounded.
//
// PREVENTS: computing a deadline and never installing it. govpp's channel keeps
// core.DefaultReplyTimeout (0, disabled) unless SetReplyTimeout is called, so
// an uninstalled deadline is indistinguishable from having none. Driving the
// constructor rather than a bare helper is what ties this to production: there
// is no other way to build the ops Apply passes down.
func TestNewGovppOpsBindsReplyTimeout(t *testing.T) {
	t.Setenv("ze.firewall.vpp.reply-timeout", "3s")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	ch := &recordingChannel{}
	ops := newGovppOps(ch)

	if ops.ch != ch {
		t.Fatal("newGovppOps did not wire the channel it was given")
	}
	if !ch.set {
		t.Fatal("SetReplyTimeout was never called: the channel keeps govpp's disabled default")
	}
	if ch.timeout != 3*time.Second {
		t.Errorf("reply timeout = %s, want 3s", ch.timeout)
	}
}

// lateBindOps is a VPP that takes an ACL list for one interface and does not
// answer in time. unanswered is how many binds of that interface get no answer.
type lateBindOps struct {
	*fakeOps
	on         interface_types.InterfaceIndex
	unanswered int
}

func (l *lateBindOps) aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error {
	if err := l.fakeOps.aclInterfaceSetACLList(swIfIndex, nInput, acls); err != nil {
		return err
	}
	if swIfIndex != l.on {
		return nil
	}
	if l.unanswered == 0 {
		return nil
	}
	l.unanswered--
	return fmt.Errorf("ACLInterfaceSetACLList: %w", core.ErrReplyTimeout)
}

// TestFirewallVPPRollsBackOnReplyTimeout covers a commit that VPP stops
// answering after half of it is in place.
//
// VALIDATES: AC-7, the firewall part -- a missing answer for the second
// interface fails the apply, and every step before it is undone: the two
// interfaces have the earlier ACLs, with the earlier rules. When VPP does not
// answer the undo either, the error says that the running config is lost.
//
// PREVENTS: a refused commit that leaves its rules on the first interface, and
// a rollback reported as complete that VPP never confirmed.
func TestFirewallVPPRollsBackOnReplyTimeout(t *testing.T) {
	const first, second = interface_types.InterfaceIndex(5), interface_types.InterfaceIndex(6)
	for _, tt := range []struct {
		name       string
		unanswered int
		lost       bool
	}{
		{"VPP answers the undo", 1, false},
		{"VPP stays silent", 2, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newOpsBackend()
			fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": first, "eth1": second})
			ops := &lateBindOps{fakeOps: fake, on: second}
			if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
				t.Fatalf("first apply: %v", err)
			}
			index := b.aclIndexes["ze/wan/input"]
			before, err := fake.aclDump()
			if err != nil {
				t.Fatalf("aclDump: %v", err)
			}

			// Another port changes the rules of the ACL, and the second chain adds
			// an ACL to each interface.
			next := oneChainTable()
			next[0].Chains[0].Terms[0].Matches[1] = firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 2222, Hi: 2222}}}
			next[0].Chains = append(next[0].Chains, firewall.Chain{
				Name: "output", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "all", Actions: []firewall.Action{firewall.Accept{}}}},
			})
			ops.unanswered = tt.unanswered
			err = applyWithOpsLocked(b, ops, next)
			if !errors.Is(err, firewall.ErrKernelTimeout) {
				t.Errorf("error = %v, want it to match firewall.ErrKernelTimeout", err)
			}
			if !errors.Is(err, core.ErrReplyTimeout) {
				t.Errorf("error = %v, want it to match core.ErrReplyTimeout", err)
			}
			if got := errors.Is(err, sdk.ErrRunningConfigLost); got != tt.lost {
				t.Errorf("errors.Is(err, ErrRunningConfigLost) = %v, want %v (err = %v)", got, tt.lost, err)
			}
			if ops.unanswered != 0 {
				t.Errorf("%d binds were still to go unanswered: the undo of the second interface did not run", ops.unanswered)
			}
			if tt.lost {
				return
			}

			assertACLBinding(t, fake, first, 1, []uint32{index})
			assertACLBinding(t, fake, second, 1, []uint32{index})
			after, err := fake.aclDump()
			if err != nil {
				t.Fatalf("aclDump: %v", err)
			}
			if !reflect.DeepEqual(after, before) {
				t.Errorf("VPP holds ACLs %+v after the undo, want the earlier %+v", after, before)
			}
		})
	}
}

// TestApplyTagsDataplaneTimeout pins the classification every owner reads.
//
// VALIDATES: a vpp reconcile that fails because VPP did not answer surfaces
// firewall.ErrKernelTimeout, so ze_firewall_apply_timeout_total counts it and
// ddos-local skips its rollback reconcile, exactly as under kernel.
//
// PREVENTS: the honesty gap where the counter could only ever move under kernel.
// Before this, a wedged VPP filled the latency histogram and left the timeout
// counter at 0, which an operator reads as "no timeouts" rather than "not
// instrumented".
func TestApplyTagsDataplaneTimeout(t *testing.T) {
	for _, tt := range []struct {
		name        string
		dumpErr     error
		wantTimeout bool
	}{
		{"govpp reply timeout is tagged", core.ErrReplyTimeout, true},
		{"wrapped reply timeout is tagged", fmt.Errorf("dump ACLs: %w", core.ErrReplyTimeout), true},
		// VPP absent is NOT wedged: the sentinel makes ddos-local skip its
		// rollback reconcile and ticks the wedged-dataplane counter, and
		// neither is right when the dataplane is simply not running.
		{"an absent dataplane is not a wedged one", context.DeadlineExceeded, false},
		{"a rejected ruleset is not a timeout", errors.New("VPP API returned retval -1"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newOpsBackend()
			fake := newFakeOps(nil)
			fake.dumpErr = tt.dumpErr

			err := applyWithOpsLocked(b, fake, oneChainTable())
			if err == nil {
				t.Fatal("expected an error when dumpInterfaces fails")
			}
			if got := errors.Is(err, firewall.ErrKernelTimeout); got != tt.wantTimeout {
				t.Errorf("errors.Is(err, ErrKernelTimeout) = %v, want %v (err = %v)", got, tt.wantTimeout, err)
			}
			if !errors.Is(err, tt.dumpErr) {
				t.Errorf("the cause did not survive wrapping: %v", err)
			}
		})
	}
}
