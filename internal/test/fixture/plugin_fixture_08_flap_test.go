package fixture

import "testing"

// flapMetricsSample08 is a part of one scrape, shaped as the daemon exposes it
// during a config commit. ze_interface_events_total holds every result of every
// interface. What arrived while the worker waited with a carrier resync is about
// no interface, so Ze counts it for itself.
const flapMetricsSample08 = `# HELP ze_daemon_events_total Count of events of Ze itself, for each subject (about).
# TYPE ze_daemon_events_total counter
ze_daemon_events_total{about="link-resync",result="queued-while-blocked"} 5
ze_daemon_events_total{about="link-resync",result="worker-waited"} 11
# HELP ze_interface_events_total Count of events of each interface, for each subject (about).
# TYPE ze_interface_events_total counter
ze_interface_events_total{about="link",interface="zeflapd0",result="coalesced"} 0
ze_interface_events_total{about="link",interface="zeflapd0",result="queued-while-blocked"} 3
ze_interface_events_total{about="link",interface="zeflapv0",result="coalesced"} 97
ze_interface_events_total{about="link",interface="zeflapv0",result="queued-while-blocked"} 0
ze_interface_events_total{about="link",interface="zeflapv0",result="route-metric-repaired"} 2
ze_interface_events_total{about="link",interface="zeflapv1",result="queued-while-blocked"} 4
ze_interface_events_total{about="pppoe-client",interface="uplink",result="renegotiated"} 23
`

// VALIDATES: totalCounter08 sums every series of a counter that has the labels,
// and blockedEvents08 adds the carrier resync to them, which is what makes the
// flap test able to see that the worker waited.
//
// PREVENTS: the regression these functions were written for. The fixture used to
// read the waits of the worker for zeflapv0 alone, and that series stays at zero
// through a real overlap: during a commit the worker blocks on the carrier
// resync, which is about no interface, and the burst coalesces behind it and
// finds the lock free. Reading the one interface reported "0 of 3 wanted rounds
// overlapped a commit" four times on a daemon that was holding the lock exactly
// as the test intended.
//
// MUTATION: return 0 for the resyncs in blockedEvents08, and it answers 7.
func TestTotalCounter08SumsEverySeriesOfACounter(t *testing.T) {
	// Three series, two of them non-zero and NEITHER of them that of the
	// flapping interface. The values differ so that a reader summing only the
	// first series answers 3 and fails here: a sample whose later series were
	// zero would pass against that mutant and prove nothing.
	if got := totalCounter08(flapMetricsSample08, flapEvents08, flapAboutLink08, flapQueued08); got != 7 {
		t.Errorf("totalCounter08 over every series = %v, want 7", got)
	}
	// The reader of one interface is what the fixture used to use, kept here as
	// the contrast: over the same scrape it answers zero, which is the blindness.
	if got := namedCounter08(flapMetricsSample08, flapEvents08, flapDevice08, flapQueued08); got != 0 {
		t.Errorf("namedCounter08 for %s = %v, want 0: the sample pins the blind case", flapDevice08, got)
	}
	got, err := blockedEvents08(flapMetricsSample08)
	if err != nil {
		t.Fatalf("blockedEvents08: %v", err)
	}
	if got != 12 {
		t.Errorf("blockedEvents08 = %v, want 12: the 7 of the interfaces and the 5 of the resync", got)
	}
}

// VALIDATES: totalCounter08 selects by metric name and reads an unlabelled
// series, so a counter that gains or loses a label does not silently read zero.
func TestTotalCounter08SelectsTheMetricAndReadsBareSeries(t *testing.T) {
	if got := totalCounter08(flapMetricsSample08, flapEvents08, flapCoalesced08); got != 97 {
		t.Errorf("totalCounter08 over the coalesced events = %v, want 97", got)
	}
	if got := totalCounter08(flapMetricsSample08, "ze_interface_absent_total"); got != 0 {
		t.Errorf("totalCounter08 over an absent counter = %v, want 0", got)
	}
	const bare = "ze_interface_events_total 7\n"
	if got := totalCounter08(bare, flapEvents08); got != 7 {
		t.Errorf("totalCounter08 over a series with no labels = %v, want 7", got)
	}
	// A different counter whose name merely starts the same must not be summed
	// in. This one is caught by the mandatory space after the labels, not by an
	// anchor, so it does NOT test the anchors and the two cases below do.
	const sibling = "ze_interface_events_total_extra{interface=\"x\"} 5\n"
	if got := totalCounter08(sibling, flapEvents08); got != 0 {
		t.Errorf("totalCounter08 matched a longer metric name, got %v, want 0", got)
	}
	// The leading anchor. A metric whose name ENDS with the target is a
	// different series and must not be summed in. Dropping `^` from the pattern
	// makes this read 5, and nothing else in either test notices.
	const prefixed = "ze_vpp_ze_interface_events_total{interface=\"x\"} 5\n"
	if got := totalCounter08(prefixed, flapEvents08); got != 0 {
		t.Errorf("totalCounter08 matched a metric ending in the target name, got %v, want 0", got)
	}
	// The trailing anchor. Prometheus may append a millisecond timestamp after
	// the value; the value must not be read out of a line whose shape the
	// pattern does not fully describe. Dropping `$` makes this read 5.
	const timestamped = "ze_interface_events_total{interface=\"x\"} 5 1700000000000\n"
	if got := totalCounter08(timestamped, flapEvents08); got != 0 {
		t.Errorf("totalCounter08 read a value off a timestamped series, got %v, want 0", got)
	}
}

// VALIDATES: oneCounter08 answers one series of a name that holds several
// subjects, interfaces and results, and refuses labels that select none or many.
//
// PREVENTS: a reader that adds up a name, which would take the coalesced events
// for repairs; and the check that the resync repaired nothing passing on a label
// that no series has, as a renamed result would leave it.
//
// MUTATION: make the test for a label in counterValues08 answer that each series
// has it. Every read here then finds seven series.
func TestOneCounter08SelectsByLabelsOrRefuses(t *testing.T) {
	device := `interface="` + flapDevice08 + `"`
	for result, want := range map[string]float64{flapCoalesced08: 97, flapQueued08: 0, flapRepaired08: 2} {
		got, err := oneCounter08(flapMetricsSample08, flapEvents08, flapAboutLink08, device, result)
		if err != nil {
			t.Errorf("%s: %v", result, err)
			continue
		}
		if got != want {
			t.Errorf("%s = %v, want %v", result, got, want)
		}
	}
	refused := map[string][]string{
		"no such result":    {flapAboutLink08, device, `result="repaired"`},
		"no such interface": {flapAboutLink08, `interface="zeflap"`, flapCoalesced08},
		"several results":   {flapAboutLink08, device},
	}
	for name, labels := range refused {
		if value, err := oneCounter08(flapMetricsSample08, flapEvents08, labels...); err == nil {
			t.Errorf("%s: oneCounter08 = %v with no error, want a refusal", name, value)
		}
	}
	const noResync = `ze_interface_events_total{about="link",interface="zeflapv0",result="queued-while-blocked"} 1` + "\n"
	if value, err := blockedEvents08(noResync); err == nil {
		t.Errorf("blockedEvents08 without the resync of Ze itself = %v with no error, want a refusal", value)
	}
}

// flapNetlinkTable08 is /proc/net/netlink as a 6.x kernel prints it, with two
// sockets that dropped notifications and one that did not.
const flapNetlinkTable08 = `sk               Eth Pid        Groups   Rmem     Wmem     Dump  Locks    Drops    Inode
0000000000000000 0   1          00000550 0        0        0     2        0        12345
0000000000000000 0   4242       00000001 0        0        0     2        1054     12346
0000000000000000 0   4243       00000001 0        0        0     2        207      12347
`

// VALIDATES: sumNetlinkDrops08 sums the Drops column over every socket, and
// refuses a table it cannot read rather than answering a number.
//
// PREVENTS: the vacuous zero-drops assertion. The reader used to return -1 for
// a table with no Drops column and to skip a row it could not parse; the
// fixture subtracts a baseline read the same way, so the run saw zero drops
// whatever the kernel had discarded.
func TestSumNetlinkDrops08ReadsTheDropsColumnOrRefuses(t *testing.T) {
	got, err := sumNetlinkDrops08(flapNetlinkTable08)
	if err != nil {
		t.Fatalf("sumNetlinkDrops08 over a well-formed table: %v", err)
	}
	if got != 1261 {
		t.Errorf("sumNetlinkDrops08 = %d, want 1261 (0 + 1054 + 207)", got)
	}
	refused := map[string]string{
		"no Drops column": "sk Eth Pid Groups Rmem Wmem Dump Locks Inode\n0 0 1 550 0 0 0 2 12345\n",
		"short row":       "sk Eth Pid Groups Rmem Wmem Dump Locks Drops Inode\n0 0 1 550 0 0 0 2\n",
		"non-numeric":     "sk Eth Pid Groups Rmem Wmem Dump Locks Drops Inode\n0 0 1 550 0 0 0 2 x 12345\n",
		"empty file":      "",
	}
	for name, table := range refused {
		if value, err := sumNetlinkDrops08(table); err == nil {
			t.Errorf("%s: sumNetlinkDrops08 = %d with no error, want a refusal", name, value)
		}
	}
}
