//go:build linux

package firewallnft

import (
	"bytes"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/msslab"
	"github.com/ze-software/ze/internal/test/userns"
)

func withNftNetNS(t *testing.T, fn func()) {
	t.Helper()

	runtime.LockOSThread()
	unlocked := false
	unlock := func() {
		if !unlocked {
			runtime.UnlockOSThread()
			unlocked = true
		}
	}

	origNS, err := netns.Get()
	if err != nil {
		unlock()
		t.Fatalf("get the current network namespace: %v", err)
	}

	nsName := nftNetNSName(t.Name())
	newNS, err := netns.NewNamed(nsName)
	if err != nil {
		origNS.Close() //nolint:errcheck // best-effort cleanup
		unlock()
		t.Fatalf("create the test network namespace: %v", err)
	}

	t.Cleanup(func() {
		if restoreErr := netns.Set(origNS); restoreErr != nil {
			t.Errorf("failed to restore original namespace: %v", restoreErr)
		}
		origNS.Close()            //nolint:errcheck // best-effort cleanup
		newNS.Close()             //nolint:errcheck // best-effort cleanup
		netns.DeleteNamed(nsName) //nolint:errcheck // best-effort cleanup
		unlock()
	})

	fn()
}

func nftNetNSName(testName string) string {
	name := strings.NewReplacer("/", "_", " ", "_", "(", "", ")", "").Replace(testName)
	if len(name) > 9 {
		name = name[len(name)-9:]
	}
	return "zenft_" + name
}

func newNftIntegrationBackend(t *testing.T) *backend {
	t.Helper()

	be, err := newBackend()
	if err != nil {
		t.Fatalf("newBackend: %v", err)
	}
	b, ok := be.(*backend)
	if !ok {
		t.Fatalf("newBackend returned %T, want *backend", be)
	}
	return b
}

func addNftIntegrationTable(t *testing.T, tableName string) {
	t.Helper()
	addNftIntegrationTableWithChain(t, tableName, "")
}

func addNftIntegrationTableWithChain(t *testing.T, tableName, chainName string) {
	t.Helper()
	addNftIntegrationTableInFamily(t, tableName, chainName, nftables.TableFamilyINet)
}

func addNftIntegrationTableInFamily(t *testing.T, tableName, chainName string, family nftables.TableFamily) {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	table := conn.AddTable(&nftables.Table{Name: tableName, Family: family})
	if chainName != "" {
		conn.AddChain(&nftables.Chain{Name: chainName, Table: table})
	}
	if err := conn.Flush(); err != nil {
		t.Fatalf("add nft table %q: %v", tableName, err)
	}
}

// requireLegacySweepPending fails with the reason rather than the symptom when
// setup has already driven firewall.ApplyAll in this test's child process. The
// one-time removal is gated on that flag, so a test that seeds a legacy table
// after it has been cleared would report "the table survived" and say nothing
// about why (internal/component/firewall/legacy_tables.go).
func requireLegacySweepPending(t *testing.T) {
	t.Helper()
	if !firewall.LegacySweepPending() {
		t.Fatal("the one-time removal has already run in this test process: setup drove firewall.ApplyAll, and the removal is gated on that")
	}
}

func nftIntegrationTableNames(t *testing.T) map[string]struct{} {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := conn.ListTables()
	if err != nil {
		t.Fatalf("list nft tables: %v", err)
	}
	names := make(map[string]struct{}, len(tables))
	for _, table := range tables {
		names[table.Name] = struct{}{}
	}
	return names
}

func requireNftTablePresent(t *testing.T, tableName string) {
	t.Helper()
	if _, ok := nftIntegrationTableNames(t)[tableName]; !ok {
		t.Fatalf("nft table %q is absent", tableName)
	}
}

func requireNftTableAbsent(t *testing.T, tableName string) {
	t.Helper()
	if _, ok := nftIntegrationTableNames(t)[tableName]; ok {
		t.Fatalf("nft table %q is present", tableName)
	}
}

func requireNftChainAbsent(t *testing.T, tableName, chainName string) {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := conn.ListTables()
	if err != nil {
		t.Fatalf("list nft tables: %v", err)
	}
	var family nftables.TableFamily
	found := false
	for _, table := range tables {
		if table.Name == tableName {
			family = table.Family
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("nft table %q is absent", tableName)
	}

	chains, err := conn.ListChainsOfTableFamily(family)
	if err != nil {
		t.Fatalf("list nft chains: %v", err)
	}
	for _, chain := range chains {
		if chain.Table != nil && chain.Table.Name == tableName && chain.Name == chainName {
			t.Fatalf("nft chain %q still exists in table %q", chainName, tableName)
		}
	}
}

// VALIDATES: P0-8 -- nftables apply deletes same-process owned tables only.
// PREVENTS: dropping an unknown ze_* table when reconciling a changed config.
func TestNftIntegration_ApplyDeletesOnlySameInstanceOwnedTables(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		addNftIntegrationTable(t, "ze_fw_foreign")

		b := newNftIntegrationBackend(t)
		if err := b.Apply([]firewall.Table{{Name: "ze_fw_old", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("first apply: %v", err)
		}
		requireNftTablePresent(t, "ze_fw_old")
		requireNftTablePresent(t, "ze_fw_foreign")

		if err := b.Apply([]firewall.Table{{Name: "ze_fw_next", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("second apply: %v", err)
		}
		requireNftTableAbsent(t, "ze_fw_old")
		requireNftTablePresent(t, "ze_fw_next")
		requireNftTablePresent(t, "ze_fw_foreign")
	})
}

// VALIDATES: P0-8 -- restart reapply replaces desired tables without prefix sweeping.
// PREVENTS: crash recovery deleting unknown ze_* tables or leaving stale rules in desired tables.
func TestNftIntegration_RestartReapplyPreservesUnknownZeTables(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		addNftIntegrationTableWithChain(t, "ze_fw_live", "stale_rule_chain")
		addNftIntegrationTable(t, "ze_fw_foreign")

		b := newNftIntegrationBackend(t)
		if err := b.Apply([]firewall.Table{{Name: "ze_fw_live", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("restart apply: %v", err)
		}

		requireNftTablePresent(t, "ze_fw_live")
		requireNftTablePresent(t, "ze_fw_foreign")
		requireNftChainAbsent(t, "ze_fw_live", "stale_rule_chain")
	})
}

// VALIDATES: AC-2 -- every owner's desired table is deleted before applyTable
// re-adds it, so a table that survives two reconciles holds the rules the
// current desired state names and no duplicates.
// PREVENTS: the FlowSpec accumulation. Its table was named without the
// ownership prefix, so the sweep skipped it, Apply added to a table it never
// deleted, and one announced route left two identical drop rules after a second
// reconcile.
func TestApplySweepsEveryOwnersTable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		b := newNftIntegrationBackend(t)

		desired := []firewall.Table{{
			Name:   "ze_flowspec",
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{
				Name:     "flowspec-fwd",
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookForward,
				Priority: -1,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "fs-1",
					Matches: []firewall.Match{firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}}},
					Actions: []firewall.Action{firewall.Drop{}},
				}},
			}},
		}}

		if err := b.Apply(desired); err != nil {
			t.Fatalf("first apply: %v", err)
		}
		if got := nftIntegrationRuleCount(t, "ze_flowspec", "flowspec-fwd"); got != 1 {
			t.Fatalf("after one reconcile the chain holds %d rules, want 1", got)
		}

		// The same desired state again. The table must be deleted and rebuilt,
		// never added to.
		if err := b.Apply(desired); err != nil {
			t.Fatalf("second apply: %v", err)
		}
		if got := nftIntegrationRuleCount(t, "ze_flowspec", "flowspec-fwd"); got != 1 {
			t.Fatalf("after two reconciles the chain holds %d rules, want 1", got)
		}

		// The route is withdrawn: the owner registers nothing, and the table
		// must leave the kernel.
		if err := b.Apply(nil); err != nil {
			t.Fatalf("withdraw apply: %v", err)
		}
		requireNftTableAbsent(t, "ze_flowspec")
	})
}

// VALIDATES: AC-3 -- a table an older ze build wrote without the ownership
// prefix is deleted once, and the second reconcile has nothing left to delete.
// PREVENTS: an in-place upgrade leaving the old table enforcing forever. The
// renamed producer asks for ze_flowspec, and nothing else reaches the table the
// previous build installed.
func TestApplyRemovesTheLegacyUnprefixedTableOnce(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		requireLegacySweepPending(t)
		// What an older build left behind: the name, the inet family, and a
		// chain that build wrote. All three are the test, so the seed carries
		// the chain rather than the bare table.
		addNftIntegrationTableWithChain(t, "flowspec", "flowspec-fwd")
		addNftIntegrationTable(t, "operator-table")

		b := newNftIntegrationBackend(t)
		if err := b.Apply([]firewall.Table{{Name: "ze_flowspec", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("first apply: %v", err)
		}
		requireNftTableAbsent(t, "flowspec")
		requireNftTablePresent(t, "ze_flowspec")
		requireNftTablePresent(t, "operator-table")

		if err := b.Apply([]firewall.Table{{Name: "ze_flowspec", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("second apply: %v", err)
		}
		requireNftTableAbsent(t, "flowspec")
		requireNftTablePresent(t, "ze_flowspec")
		requireNftTablePresent(t, "operator-table")
	})
}

// VALIDATES: a table another tool wrote under a name ze used to use survives
// the one-time removal. The name and the inet family match; the chain does not.
// PREVENTS: ze destroying somebody else's kernel state. These names are
// ordinary words -- another FlowSpec-to-nftables tool can use "flowspec" -- and
// deleting its table is a worse failure than the stale rule the removal exists
// to clear. Name and family alone would delete it.
func TestApplyLeavesAnotherToolsTableAlone(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		requireLegacySweepPending(t)
		// Same name, same family, a chain ze never wrote.
		addNftIntegrationTableWithChain(t, "flowspec", "forward")

		b := newNftIntegrationBackend(t)
		if err := b.Apply([]firewall.Table{{Name: "ze_flowspec", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("first apply: %v", err)
		}
		requireNftTablePresent(t, "flowspec")
		requireNftTablePresent(t, "ze_flowspec")

		// And it keeps surviving while the removal is still pending, so the
		// chain test is what saves it rather than the one-shot gate.
		if err := b.Apply([]firewall.Table{{Name: "ze_flowspec", Family: firewall.FamilyInet}}); err != nil {
			t.Fatalf("second apply: %v", err)
		}
		requireNftTablePresent(t, "flowspec")
	})
}

// VALIDATES: an EMPTY desired set still removes the table an older build left.
// PREVENTS: the upgrade this removal exists for going unfixed on the box that
// needs it most -- one with no firewall {} section and no owner registering
// anything, where the only reconcile that will ever run carries nothing.
func TestApplyWithNoDesiredTablesStillRemovesTheLegacyTable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		requireLegacySweepPending(t)
		addNftIntegrationTableWithChain(t, "flowspec", "flowspec-fwd")
		addNftIntegrationTable(t, "operator-table")

		b := newNftIntegrationBackend(t)
		if err := b.Apply(nil); err != nil {
			t.Fatalf("empty apply: %v", err)
		}
		requireNftTableAbsent(t, "flowspec")
		requireNftTablePresent(t, "operator-table")
	})
}

// VALIDATES: every entry in the legacy ledger is removed against a real
// kernel, in the address family its producer wrote it in.
// PREVENTS: an entry that reads right and never fires. The decision raises the
// kernel family and lists that family's chains, so an entry in ip or ip6 goes
// down a path no inet-only proof ever walks: copp and the FlowSpec bridge wrote
// inet, ddos-local wrote ip and ip6, and the anomaly-shape responder wrote one
// name in each.
func TestApplyRemovesEveryLegacyTableInItsOwnFamily(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		requireLegacySweepPending(t)

		addNftIntegrationTableInFamily(t, "copp", "input", nftables.TableFamilyINet)
		addNftIntegrationTableInFamily(t, "flowspec", "flowspec-in", nftables.TableFamilyINet)
		addNftIntegrationTableInFamily(t, "ddos-local", "forward", nftables.TableFamilyIPv4)
		addNftIntegrationTableInFamily(t, "anomaly-shape", "ingress", nftables.TableFamilyIPv4)
		addNftIntegrationTableInFamily(t, "anomaly-shape6", "ingress", nftables.TableFamilyIPv6)
		addNftIntegrationTable(t, "operator-table")

		b := newNftIntegrationBackend(t)
		if err := b.Apply(nil); err != nil {
			t.Fatalf("apply: %v", err)
		}
		for _, name := range []string{"copp", "flowspec", "ddos-local", "anomaly-shape", "anomaly-shape6"} {
			requireNftTableAbsent(t, name)
		}
		requireNftTablePresent(t, "operator-table")
	})
}

// VALIDATES: the removal is a migration with an end. It runs on the first
// reconcile of the process and on no later one, so a table written under a
// legacy name after ze started is left alone.
// PREVENTS: a standing deletion policy shipping under the word "once". Every
// current producer carries the ownership prefix and RegisterTables refuses a
// bare name, so a bare table appearing later is somebody else's by
// construction. Deleting it would be ze destroying another tool's kernel state
// in every release from here on.
//
// It drives firewall.ApplyAll rather than backend.Apply, because ApplyAll is
// what clears the pending flag. Enter gives each test its own process, so this
// test's second reconcile proves the one-time behavior without changing another
// test's initial flag.
func TestTheLegacyRemovalRunsOnceInTheProcess(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		requireLegacySweepPending(t)

		addNftIntegrationTableWithChain(t, "flowspec", "flowspec-fwd")

		if err := firewall.LoadBackend("kernel"); err != nil {
			t.Fatalf("LoadBackend: %v", err)
		}
		t.Cleanup(func() { _ = firewall.CloseBackend() })

		if err := firewall.ApplyAll(); err != nil {
			t.Fatalf("first reconcile: %v", err)
		}
		requireNftTableAbsent(t, "flowspec")
		if firewall.LegacySweepPending() {
			t.Fatal("the removal is still pending after a reconcile reached the backend")
		}

		// Written while ze was running, so it is not what an older build left.
		addNftIntegrationTableWithChain(t, "flowspec", "flowspec-fwd")
		if err := firewall.ApplyAll(); err != nil {
			t.Fatalf("second reconcile: %v", err)
		}
		requireNftTablePresent(t, "flowspec")
	})
}

func nftIntegrationRuleCount(t *testing.T, tableName, chainName string) int {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := conn.ListTables()
	if err != nil {
		t.Fatalf("list nft tables: %v", err)
	}
	for _, table := range tables {
		if table.Name != tableName {
			continue
		}
		rules, err := conn.GetRules(table, &nftables.Chain{Name: chainName, Table: table})
		if err != nil {
			t.Fatalf("get rules of %q/%q: %v", tableName, chainName, err)
		}
		return len(rules)
	}
	t.Fatalf("nft table %q is absent", tableName)
	return 0
}

// VALIDATES: a table whose first chain jumps to a chain listed after it is
// accepted by the kernel, and the jump reaches the second chain.
// PREVENTS: the ze_copp refusal. applyTable added each chain together with its
// rules, so the input chain's `jump bgp-neighbor` reached the kernel before
// chain bgp-neighbor existed, the kernel answered ENOENT ("netlink receive: no
// such file or directory") and refused the whole table, and the daemon failed
// to start. The method: one Apply of a base chain that jumps forward, then a
// read of both chains and of the verdict the first chain's rule carries.
func TestApplyAcceptsAJumpToAChainListedLater(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		b := newNftIntegrationBackend(t)

		desired := []firewall.Table{{
			Name:   "ze_fw_forward_jump",
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{
				{
					Name:     "input",
					IsBase:   true,
					Type:     firewall.ChainFilter,
					Hook:     firewall.HookInput,
					Priority: 0,
					Policy:   firewall.PolicyAccept,
					Terms: []firewall.Term{{
						Name:    "to-neighbor",
						Matches: []firewall.Match{firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 179, Hi: 179}}}},
						Actions: []firewall.Action{firewall.Jump{Target: "neighbor"}},
					}},
				},
				{
					Name: "neighbor",
					Terms: []firewall.Term{{
						Name:    "neighbor-accept",
						Actions: []firewall.Action{firewall.Accept{}},
					}},
				},
			},
		}}

		if err := b.Apply(desired); err != nil {
			t.Fatalf("apply of a forward jump: %v", err)
		}
		if got := nftIntegrationRuleCount(t, "ze_fw_forward_jump", "input"); got != 1 {
			t.Fatalf("chain input holds %d rules, want 1", got)
		}
		if got := nftIntegrationRuleCount(t, "ze_fw_forward_jump", "neighbor"); got != 1 {
			t.Fatalf("chain neighbor holds %d rules, want 1", got)
		}
		if target := nftIntegrationJumpTarget(t, "ze_fw_forward_jump", "input"); target != "neighbor" {
			t.Fatalf("the input rule jumps to %q, want %q", target, "neighbor")
		}
	})
}

// VALIDATES: a table whose forward chain offloads to a flowtable of the same
// table applies, and the rule reads back naming that flowtable.
// PREVENTS: a flow-offload config the operator can commit but the kernel
// refuses. The 2026-10-27 guest failure was fixed by enabling the flowtable
// kernel symbols and adding flowtables before their rules; the journal records
// the guest proof (kernel-refuses-what-the-installer-sends.md). A host booted
// without that kernel support still fails with ENOENT, including under Enter:
// a user namespace supplies privilege, not an absent kernel implementation.
// The method: one Apply of a flowtable on lo and a forward base chain whose
// rule offloads to it, then a read of the flowtable and of the offload
// expression the rule carries.
func TestApplyAcceptsAFlowOffloadToATableFlowtable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		b := newNftIntegrationBackend(t)

		desired := []firewall.Table{{
			Name:   "ze_fw_flow_offload",
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{
				Name:     "forward",
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookForward,
				Priority: 0,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "offload",
					Actions: []firewall.Action{firewall.FlowOffload{FlowtableName: "ft"}},
				}},
			}},
			Flowtables: []firewall.Flowtable{{
				Name:     "ft",
				Hook:     firewall.HookIngress,
				Priority: 0,
				Devices:  []string{"lo"},
			}},
		}}

		if err := b.Apply(desired); err != nil {
			t.Fatalf("apply of a flow offload to a table flowtable: %v%s", err,
				kernelfeature.Explain("CONFIG_NF_FLOW_TABLE", "CONFIG_NF_FLOW_TABLE_INET", "CONFIG_NFT_FLOW_OFFLOAD"))
		}
		if got := nftIntegrationRuleCount(t, "ze_fw_flow_offload", "forward"); got != 1 {
			t.Fatalf("chain forward holds %d rules, want 1", got)
		}
		if target := nftIntegrationOffloadTarget(t, "ze_fw_flow_offload", "forward"); target != "ft" {
			t.Fatalf("the forward rule offloads to %q, want %q", target, "ft")
		}
	})
}

// nftIntegrationOffloadTarget returns the flowtable the single flow offload
// expression of tableName/chainName names, after checking the table holds a
// flowtable of that name. It fails the test when either is missing.
func nftIntegrationOffloadTarget(t *testing.T, tableName, chainName string) string {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := conn.ListTables()
	if err != nil {
		t.Fatalf("list nft tables: %v", err)
	}
	for _, table := range tables {
		if table.Name != tableName {
			continue
		}
		flowtables, err := conn.ListFlowtables(table)
		if err != nil {
			t.Fatalf("list flowtables of %q: %v", tableName, err)
		}
		rules, err := conn.GetRules(table, &nftables.Chain{Name: chainName, Table: table})
		if err != nil {
			t.Fatalf("get rules of %q/%q: %v", tableName, chainName, err)
		}
		for _, rule := range rules {
			for _, e := range rule.Exprs {
				offload, ok := e.(*expr.FlowOffload)
				if !ok {
					continue
				}
				for _, ft := range flowtables {
					if ft.Name == offload.Name {
						return offload.Name
					}
				}
				t.Fatalf("the rule offloads to %q, which table %q does not hold", offload.Name, tableName)
			}
		}
		t.Fatalf("chain %q/%q holds no flow offload expression", tableName, chainName)
	}
	t.Fatalf("nft table %q is absent", tableName)
	return ""
}

// nftIntegrationJumpTarget returns the chain the single jump verdict of
// tableName/chainName names, and fails the test when the chain holds none.
func nftIntegrationJumpTarget(t *testing.T, tableName, chainName string) string {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := conn.ListTables()
	if err != nil {
		t.Fatalf("list nft tables: %v", err)
	}
	for _, table := range tables {
		if table.Name != tableName {
			continue
		}
		rules, err := conn.GetRules(table, &nftables.Chain{Name: chainName, Table: table})
		if err != nil {
			t.Fatalf("get rules of %q/%q: %v", tableName, chainName, err)
		}
		for _, rule := range rules {
			for _, e := range rule.Exprs {
				v, ok := e.(*expr.Verdict)
				if ok && v.Kind == expr.VerdictJump {
					return v.Chain
				}
			}
		}
		t.Fatalf("chain %q/%q holds no jump verdict", tableName, chainName)
	}
	t.Fatalf("nft table %q is absent", tableName)
	return ""
}

// tcpMSSClampConfig is the operator's config for the clamp proof: a forward
// base chain whose one term clamps TCP SYNs to 1400. It goes through
// firewall.ParseFirewallConfig, the parse the daemon runs, so the rule under
// test is the one `tcp-mss-set 1400;` produces, not a hand-built action.
const tcpMSSClampConfig = `{"firewall":{"table":{"mss":{"family":"inet","chain":{"forward":{` +
	`"type":"filter","hook":"forward","priority":"0","policy":"accept",` +
	`"term":{"clamp":{"when":{"protocol":"tcp","tcp-flags":"syn"},"then":{"tcp-mss-set":"1400"}}}}}}}}}`

// VALIDATES: spec-home-cpe-21 AC-1..AC-3 -- a SYN forwarded through the rule
// Ze installs for `tcp-mss-set 1400` leaves with MSS 1400 when it arrived with
// 1460, keeps 1300 when it arrived with 1300, and gains no option when it
// carried none, for IPv4 and for IPv6.
// PREVENTS: an MSS clamp that raises a smaller MSS. RFC 9293 Section 3.7.2:
// "The TCP MSS Option specifies an upper bound for the size of packets that
// can be received (see [43])." Raising it tells the sender it may send
// segments the receiver never offered to take.
//
// Ze's lowering does not compare: lowerSetTCPMSS emits an immediate and an
// exthdr write of two bytes at offset 2 of option kind 2. The kernel compares
// for it, in nft_exthdr_tcp_set_eval (net/netfilter/nft_exthdr.c), inside the
// two-byte arm only: "if (ntohs(old.v16) <= ntohs(new.v16)) return;". So the
// no-raise outcome depends on the write length Ze installs, and this test is
// the proof on the state Ze installs that the stack never raises.
//
// The method: one router namespace with two veth pairs (msslab). A SYN is
// injected on the ingress peer, forwarded by the kernel through the forward
// chain, and read on the egress peer, so the assertion is on the forwarded
// packet, never on the ruleset.
//
// The two proofs have two breaks in Ze's code:
//   - lowering (AC-1): lowerAction answers no expressions for
//     firewall.SetTCPMSS. The 1460 SYN then arrives as 1460, and this test
//     goes red; restored, it is green.
//   - no raise (AC-2): this test cannot discriminate it. Both breaks that
//     could raise the MSS are refused by Ze's 7.3 kernel in this test's
//     sandbox when the table is applied, so the run goes red at Apply, never
//     at the assertion: a four-byte option write at offset 0 ("operation not
//     supported") and a raw two-byte payload write at transport header
//     offset 22 with the inet checksum at offset 16 ("operation not
//     permitted"), both measured 2026-11-08. The payload break is proven in
//     the home-CPE lab instead: in scenario lan-services the 1300 SYN arrives
//     with MSS 1400 under it, and with 1300 on the restored code.
//
// The 1460 case is the positive control for the other two: a lab that
// forwarded nothing, or a rule that never matched, fails it.
func TestTCPMSSSetClampsNeverRaises(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		lab, err := msslab.Open("zemssin", "zemssout")
		if err != nil {
			t.Fatalf("build the router: %v", err)
		}
		t.Cleanup(func() {
			if err := lab.Close(); err != nil {
				t.Errorf("remove the router: %v", err)
			}
		})

		tables, err := firewall.ParseFirewallConfig(tcpMSSClampConfig, policygroup.FromSection(map[string]any{}))
		if err != nil {
			t.Fatalf("parse the tcp-mss-set config: %v", err)
		}
		b := newNftIntegrationBackend(t)
		if err := b.Apply(tables); err != nil {
			t.Fatalf("apply the tcp-mss-set table: %v", err)
		}

		cases := []struct {
			name string
			sent msslab.Option
			want msslab.Option
		}{
			{"larger MSS is lowered", msslab.Option{Present: true, Value: 1460}, msslab.Option{Present: true, Value: 1400}},
			{"smaller MSS is kept", msslab.Option{Present: true, Value: 1300}, msslab.Option{Present: true, Value: 1300}},
			{"absent MSS stays absent", msslab.Option{}, msslab.Option{}},
		}
		for _, family := range []msslab.Family{msslab.FamilyIPv4, msslab.FamilyIPv6} {
			for _, c := range cases {
				seen, err := lab.Forward(family, c.sent, 3*time.Second)
				if err != nil {
					t.Fatalf("%s, %s: %v", family, c.name, err)
				}
				if seen.MSS != c.want {
					t.Errorf("%s, %s: sent %+v, the forwarded SYN carries %+v, want %+v",
						family, c.name, c.sent, seen.MSS, c.want)
				}
				if !c.sent.Present && seen.HeaderOctets != 20 {
					t.Errorf("%s, %s: the forwarded TCP header is %d octets, want 20 (no option added)",
						family, c.name, seen.HeaderOctets)
				}
			}
		}
	})
}

// tcpMSSClampToPMTUConfig is the operator's config for the route-MSS proof: a
// forward base chain whose one term clamps TCP SYNs to the route MSS. It goes
// through firewall.ParseFirewallConfig and firewall.ValidateTables, the parse
// and verify the daemon runs, so the rule under test is the one
// `tcp-mss-clamp-to-pmtu;` produces.
const tcpMSSClampToPMTUConfig = `{"firewall":{"table":{"mss":{"family":"inet","chain":{"forward":{` +
	`"type":"filter","hook":"forward","priority":"0","policy":"accept",` +
	`"term":{"clamp":{"when":{"protocol":"tcp","tcp-flags":"syn"},"then":{"tcp-mss-clamp-to-pmtu":""}}}}}}}}}`

// VALIDATES: spec-home-cpe-9 AC-1..AC-3 and A-2. A SYN forwarded through the
// rule Ze installs for `tcp-mss-clamp-to-pmtu` leaves with the route MSS:
// with an egress MTU of 1492 (a PPPoE link), MSS 1460 leaves as 1452 for IPv4
// and 1432 for IPv6, MSS 1200 is kept, and a SYN with no MSS gains none. With
// the route back to the source smaller (ingress MTU 1400), the kernel takes
// that MTU instead (get_tcpmss, net/netfilter/nft_rt.c), so 1460 leaves as
// 1360 and 1340.
// PREVENTS: a clamp that ignores the route, and one that raises a smaller MSS.
// RFC 9293 Section 3.7.1: "The MSS value to be sent in an MSS Option should be
// equal to the effective MTU minus the fixed IP and TCP headers."
//
// The method is TestTCPMSSSetClampsNeverRaises's: one router namespace with
// two veth pairs (msslab), the SYN injected on the ingress peer, forwarded by
// the kernel through the forward chain, and read on the egress peer, so the
// assertion is on the forwarded packet.
//
// Red walk, each run red then green on Ze's kernel:
//   - lowering (AC-1, AC-2): lowerAction answers no expressions for
//     firewall.ClampTCPMSSToPMTU. The 1460 SYN then arrives as 1460.
//   - byte order: lowerClampTCPMSSToPMTU drops the Byteorder expression. The
//     write then reads the host-order route MSS as network order, the kernel
//     guard sees a value above 1460 and skips the write, and the 1460 SYN
//     arrives as 1460 on a little-endian host.
//
// The 1460 cases are the positive control for the 1200 and absent cases: a
// lab that forwarded nothing, or a rule that never matched, fails them.
func TestTCPMSSClampToPMTU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		lab, err := msslab.Open("zepmtuin", "zepmtuout")
		if err != nil {
			t.Fatalf("build the router: %v", err)
		}
		t.Cleanup(func() {
			if err := lab.Close(); err != nil {
				t.Errorf("remove the router: %v", err)
			}
		})

		tables, err := firewall.ParseFirewallConfig(tcpMSSClampToPMTUConfig, policygroup.FromSection(map[string]any{}))
		if err != nil {
			t.Fatalf("parse the tcp-mss-clamp-to-pmtu config: %v", err)
		}
		if err := firewall.ValidateTables(tables); err != nil {
			t.Fatalf("verify the tcp-mss-clamp-to-pmtu config: %v", err)
		}
		b := newNftIntegrationBackend(t)
		if err := b.Apply(tables); err != nil {
			t.Fatalf("apply the tcp-mss-clamp-to-pmtu table: %v", err)
		}

		mss := func(v uint16) msslab.Option { return msslab.Option{Present: true, Value: v} }
		steps := []struct {
			name            string
			ingress, egress int
			family          msslab.Family
			sent, want      msslab.Option
		}{
			{"PPPoE egress, larger MSS is lowered", 1500, 1492, msslab.FamilyIPv4, mss(1460), mss(1452)},
			{"PPPoE egress, larger MSS is lowered", 1500, 1492, msslab.FamilyIPv6, mss(1460), mss(1432)},
			{"PPPoE egress, smaller MSS is kept", 1500, 1492, msslab.FamilyIPv4, mss(1200), mss(1200)},
			{"PPPoE egress, smaller MSS is kept", 1500, 1492, msslab.FamilyIPv6, mss(1200), mss(1200)},
			{"PPPoE egress, absent MSS stays absent", 1500, 1492, msslab.FamilyIPv4, msslab.Option{}, msslab.Option{}},
			{"PPPoE egress, absent MSS stays absent", 1500, 1492, msslab.FamilyIPv6, msslab.Option{}, msslab.Option{}},
			{"smaller route back to the source", 1400, 1492, msslab.FamilyIPv4, mss(1460), mss(1360)},
			{"smaller route back to the source", 1400, 1492, msslab.FamilyIPv6, mss(1460), mss(1340)},
		}
		for _, s := range steps {
			if err := lab.SetMTU(s.ingress, s.egress); err != nil {
				t.Fatalf("%s, %s: %v", s.family, s.name, err)
			}
			seen, err := lab.Forward(s.family, s.sent, 3*time.Second)
			if err != nil {
				t.Fatalf("%s, %s: %v", s.family, s.name, err)
			}
			if seen.MSS != s.want {
				t.Errorf("%s, %s (MTU in %d, out %d): sent %+v, the forwarded SYN carries %+v, want %+v",
					s.family, s.name, s.ingress, s.egress, s.sent, seen.MSS, s.want)
			}
			if !s.sent.Present && seen.HeaderOctets != 20 {
				t.Errorf("%s, %s: the forwarded TCP header is %d octets, want 20 (no option added)",
					s.family, s.name, seen.HeaderOctets)
			}
		}
	})
}

// VALIDATES: spec-firewall-dynamic-set-config-fidelity AC-1, AC-4, A-1, and A-2 --
// real Linux nftables accepts and reads back a flags-interval IPv4+IPv6 CIDR set
// (including unsorted inputs, adjacent prefixes, a top-of-space open-ended prefix,
// and flags-timeout element timeouts) alongside a MatchTCPFlags rule guarded by
// `meta l4proto tcp` without an explicit `protocol tcp` match.
// PREVENTS: kernel EEXIST on adjacent intervals, EINVAL on interval element
// timeouts or wrapped top-of-space IntervalEnd markers, or unguarded TCP flag
// byte-13 payload reads.
func TestNftIntegration_IntervalCIDRSetAndTCPFlags(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		desired := []firewall.Table{{
			Name:   "ze_fw_cidr_tcp",
			Family: firewall.FamilyInet,
			Sets: []firewall.Set{
				{
					Name:  "nets_v4",
					Type:  firewall.SetTypeIPv4,
					Flags: firewall.SetFlagInterval | firewall.SetFlagTimeout,
					Elements: []firewall.SetElement{
						{Value: "198.51.100.1"},
						{Value: "192.0.2.0/25", Timeout: 3600},
						{Value: "192.0.2.128/25"},
						{Value: "255.255.255.0/24", Timeout: 600},
					},
				},
				{
					Name:  "nets_v6",
					Type:  firewall.SetTypeIPv6,
					Flags: firewall.SetFlagInterval,
					Elements: []firewall.SetElement{
						{Value: "ffff::/16"},
						{Value: "2001:db8::/32"},
						{Value: "2001:db9::1"},
					},
				},
			},
			Chains: []firewall.Chain{{
				Name:     "input",
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookInput,
				Priority: 0,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{
					{
						Name:    "block-v4",
						Matches: []firewall.Match{firewall.MatchInSet{SetName: "nets_v4", MatchField: firewall.SetFieldSourceAddr}},
						Actions: []firewall.Action{firewall.Drop{}},
					},
					{
						Name:    "block-v6",
						Matches: []firewall.Match{firewall.MatchInSet{SetName: "nets_v6", MatchField: firewall.SetFieldSourceAddr}},
						Actions: []firewall.Action{firewall.Drop{}},
					},
					{
						Name:    "syn-only",
						Matches: []firewall.Match{firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN, Mask: firewall.TCPFlagSYN}},
						Actions: []firewall.Action{firewall.Accept{}},
					},
					{
						Name: "syn-ack",
						Matches: []firewall.Match{
							firewall.MatchProtocol{Protocol: "tcp"},
							firewall.MatchTCPFlags{
								Flags: firewall.TCPFlagSYN | firewall.TCPFlagACK,
								Mask:  firewall.TCPFlagSYN | firewall.TCPFlagACK,
							},
						},
						Actions: []firewall.Action{firewall.Accept{}},
					},
				},
			}},
		}}

		if err := firewall.ValidateTables(desired); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		b := newNftIntegrationBackend(t)
		if err := b.Apply(desired); err != nil {
			t.Fatalf("Apply interval CIDR + TCP flags table: %v", err)
		}

		readBack, err := b.ListTables()
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		var tbl *firewall.Table
		for i := range readBack {
			if readBack[i].Name == "ze_fw_cidr_tcp" {
				tbl = &readBack[i]
				break
			}
		}
		if tbl == nil {
			t.Fatal("table ze_fw_cidr_tcp absent from ListTables")
		}

		setsByName := make(map[string]firewall.Set, len(tbl.Sets))
		for _, s := range tbl.Sets {
			setsByName[s.Name] = s
		}

		v4, ok := setsByName["nets_v4"]
		if !ok {
			t.Fatal("set nets_v4 absent from readback")
		}
		if v4.Flags&(firewall.SetFlagInterval|firewall.SetFlagTimeout) != (firewall.SetFlagInterval | firewall.SetFlagTimeout) {
			t.Errorf("nets_v4 flags = %v, want Interval|Timeout", v4.Flags)
		}
		requireSetElementsPresent(t, "nets_v4", v4.Elements, []firewall.SetElement{
			{Value: "192.0.2.0", Timeout: 3600},
			{Value: "192.0.2.128", IntervalEnd: true},
			{Value: "192.0.2.128"},
			{Value: "192.0.3.0", IntervalEnd: true},
			{Value: "198.51.100.1"},
			{Value: "198.51.100.2", IntervalEnd: true},
			{Value: "255.255.255.0", Timeout: 600},
		})
		for _, el := range v4.Elements {
			if el.IntervalEnd && el.Timeout != 0 {
				t.Errorf("nets_v4 IntervalEnd element %q carries non-zero timeout %d", el.Value, el.Timeout)
			}
		}

		v6, ok := setsByName["nets_v6"]
		if !ok {
			t.Fatal("set nets_v6 absent from readback")
		}
		if v6.Flags&firewall.SetFlagInterval == 0 {
			t.Errorf("nets_v6 flags = %v, want Interval", v6.Flags)
		}
		requireSetElementsPresent(t, "nets_v6", v6.Elements, []firewall.SetElement{
			{Value: "2001:db8::"},
			{Value: "2001:db9::", IntervalEnd: true},
			{Value: "2001:db9::1"},
			{Value: "2001:db9::2", IntervalEnd: true},
			{Value: "ffff::"},
		})

		requireTCPFlagsRuleGuarded(t, "ze_fw_cidr_tcp", "input", "syn-only", byte(firewall.TCPFlagSYN), byte(firewall.TCPFlagSYN))
		if got := nftIntegrationRuleCount(t, "ze_fw_cidr_tcp", "input"); got != 4 {
			t.Fatalf("chain input holds %d rules, want 4", got)
		}
	})
}

func requireSetElementsPresent(t *testing.T, setName string, got, want []firewall.SetElement) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("set %q missing expected element %+v (readback: %+v)", setName, w, got)
		}
	}
}

func requireTCPFlagsRuleGuarded(t *testing.T, tableName, chainName, termName string, wantFlags, wantMask byte) {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	tables, err := conn.ListTables()
	if err != nil {
		t.Fatalf("list nft tables: %v", err)
	}
	for _, table := range tables {
		if table.Name != tableName {
			continue
		}
		rules, err := conn.GetRules(table, &nftables.Chain{Name: chainName, Table: table})
		if err != nil {
			t.Fatalf("get rules of %q/%q: %v", tableName, chainName, err)
		}
		for _, rule := range rules {
			if string(rule.UserData) != termName {
				continue
			}
			if len(rule.Exprs) < 5 {
				t.Fatalf("rule %q has %d expressions, want at least 5: %#v", termName, len(rule.Exprs), rule.Exprs)
			}
			meta, ok := rule.Exprs[0].(*expr.Meta)
			if !ok || meta.Key != expr.MetaKeyL4PROTO {
				t.Fatalf("rule %q expr[0] = %#v, want Meta(L4PROTO)", termName, rule.Exprs[0])
			}
			protoCmp, ok := rule.Exprs[1].(*expr.Cmp)
			if !ok || protoCmp.Op != expr.CmpOpEq || !bytes.Equal(protoCmp.Data, []byte{unix.IPPROTO_TCP}) {
				t.Fatalf("rule %q expr[1] = %#v, want Cmp(Eq, IPPROTO_TCP)", termName, rule.Exprs[1])
			}
			payload, ok := rule.Exprs[2].(*expr.Payload)
			if !ok || payload.Base != expr.PayloadBaseTransportHeader || payload.Offset != 13 || payload.Len != 1 {
				t.Fatalf("rule %q expr[2] = %#v, want Payload(Transport, 13, 1)", termName, rule.Exprs[2])
			}
			bw, ok := rule.Exprs[3].(*expr.Bitwise)
			if !ok || !bytes.Equal(bw.Mask, []byte{wantMask}) {
				t.Fatalf("rule %q expr[3] = %#v, want Bitwise(mask=%x)", termName, rule.Exprs[3], wantMask)
			}
			flagsCmp, ok := rule.Exprs[4].(*expr.Cmp)
			if !ok || flagsCmp.Op != expr.CmpOpEq || !bytes.Equal(flagsCmp.Data, []byte{wantFlags}) {
				t.Fatalf("rule %q expr[4] = %#v, want Cmp(Eq, %x)", termName, rule.Exprs[4], wantFlags)
			}
			return
		}
		t.Fatalf("term %q not found in %q/%q", termName, tableName, chainName)
	}
	t.Fatalf("nft table %q is absent", tableName)
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-8 -- SetTypeIfname
// sets carry host-endian KeyByteOrder so both nftables kernel readback and
// `nft -n list table` render exact interface names ("eth0", "eth1") instead of
// byte-swapped empty strings.
// PREVENTS: missing KeyByteOrder on TypeIFName sets causing nftables CLI listing
// to byte-swap the 16-byte IFNAMSIZ key so the NUL padding lands at byte 0.
func TestNftIntegration_IfnameSetElements(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		desired := []firewall.Table{{
			Name:   "ze_fw_ifname_set",
			Family: firewall.FamilyInet,
			Sets: []firewall.Set{{
				Name: "pgi_uplinks",
				Type: firewall.SetTypeIfname,
				Elements: []firewall.SetElement{
					{Value: "eth0"},
					{Value: "eth1"},
				},
			}},
			Chains: []firewall.Chain{{
				Name:     "input",
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookInput,
				Priority: 0,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "allow-uplinks",
					Matches: []firewall.Match{firewall.MatchInSet{SetName: "pgi_uplinks", MatchField: firewall.SetFieldInputIface}},
					Actions: []firewall.Action{firewall.Accept{}},
				}},
			}},
		}}
		if err := firewall.ValidateTables(desired); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		b := newNftIntegrationBackend(t)
		if err := b.Apply(desired); err != nil {
			t.Fatalf("Apply ifname set table: %v", err)
		}
		readBack, err := b.ListTables()
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		var found bool
		for _, tbl := range readBack {
			if tbl.Name != "ze_fw_ifname_set" {
				continue
			}
			for _, s := range tbl.Sets {
				if s.Name == "pgi_uplinks" {
					found = true
					requireSetElementsPresent(t, "pgi_uplinks", s.Elements, []firewall.SetElement{
						{Value: "eth0"},
						{Value: "eth1"},
					})
				}
			}
		}
		if !found {
			t.Fatal("pgi_uplinks absent from ListTables")
		}
		if nftBin, err := exec.LookPath("nft"); err == nil {
			out, err := exec.CommandContext(t.Context(), nftBin, "-n", "list", "table", "inet", "ze_fw_ifname_set").CombinedOutput()
			if err != nil {
				t.Fatalf("nft -n list table failed: %v\n%s", err, out)
			}
			text := string(out)
			if !strings.Contains(text, `"eth0"`) || !strings.Contains(text, `"eth1"`) {
				t.Fatalf("nft -n list table did not render eth0/eth1:\n%s", text)
			}
		}
	})
}
