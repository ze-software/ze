package testdeployment

import (
	"strings"
	"testing"
)

// vppFIBTableMainOutput is `show ip fib table 7 10.31.0.0/24` in the format of
// vppFIBECMPOutput, for one recursive path looked up in the FIB of index 1.
const vppFIBTableMainOutput = `ipv4-VRF:7, fib_index:1, flow hash:[src dst sport dport proto flowlabel ] epoch:0 flags:none locks:[CLI:1, ze-fib-vpp:1, ]
10.31.0.0/24 fib:1 index:24 locks:2
  ze-fib-vpp refs:1 src-flags:added,contributing,active,
    path-list:[32] locks:2 flags:shared, uPRF-list:27 len:1 itfs:[2, ]
      path:[40] pl-index:32 ip4 weight=1 pref=0 recursive:  oper-flags:resolved,
        via 10.31.98.1 in fib:1 via-fib:20 via-dpo:[dpo-load-balance:20]
 forwarding:   unicast-ip4-chain
  [@0]: dpo-load-balance: [proto:ip4 index:26 buckets:1 uRPF:27 to:[0:0]]
    [0] [@5]: ipv4 via 10.31.98.1 loop1: mtu:9000 next:3 flags:[]
`

// vppFIBTableFallbackOutput is the same query while the table does not hold the
// prefix: VPP answers the longest match, which is the default route.
const vppFIBTableFallbackOutput = `ipv4-VRF:7, fib_index:1, flow hash:[src dst sport dport proto flowlabel ] epoch:0 flags:none locks:[CLI:1, ]
0.0.0.0/0 fib:1 index:7 locks:2
  default-route refs:1 entry-flags:drop, src-flags:added,contributing,active,
    path-list:[0] locks:2 flags:drop, uPRF-list:0 len:0 itfs:[]
      path:[0] pl-index:0 ip4 weight=1 pref=0 special:  cfg-flags:drop,
        [@0]: dpo-drop ip4
 forwarding:   unicast-ip4-chain
  [@0]: dpo-load-balance: [proto:ip4 index:7 buckets:1 uRPF:0 to:[0:0]]
    [0] [@0]: dpo-drop ip4
`

// TestVPPFIBTableIndexReadsOnlyTheNamedTable validates the header that every
// answer of the fib-vrf-table scenario is judged by.
//
// VALIDATES: the index comes from the header of the table that was asked for,
// with LF and CRLF line ends.
// PREVENTS: an answer about another table, or an empty one, being read as an
// answer about this table.
// MUTATION: remove the `name != want` test of vppFIBTableIndex and the "other
// table" case turns red.
func TestVPPFIBTableIndexReadsOnlyTheNamedTable(t *testing.T) {
	for _, tt := range []struct {
		name   string
		output string
		table  int
		want   string
		ok     bool
	}{
		{name: "named table", output: vppFIBTableMainOutput, table: 7, want: "1", ok: true},
		{name: "CRLF", output: strings.ReplaceAll(vppFIBTableMainOutput, "\n", "\r\n"), table: 7, want: "1", ok: true},
		{name: "other table", output: vppFIBTableMainOutput, table: 1001},
		{name: "a number it starts with", output: strings.Replace(vppFIBTableMainOutput, "VRF:7,", "VRF:70,", 1), table: 7},
		{name: "a second table", output: vppFIBTableMainOutput + vppFIBDefaultFallbackOutput, table: 7},
		{name: "no output", output: "", table: 7},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := vppFIBTableIndex(tt.output, tt.table)
			if ok != tt.ok {
				t.Fatalf("vppFIBTableIndex answered ok=%v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Fatalf("vppFIBTableIndex = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestVPPFIBTableHoldsNamesTableHopAndLookup validates the check behind
// main-table-installed, instance-table-installed and next-hop-table.
//
// VALIDATES: a route counts only in the table asked for, through the named next
// hop, looked up in the named FIB, under the source ze-fib-vpp.
// PREVENTS: a route in the wrong table, or one whose next hop VPP looks up in
// the wrong table, passing the scenario.
// MUTATION: make vppFIBTableHolds return true in place of its last
// strings.Contains and the "lookup in another table" case turns red.
func TestVPPFIBTableHoldsNamesTableHopAndLookup(t *testing.T) {
	for _, tt := range []struct {
		name   string
		output string
		table  int
		prefix string
		hop    string
		lookup string
		want   bool
	}{
		{name: "installed", output: vppFIBTableMainOutput, table: 7, prefix: VPPTablesPrefix, hop: VPPTablesMainNextHop, lookup: "1", want: true},
		{name: "other table", output: vppFIBTableMainOutput, table: 1001, prefix: VPPTablesPrefix, hop: VPPTablesMainNextHop, lookup: "1"},
		{name: "other prefix", output: vppFIBTableMainOutput, table: 7, prefix: VPPTablesCrossedPrefix, hop: VPPTablesMainNextHop, lookup: "1"},
		{name: "other next hop", output: vppFIBTableMainOutput, table: 7, prefix: VPPTablesPrefix, hop: VPPTablesInstanceNextHop, lookup: "1"},
		{name: "lookup in another table", output: vppFIBTableMainOutput, table: 7, prefix: VPPTablesPrefix, hop: VPPTablesMainNextHop, lookup: "2"},
		{name: "lookup index it starts with", output: strings.Replace(vppFIBTableMainOutput, "in fib:1 ", "in fib:12 ", 1), table: 7, prefix: VPPTablesPrefix, hop: VPPTablesMainNextHop, lookup: "1"},
		{name: "another source", output: strings.Replace(vppFIBTableMainOutput, "  ze-fib-vpp refs:1", "  API refs:1", 1), table: 7, prefix: VPPTablesPrefix, hop: VPPTablesMainNextHop, lookup: "1"},
		{name: "not installed", output: vppFIBTableFallbackOutput, table: 7, prefix: VPPTablesPrefix, hop: VPPTablesMainNextHop, lookup: "1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := vppFIBTableHolds(tt.output, tt.table, tt.prefix, tt.hop, tt.lookup); got != tt.want {
				t.Fatalf("vppFIBTableHolds = %v, want %v for:\n%s", got, tt.want, tt.output)
			}
		})
	}
}

// TestVPPFIBTableLacksNeedsAnAnswerAboutTheTable validates the check behind
// not-in-table-0, instance-table-withdrawn and withdrawn.
//
// VALIDATES: the prefix is absent only when VPP answered for that table and the
// entry it printed is another prefix.
// PREVENTS: an empty answer, or one about another table, proving an absence, and
// an entry of another source counting as absent.
// MUTATION: remove the vppFIBTableIndex guard of vppFIBTableLacks and the "no
// output" case turns red.
func TestVPPFIBTableLacksNeedsAnAnswerAboutTheTable(t *testing.T) {
	for _, tt := range []struct {
		name   string
		output string
		table  int
		want   bool
	}{
		{name: "longest match is the default route", output: vppFIBTableFallbackOutput, table: 7, want: true},
		{name: "table 0", output: vppFIBDefaultFallbackOutput, table: 0, want: true},
		{name: "installed", output: vppFIBTableMainOutput, table: 7},
		{name: "another source", output: strings.Replace(vppFIBTableMainOutput, "  ze-fib-vpp refs:1", "  API refs:1", 1), table: 7},
		{name: "other table", output: vppFIBTableFallbackOutput, table: 1001},
		{name: "no output", output: "", table: 7},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := vppFIBTableLacks(tt.output, tt.table, VPPTablesPrefix); got != tt.want {
				t.Fatalf("vppFIBTableLacks = %v, want %v for:\n%s", got, tt.want, tt.output)
			}
		})
	}
}

// TestVPPFIBTableConfigNamesTheTableAndThePlugin validates the configuration the
// daemon of fib-vrf-table runs.
//
// VALIDATES: the main table is VPP table 7, the interfaces run on VPP, and the
// plugin gets its seven arguments in the order the fixture reads them.
// PREVENTS: a run on the default table 0, which would prove nothing about
// `fib vpp table-id`, and a plugin that installs other routes than the checks
// read.
// MUTATION: write `vpp { }` in place of the table-id in vppFIBTableConfig and
// the `table-id 7;` needle is missing.
func TestVPPFIBTableConfigNamesTheTableAndThePlugin(t *testing.T) {
	config := vppFIBTableConfig("/src/le")
	for _, needle := range []string{
		"fib {\n    vpp { table-id 7; }\n}",
		"interface {\n    backend vpp;\n}",
		"cd /run/ze/fib-vrf-table-steps && exec /src/le test fixture vpp/real-vpp-route-tables" +
			" 1001 10.31.0.0/24 10.31.98.1 10.31.99.1 10.31.1.0/24" +
			" /run/ze/fib-vrf-table-steps/withdraw /run/ze/fib-vrf-table-steps/clear\"",
	} {
		if !strings.Contains(config, needle) {
			t.Fatalf("fib-vrf-table config is missing %q:\n%s", needle, config)
		}
	}
}
