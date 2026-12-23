// Design: docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md -- what the virtual-MAC macvlan receives in Backup
// RFC: standards/rfc/short/rfc9568.md (VRRPv3) -- Section 6.4.2 Backup
// Related: ownerfilter.go -- the same firewall-registry route for the owner's answers
// Related: instance.go -- run, doInstallVIPs and doRemoveVIPs own this filter's lifetime
// Related: filterledger.go -- what the firewall holds, and the changes that wait
//
// The virtual-MAC macvlan exists for the whole life of a group, in every state:
// it is created at config apply so its MAC stays stable across failovers. It
// derives no IPv6 link-local of its own (iface creates it with addr_gen_mode
// none), and the virtual addresses, the virtual link-local among them, wait for
// promotion. A frame addressed to the Virtual Router MAC that reaches a
// Backup, for example by unknown-unicast flooding after a failover, is therefore
// received by the macvlan, and with forwarding enabled the kernel forwards it.
//
// RFC 3768, RFC 5798 and RFC 9568 Section 6.4.2 forbid that. While the instance
// is not Active this file drops, at the inet prerouting hook, host-type packets
// received by the macvlan. A PRIVATE macvlan selects unicast by its destination
// MAC and classifies it as PACKET_HOST, so this is exactly destination-VMAC
// traffic. Multicast advertisements from a peer sharing the VMAC are redirected
// exclusively to the macvlan; they must survive this filter and reach its raw
// socket. Broadcast and multicast, including IPv6 ND, keep their packet types.
// ARP is not carried by the inet family.
//
// The rules reach the kernel through the firewall component's table registry,
// under an owner separate from the other two filters', because each set changes
// at its own moments and one owner registration replaces the other.
package vrrp

import (
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// backupFilterTableName carries the "ze_" ownership prefix ApplyTables
	// requires.
	backupFilterTableName = "ze_vrrp_backup"
	// backupFilterChainName is the base chain at the prerouting hook, which
	// runs before the routing decision, so a dropped packet is neither
	// forwarded nor delivered locally.
	backupFilterChainName = "prerouting"
	// backupFilterOwner is this filter's identity in the firewall table
	// registry, distinct from acceptFilterOwner and ownerFilterOwner.
	backupFilterOwner = "vrrp-backup"
)

// backupFilterState holds, for each VRRP instance that is not Active, the
// virtual-MAC device whose received unicast packets are dropped.
//
// Process-wide, because one kernel table carries every group's rules. Bounded
// by the configured group count, which is operator configuration.
var (
	backupFilterMu    sync.Mutex
	backupFilterState = map[string]string{}
)

// backupFilterLedger holds the changes that wait because the firewall did not take
// them. backupFilterState never holds a refused entry.
var backupFilterLedger = &filterLedger[string]{
	filter:  "backup-discard",
	missing: "it forwards frames that hosts send to the virtual MAC while it is not master",
	stays:   "it drops the frames that hosts send to the virtual MAC, also while it is master",
	same:    func(a, b string) bool { return a == b },
	waiting: map[string]filterWaiting[string]{},
}

// setBackupFilter records that device, one instance's virtual-MAC macvlan, MUST
// NOT pass on VMAC-addressed unicast, and reconciles the kernel. After an error the
// retry worker publishes the entry again. The caller MUST call
// clearBackupFilter when the instance becomes Active, or it drops the traffic
// an Active router has to forward, and when the instance stops.
func setBackupFilter(instanceOwner, device string) error {
	backupFilterMu.Lock()
	defer backupFilterMu.Unlock()

	want := filterWant[string]{entry: device, set: true}
	return backupFilterLedger.change(backupFilterState, instanceOwner, want, reconcileBackupFilterLocked)
}

// clearBackupFilter withdraws one instance's entry. It MUST be called after
// setBackupFilter once the instance is Active or stopped. It reconciles only if
// there is an entry to remove or a change that waits.
func clearBackupFilter(instanceOwner string) error {
	backupFilterMu.Lock()
	defer backupFilterMu.Unlock()

	return backupFilterLedger.change(backupFilterState, instanceOwner, filterWant[string]{}, reconcileBackupFilterLocked)
}

// retryBackupFilter publishes one instance's waiting change again.
func retryBackupFilter(instanceOwner string) error {
	backupFilterMu.Lock()
	defer backupFilterMu.Unlock()

	return backupFilterLedger.retry(backupFilterState, instanceOwner, reconcileBackupFilterLocked)
}

// reconcileBackupFilterLocked publishes the current entries and reconciles the
// kernel. Synchronous under backupFilterMu for the reason
// reconcileAcceptFilterLocked gives: two instances applying snapshots out of
// order would leave the kernel holding the older one.
func reconcileBackupFilterLocked() error {
	devices := make([]string, 0, len(backupFilterState))
	for _, device := range backupFilterState {
		devices = append(devices, device)
	}
	return backupFilterPublish(backupFilterTables(devices))
}

// backupFilterPublish hands the desired tables to the firewall component. It is
// a var so a test can watch what this package publishes without a kernel.
var backupFilterPublish = func(tables []firewall.Table) error {
	return applyFilterTables(backupFilterOwner, tables)
}

// backupFilterTables builds the inet table that drops unicast each device
// receives. No device gives no table, so the last Backup to leave withdraws it
// instead of leaving an empty table behind.
//
// The devices are sorted and deduplicated: map iteration order is not stable,
// and the kernel rules would otherwise be rewritten on every apply.
func backupFilterTables(devices []string) []firewall.Table {
	slices.Sort(devices)
	devices = slices.Compact(devices)
	if len(devices) == 0 {
		return nil
	}

	terms := make([]firewall.Term, 0, len(devices))
	for _, device := range devices {
		terms = append(terms, backupDiscardTerm(device))
	}
	return []firewall.Table{{
		Name:   backupFilterTableName,
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:     backupFilterChainName,
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookPrerouting,
			Priority: 0,
			Policy:   firewall.PolicyAccept,
			Terms:    terms,
		}},
	}}
}

// backupDiscardTerm drops unicast received by one PRIVATE virtual-MAC device.
func backupDiscardTerm(device string) firewall.Term {
	// RFC 9568 Section 6.4.2: "It MUST discard packets with a destination
	// link-layer MAC address equal to the Virtual Router MAC address."
	var tb textbuf.Buffer
	return firewall.Term{
		Name:    tb.Str("discard-").Str(device).String(),
		Matches: []firewall.Match{firewall.MatchInputInterface{Name: device}, firewall.MatchUnicast{}},
		Actions: []firewall.Action{firewall.Drop{}},
	}
}
