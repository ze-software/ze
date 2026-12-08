//go:build linux

// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (option=netns-conntrack)
// Related: netns_linux.go -- enterTestNetns, the namespace this provisions
// Related: record_parse_option.go -- parseOptionNetnsConntrack, the declaration

package runner

import (
	"bytes"
	"fmt"
	"os"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netns"
)

// netnsConntrackAcct is the per-namespace accounting control. The kernel
// initializes it in each new namespace from nf_conntrack's acct module
// parameter, off by default, so the guest root's setting does not carry over.
const netnsConntrackAcct = "/proc/sys/net/netfilter/nf_conntrack_acct"

// netnsConntrackTable is the table that registers the tracking hooks. Like the
// guest root's le_test_conntrack (guestConntrackSetup, internal/le/test/qemu),
// it avoids the ze_ prefix the daemon's firewall reconciler owns, so no ze in
// the namespace removes or rewrites it.
const netnsConntrackTable = "le_test_conntrack"

// provisionNetnsConntrack makes the calling thread's network namespace track
// connections with byte and packet counters, which a fresh namespace does not:
// accounting is off there, and no conntrack hook exists until a ruleset
// references ct (nf_ct_netns_get). Without both, flow-export's ctnetlink dump
// reads an empty table, or only zero-counter flows its worker drops, and the
// recent-flow ring never fills.
//
// It MUST run on the thread enterTestNetns locked into the test's namespace:
// the sysctl write resolves /proc/sys/net against the opening thread's
// namespace, and the netlink socket is opened on a handle to that same one.
// Failure is fatal to the test, as for provisionNetnsLinks.
func provisionNetnsConntrack() error {
	if err := os.WriteFile(netnsConntrackAcct, []byte("1"), 0o644); err != nil { //nolint:gosec // fixed procfs sysctl path
		return fmt.Errorf("option=netns-conntrack: enable %s in the test namespace: %w", netnsConntrackAcct, err)
	}
	got, err := os.ReadFile(netnsConntrackAcct)
	if err != nil {
		return fmt.Errorf("option=netns-conntrack: read back %s: %w", netnsConntrackAcct, err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), []byte("1")) {
		return fmt.Errorf("option=netns-conntrack: %s reads %q after writing 1, so conntrack accounting is still off", netnsConntrackAcct, bytes.TrimSpace(got))
	}

	handle, err := netns.Get()
	if err != nil {
		return fmt.Errorf("option=netns-conntrack: open the test namespace: %w", err)
	}
	defer func() { _ = handle.Close() }()
	conn, err := nftables.New(nftables.WithNetNSFd(int(handle)))
	if err != nil {
		return fmt.Errorf("option=netns-conntrack: open nftables in the test namespace: %w", err)
	}
	table := conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: netnsConntrackTable})
	policy := nftables.ChainPolicyAccept
	chain := conn.AddChain(&nftables.Chain{
		Name:     "track",
		Table:    table,
		Type:     nftables.ChainTypeFilter,
		Hooknum:  nftables.ChainHookPrerouting,
		Priority: nftables.ChainPriorityConntrack,
		Policy:   &policy,
	})
	// The ct load is what registers the hooks for the whole namespace, every
	// hook point included; the counter keeps the rule from being a bare load.
	conn.AddRule(&nftables.Rule{
		Table: table,
		Chain: chain,
		Exprs: []expr.Any{
			&expr.Ct{Key: expr.CtKeySTATE, Register: 1},
			&expr.Counter{},
		},
	})
	if err := conn.Flush(); err != nil {
		return fmt.Errorf("option=netns-conntrack: install the %s tracking table: %w", netnsConntrackTable, err)
	}
	return nil
}
