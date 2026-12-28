// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- differential per-table netlink apply

//go:build linux

package firewallnft

import (
	"net/netip"
	"os"
	"slices"
	"testing"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
)

type recordedTableOp struct {
	msgType netlink.HeaderType
	table   string
}

// TestFirewallNFTPreservesUnchangedTopLevelTables verifies that differential
// per-table reconciliation in backend.Apply emits no NFT_MSG_DELTABLE or
// NFT_MSG_NEWTABLE for unchanged ze_* tables when sibling tables are added,
// modified, or deleted, skips empty batch flushes, recovers from out-of-band
// deletion, and clears cached table specs after an unconfirmed batch.
//
// VALIDATES: spec-vrf-5-dynamic AC-1, AC-6, Phase 4 (differential firewall
// apply).
// PREVENTS: indirect FurtherWatchRoots reconciles flushing counters or
// handles on unchanged top-level ze_* tables.
func TestFirewallNFTPreservesUnchangedTopLevelTables(t *testing.T) {
	k := &tableKernel{}
	var recorded []recordedTableOp
	var commits int

	conn, err := nftables.New(nftables.WithTestDial(k.list))
	require.NoError(t, err)
	b := &backend{
		conn: conn,
		newBatchConn: func(*batchBufferSpec) (*nftables.Conn, error) {
			return nftables.New(nftables.WithTestDial(func(batch []netlink.Message) ([]netlink.Message, error) {
				commits++
				for _, m := range batch {
					if m.Header.Type != nftMessageType(unix.NFT_MSG_NEWTABLE) &&
						m.Header.Type != nftMessageType(unix.NFT_MSG_DELTABLE) {
						continue
					}
					attrs, attrErr := netlink.NewAttributeDecoder(m.Data[4:])
					require.NoError(t, attrErr)
					for attrs.Next() {
						if attrs.Type() == unix.NFTA_TABLE_NAME {
							recorded = append(recorded, recordedTableOp{
								msgType: m.Header.Type,
								table:   attrs.String(),
							})
						}
					}
				}
				return k.commit(batch)
			}))
		},
		applied:       make(map[string]struct{}),
		appliedSets:   make(map[tableKey][]firewall.Set),
		appliedTables: make(map[tableKey]firewall.Table),
	}

	filterTable := func(prefix string) firewall.Table {
		return firewall.Table{
			Name:   "ze_filter",
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{
				Name:     "in",
				IsBase:   true,
				Type:     firewall.ChainTypeFilter,
				Hook:     firewall.HookInput,
				Priority: 0,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "allow",
					Matches: []firewall.Match{firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix(prefix)}}},
					Actions: []firewall.Action{firewall.Accept{}},
				}},
			}},
		}
	}
	prTable := func(name string) firewall.Table {
		return firewall.Table{
			Name:   name,
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{
				Name:     "pre",
				IsBase:   true,
				Type:     firewall.ChainTypeFilter,
				Hook:     firewall.HookPrerouting,
				Priority: -150,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "mark",
					Actions: []firewall.Action{firewall.SetMark{Value: 100}},
				}},
			}},
		}
	}

	zeFilter := filterTable("10.0.0.0/8")
	zePRRed := prTable("ze_pr_red")
	zePRBlue := prTable("ze_pr_blue")

	// 1. Initial apply installs both ze_filter and ze_pr_red.
	require.NoError(t, b.Apply([]firewall.Table{zeFilter, zePRRed}))
	assert.Contains(t, recorded, recordedTableOp{msgType: nftMessageType(unix.NFT_MSG_NEWTABLE), table: "ze_filter"})
	assert.Contains(t, recorded, recordedTableOp{msgType: nftMessageType(unix.NFT_MSG_NEWTABLE), table: "ze_pr_red"})

	// 2. Sibling VRF table swaps ze_pr_red -> ze_pr_blue; ze_filter MUST NOT be deleted or re-added.
	recorded = nil
	commits = 0
	require.NoError(t, b.Apply([]firewall.Table{zeFilter, zePRBlue}))
	assert.Equal(t, 1, commits)
	assert.Equal(t, []recordedTableOp{
		{msgType: nftMessageType(unix.NFT_MSG_DELTABLE), table: "ze_pr_red"},
		{msgType: nftMessageType(unix.NFT_MSG_NEWTABLE), table: "ze_pr_blue"},
	}, recorded)

	// 3. Reconcile with zero changes emits no netlink commit at all.
	recorded = nil
	commits = 0
	require.NoError(t, b.Apply([]firewall.Table{zeFilter, zePRBlue}))
	assert.Equal(t, 0, commits)
	assert.Empty(t, recorded)

	// 4. Changing ze_filter updates only ze_filter and skips ze_pr_blue.
	recorded = nil
	zeFilterUpdated := filterTable("10.1.0.0/16")
	require.NoError(t, b.Apply([]firewall.Table{zeFilterUpdated, zePRBlue}))
	assert.Equal(t, []recordedTableOp{
		{msgType: nftMessageType(unix.NFT_MSG_DELTABLE), table: "ze_filter"},
		{msgType: nftMessageType(unix.NFT_MSG_NEWTABLE), table: "ze_filter"},
	}, recorded)

	// 5. Out-of-band deletion of ze_filter from kernel forces recreation even with identical config.
	k.names = slices.DeleteFunc(k.names, func(n string) bool { return n == "ze_filter" })
	recorded = nil
	require.NoError(t, b.Apply([]firewall.Table{zeFilterUpdated, zePRBlue}))
	assert.Equal(t, []recordedTableOp{
		{msgType: nftMessageType(unix.NFT_MSG_NEWTABLE), table: "ze_filter"},
	}, recorded)

	// 6. Unconfirmed batch clears appliedTables so subsequent Apply reconciles rather than skipping.
	k.answer = os.ErrDeadlineExceeded
	zeFilterThird := filterTable("10.2.0.0/16")
	err = b.Apply([]firewall.Table{zeFilterThird, zePRBlue})
	require.ErrorIs(t, err, firewall.ErrApplyUnconfirmed)
	assert.Empty(t, b.appliedTables)

	k.answer = nil
	recorded = nil
	require.NoError(t, b.Apply([]firewall.Table{zeFilterThird, zePRBlue}))
	assert.Contains(t, recorded, recordedTableOp{msgType: nftMessageType(unix.NFT_MSG_NEWTABLE), table: "ze_filter"})
}
