// Design: docs/architecture/irr-owner.md -- the warnings of a refresh that kept the old list or the old AS-SET
package irr

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
)

// staleLines answers the doctor-irr-list-stale lines of the runtime check.
func staleLines(t *testing.T, h *ownerHarness) []string {
	t.Helper()
	var lines []string
	for _, line := range doctorFindings(t, h) {
		if strings.HasPrefix(line, codeIRRListStale+" | ") {
			lines = append(lines, line)
		}
	}
	return lines
}

// requireStale requires one stale finding, naming AS-TEST, since when it is
// stale, and the refresh of AS-TEST as its fix.
func requireStale(t *testing.T, h *ownerHarness, since time.Time) {
	t.Helper()
	const asSet = "AS-TEST"
	lines := staleLines(t, h)
	if len(lines) != 1 {
		t.Fatalf("stale findings %v, want one for %s", lines, asSet)
	}
	for _, want := range []string{
		"irr: " + asSet + " ",
		" since " + since.UTC().Format(time.RFC3339) + " ",
		" | update irr as-set " + asSet,
	} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("stale finding %q, want it to hold %q", lines[0], want)
		}
	}
}

// requireNotStale requires no stale finding.
func requireNotStale(t *testing.T, h *ownerHarness, when string) {
	t.Helper()
	if lines := staleLines(t, h); len(lines) != 0 {
		t.Fatalf("stale findings %v %s, want none", lines, when)
	}
}

// bootBGPSet boots h with AS-TEST stored and referenced by BGP alone.
func bootBGPSet(t *testing.T, h *ownerHarness) {
	t.Helper()
	h.resolver.answers["AS-TEST"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
	h.writeInterest(consumerBGP, store.Interest{ASSets: []string{"AS-TEST"}})
	h.boot()
	if _, stored := h.pointer("AS-TEST"); !stored {
		t.Fatal("boot stored no AS-TEST: without it the test proves nothing")
	}
}

// refreshDue moves the clock one refresh interval and runs the pass that
// fetches what is due.
func refreshDue(h *ownerHarness) {
	h.clock.at = h.clock.at.Add(time.Hour)
	h.pass()
	h.owner.publishView()
}

// VALIDATES: spec-bgp-peer-waits-for-filter-data AC-13. A due refresh that
// answers no prefix, for a list BGP alone uses, is a doctor-irr-list-stale
// finding naming the AS-SET and since when the list is stale; a second empty
// answer keeps that time, a restart reports it again, and an answer with
// prefixes clears it.
// PREVENTS: a BGP session filtered by a list nobody confirms with only the
// `show irr` status to say so, since firewall-irr reports its own rules alone.
// METHOD: store AS-TEST, answer nothing at two due times, load a second owner
// over the store before it asks anybody, then answer prefixes at a third.
func TestIRRStaleFindingRaisedAndCleared(t *testing.T) {
	state := newFakeState()
	h := newHarness(t, state, defaultOwnerConfig())
	bootBGPSet(t, h)
	h.owner.publishView()
	requireNotStale(t, h, "after a good answer")

	h.resolver.answers["AS-TEST"] = fakeAnswer{}
	refreshDue(h)
	since := h.clock.at
	requireStale(t, h, since)
	if got := h.dataset("AS-TEST").IPv4(); len(got) != 1 {
		t.Fatalf("the empty answer left %v stored, want the list kept", got)
	}

	refreshDue(h)
	requireStale(t, h, since)

	restarted := newHarness(t, state, defaultOwnerConfig())
	restarted.clock.at = h.clock.at
	restarted.boot()
	restarted.owner.publishView()
	if len(restarted.resolver.queries) != 0 {
		t.Fatalf("the restart fetched %v, want nothing: the finding must come from the store", restarted.resolver.queries)
	}
	requireStale(t, restarted, since)

	h.resolver.answers["AS-TEST"] = fakeAnswer{ipv4: prefixes("198.51.100.0/24")}
	refreshDue(h)
	requireNotStale(t, h, "after a later good answer")
}

// VALIDATES: AC-13 beside AC-12. A stale list whose next refresh is not
// answered at all reports both findings, the stale one with its first time.
// PREVENTS: the overdue finding of the same AS-SET hiding since when the list
// is stale.
// METHOD: answer nothing at one due time, refuse the connection at the next,
// read the doctor check.
func TestStaleFindingBesideOverdue(t *testing.T) {
	h := newHarness(t, newFakeState(), defaultOwnerConfig())
	bootBGPSet(t, h)
	h.resolver.answers["AS-TEST"] = fakeAnswer{}
	refreshDue(h)
	since := h.clock.at

	h.resolver.answers["AS-TEST"] = fakeAnswer{err: errors.New("connection refused")}
	refreshDue(h)
	requireStale(t, h, since)
	if !hasFinding(h, codeIRRRefreshOverdue, "update irr as-set AS-TEST") {
		t.Errorf("findings %+v, want %s as well", h.owner.findings(), codeIRRRefreshOverdue)
	}
}

// VALIDATES: AC-13 for the consumers only. A stale list no consumer names any
// more is not a finding, though its copy stays stored.
// PREVENTS: a WARN nothing can clear, on a list nobody enforces or refreshes.
// METHOD: make AS-TEST stale, then point BGP at AS-OTHER and run a pass.
func TestStaleFindingNeedsAConsumer(t *testing.T) {
	h := newHarness(t, newFakeState(), defaultOwnerConfig())
	bootBGPSet(t, h)
	h.resolver.answers["AS-TEST"] = fakeAnswer{}
	h.resolver.answers["AS-OTHER"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
	refreshDue(h)
	requireStale(t, h, h.clock.at)

	h.writeInterest(consumerBGP, store.Interest{ASSets: []string{"AS-OTHER"}})
	h.owner.interestChanged()
	h.pass()
	h.owner.publishView()
	if _, stored := h.pointer("AS-TEST"); !stored {
		t.Fatal("AS-TEST is no longer stored: without it the test proves nothing")
	}
	requireNotStale(t, h, "once no consumer names AS-TEST")
}

// VALIDATES: AC-13 after `system irr server` changes. A new server that
// answers no prefix leaves the old server's list enforced, and that list is
// reported and shown stale; changing back to a server that confirmed it does
// not report it.
// PREVENTS: a mistyped or empty mirror leaving BGP on the old list with
// `show irr` saying `stored` and `ze doctor` saying nothing.
// METHOD: store AS-TEST from the default server, change to rr.ntt.net, whose
// answer is empty, run a pass, then change back and run another.
func TestStaleFindingAfterServerChange(t *testing.T) {
	h, ipv6, _ := newFamilyHarness(t, newFakeState())
	bootBothFamilies(t, h, ipv6)

	other := defaultOwnerConfig()
	other.server = "rr.ntt.net"
	clear(ipv6)
	h.resolver.answers["AS-TEST"] = fakeAnswer{}
	if err := h.owner.configure(other); err != nil {
		t.Fatal(err)
	}
	h.pass()
	h.owner.publishView()
	if pointer, _ := h.pointer("AS-TEST"); pointer.Server != "whois.radb.net" {
		t.Fatalf("pointer names %q after an empty answer, want whois.radb.net", pointer.Server)
	}
	requireStale(t, h, h.clock.at)
	row := h.owner.rowOf("AS-TEST", h.clock.at, nil)
	if row.Status != rowStale {
		t.Errorf("show irr status %q, want %q", row.Status, rowStale)
	}

	if err := h.owner.configure(defaultOwnerConfig()); err != nil {
		t.Fatal(err)
	}
	h.pass()
	h.owner.publishView()
	requireNotStale(t, h, "back on the server that confirmed the list")
}

// VALIDATES: spec-bgp-peer-waits-for-filter-data AC-14. A due PeeringDB
// question that fails keeps the AS-SET chosen before, warns in the doctor
// check, and counts discovery-failed once, apart from the list's own fetch.
// PREVENTS: a PeeringDB outage no Prometheus alert can see, and one counted as
// an IRR server error.
// METHOD: bind AS65001 to AS-X, make PeeringDB fail at the next due time while
// the IRR server answers, and read the counters, the binding and the doctor.
func TestIRRDiscoveryFailedCounted(t *testing.T) {
	reg := useCountingMetrics(t)
	h := newHarness(t, newFakeState(), defaultOwnerConfig())
	h.resolver.sets[65001] = "AS-X"
	h.resolver.answers["AS-X"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
	h.writeInterest(consumerBGP, store.Interest{ASNs: []uint32{65001}})
	h.boot()
	if got := reg.outcome("discovery-failed"); got != 0 {
		t.Fatalf("discovery-failed = %d after PeeringDB answered, want 0", got)
	}

	h.resolver.pdbErr = errPeeringDBSilent
	refreshDue(h)

	if got := reg.outcome("discovery-failed"); got != 1 {
		t.Errorf("discovery-failed = %d after one failed question, want 1", got)
	}
	if got := reg.outcome(outcomeError); got != 0 {
		t.Errorf("error = %d, want 0: the IRR server answered", got)
	}
	if got := reg.outcome(outcomeStored); got != 2 {
		t.Errorf("stored = %d, want 2: the list is refreshed though PeeringDB failed", got)
	}
	if binding, ok := h.storedBinding(65001); !ok || binding.ASSet != "AS-X" {
		t.Errorf("stored binding %+v (%v), want AS-X kept", binding, ok)
	}
	if !hasFinding(h, codeIRRRefreshOverdue, "update irr asn 65001") {
		t.Errorf("findings %+v, want %s for AS65001", h.owner.findings(), codeIRRRefreshOverdue)
	}
}
