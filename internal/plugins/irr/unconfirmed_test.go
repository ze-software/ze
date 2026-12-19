// Design: docs/architecture/irr-owner.md -- a binding made while PeeringDB was silent, and what replaces it
package irr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
)

var errPeeringDBSilent = errors.New("peeringdb timeout")

// consumerNotices is the notice sink of a consumer enforcing asn: on each
// dataset notice it reads the stored binding, as ReadBinding's contract asks,
// and keeps what it read beside the notice.
type consumerNotices struct {
	t        *testing.T
	state    *fakeState
	asn      uint32
	notices  []store.DatasetNotice
	bindings []store.Binding
}

func (c *consumerNotices) EmitEvent(ctx context.Context, _, _, _, _, event string) (int, error) {
	c.t.Helper()
	notice, err := store.DecodeDatasetNotice(event)
	if err != nil {
		c.t.Fatalf("a consumer cannot read the notice %s: %v", event, err)
	}
	binding, err := store.ReadBinding(ctx, c.state, c.asn)
	if err != nil {
		c.t.Fatalf("a consumer told of %s reads no binding of %d: %v", notice.ASSet, c.asn, err)
	}
	c.notices = append(c.notices, notice)
	c.bindings = append(c.bindings, binding)
	return 1, nil
}

// doctorFindings answers the runtime doctor check as `ze show doctor` asks it.
func doctorFindings(t *testing.T, h *ownerHarness) []string {
	t.Helper()
	found, err := h.owner.answerDoctorCheck(datasetCheckName)
	if err != nil {
		t.Fatalf("doctor check: %v", err)
	}
	lines := make([]string, 0, len(found))
	for _, finding := range found {
		lines = append(lines, finding.Code+" | "+finding.Message+" | "+finding.Fix)
	}
	return lines
}

// VALIDATES: AC-7 and AC-8, owner side. With nothing bound, PeeringDB that
// names no set and PeeringDB that does not answer both bind and store AS65001;
// only the second binding is unconfirmed, and only it is a doctor finding,
// which a restarted owner reports again from the stored binding before it asks
// anybody.
// PREVENTS: a failed question that reads as "PeeringDB registers no set", and
// one that no operator sees after a restart.
// METHOD: boot one owner per answer over its own store; read the stored
// binding, the stored list and the doctor check; then load a second owner over
// the same store and read its doctor check before its first pass.
func TestUnconfirmedBindingIsReported(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pdbErr error
	}{
		{name: "PeeringDB names no set"},
		{name: "PeeringDB does not answer", pdbErr: errPeeringDBSilent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			silent := tc.pdbErr != nil
			state := newFakeState()
			h := newHarness(t, state, defaultOwnerConfig())
			h.resolver.pdbErr = tc.pdbErr
			h.resolver.answers["AS65001"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
			h.writeInterest(consumerBGP, store.Interest{ASNs: []uint32{65001}})
			h.boot()

			binding, ok := h.storedBinding(65001)
			if !ok || binding.ASSet != "AS65001" {
				t.Fatalf("stored binding %+v (%v), want AS65001", binding, ok)
			}
			if binding.Unconfirmed != silent {
				t.Errorf("stored binding unconfirmed %v, want %v", binding.Unconfirmed, silent)
			}
			if got := h.dataset("AS65001").IPv4(); !slices.Equal(got, prefixes("192.0.2.0/24")) {
				t.Errorf("stored list of AS65001 %v, want the prefixes registered to the AS", got)
			}

			restarted := newHarness(t, state, defaultOwnerConfig())
			restarted.owner.absorb(context.Background())
			restarted.owner.load(context.Background())
			restarted.owner.publishView()
			if len(restarted.resolver.asked) != 0 {
				t.Fatalf("loading asked PeeringDB %v, want nothing: the finding must come from the store", restarted.resolver.asked)
			}

			for _, owner := range []struct {
				name string
				h    *ownerHarness
			}{{"running", h}, {"restarted", restarted}} {
				lines := doctorFindings(t, owner.h)
				if !silent {
					if len(lines) != 0 {
						t.Errorf("%s owner: findings %v, want none: PeeringDB answered", owner.name, lines)
					}
					continue
				}
				if len(lines) != 1 {
					t.Errorf("%s owner: findings %v, want the one failed question", owner.name, lines)
					continue
				}
				for _, want := range []string{codeIRRRefreshOverdue, store.BindingKey(65001), "2026-11-15T10:00:00Z", "| update irr asn 65001"} {
					if !strings.Contains(lines[0], want) {
						t.Errorf("%s owner: finding %q lacks %q", owner.name, lines[0], want)
					}
				}
			}
		})
	}
}

// VALIDATES: AC-8, "a later answer replaces both". One minute after the failed
// question PeeringDB is asked again, with the default refresh interval and with
// 0; its answer clears the mark and the finding, and a consumer that reads the
// binding on the notice sees the confirmed one. An answer naming the literal
// set fetches nothing; one naming AS-ONE fetches AS-ONE alone.
// PREVENTS: an answer that changes no set being dropped because the set is the
// same, one that only a restart makes visible, and refresh-interval 0 leaving
// the binding unconfirmed for ever.
// METHOD: boot with PeeringDB silent, let it answer, move the clock one minute,
// run one pass, and read the binding a consumer finds at the last notice.
func TestLaterAnswerReplacesUnconfirmedBinding(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval time.Duration
		answer   string
		queries  []string
	}{
		{name: "same set", interval: time.Hour, answer: "AS65001"},
		{name: "same set, refresh-interval 0", interval: 0, answer: "AS65001"},
		{name: "another set", interval: time.Hour, answer: "AS-ONE", queries: []string{"AS-ONE"}},
		{name: "another set, refresh-interval 0", interval: 0, answer: "AS-ONE", queries: []string{"AS-ONE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := defaultOwnerConfig()
			cfg.refreshInterval = tc.interval
			state := newFakeState()
			h := newHarness(t, state, cfg)
			h.resolver.pdbErr = errPeeringDBSilent
			h.resolver.answers["AS65001"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
			h.resolver.answers["AS-ONE"] = fakeAnswer{ipv4: prefixes("198.51.100.0/24")}
			h.writeInterest(consumerBGP, store.Interest{ASNs: []uint32{65001}})
			h.boot()
			if binding, ok := h.storedBinding(65001); !ok || !binding.Unconfirmed {
				t.Fatalf("boot stored %+v (%v), want an unconfirmed binding: without it the test proves nothing", binding, ok)
			}

			consumer := &consumerNotices{t: t, state: state, asn: 65001}
			h.owner.notices = consumer
			h.resolver.pdbErr = nil
			h.resolver.sets[65001] = tc.answer
			h.resolver.asked, h.resolver.queries = nil, nil
			h.clock.at = h.clock.at.Add(retryInterval)
			h.pass()

			if !slices.Equal(h.resolver.asked, []uint32{65001}) {
				t.Fatalf("PeeringDB asked %v one minute later, want [65001]", h.resolver.asked)
			}
			if !slices.Equal(h.resolver.queries, tc.queries) {
				t.Errorf("IRR queried %v, want %v", h.resolver.queries, tc.queries)
			}
			if len(consumer.notices) == 0 {
				t.Fatal("the consumers were sent no notice, so none reads the binding again")
			}
			last := len(consumer.notices) - 1
			if got := consumer.bindings[last]; got.ASSet != tc.answer || got.Unconfirmed {
				t.Errorf("a consumer told by the last notice reads %+v, want %s confirmed", got, tc.answer)
			}
			if got := consumer.notices[last]; got.ASSet != tc.answer || got.Removed {
				t.Errorf("last notice %+v, want the stored set %s", got, tc.answer)
			}
			if lines := doctorFindings(t, h); len(lines) != 0 {
				t.Errorf("findings %v after PeeringDB answered, want none", lines)
			}
		})
	}
}

// VALIDATES: AC-9. PeeringDB that stops answering changes no binding: the set
// bound before is fetched when due and stays enforced, whether PeeringDB named
// it, never answered for it, or named it at a URL the config replaced since.
// PREVENTS: an outage, or an outage after a changed `system peeringdb url`,
// replacing the registered set by the AS number's own registration.
// METHOD: boot each kind of binding, silence PeeringDB, pass once, then pass at
// the set's due time with a new list; read the binding, the list and every IRR
// query.
func TestSilentPeeringDBKeepsBoundSet(t *testing.T) {
	for _, tc := range []struct {
		name       string
		bootSilent bool
		changeURL  bool
		want       string
	}{
		{name: "named by PeeringDB", want: "AS-X"},
		{name: "named at the previous URL", changeURL: true, want: "AS-X"},
		{name: "unconfirmed", bootSilent: true, want: "AS65001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, newFakeState(), defaultOwnerConfig())
			h.resolver.sets[65001] = "AS-X"
			if tc.bootSilent {
				h.resolver.pdbErr = errPeeringDBSilent
			}
			h.resolver.answers["AS-X"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
			h.resolver.answers["AS65001"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
			h.writeInterest(consumerBGP, store.Interest{ASNs: []uint32{65001}})
			h.boot()
			before, ok := h.storedBinding(65001)
			if !ok || before.ASSet != tc.want {
				t.Fatalf("boot bound %+v (%v), want %s", before, ok, tc.want)
			}

			h.resolver.pdbErr = errPeeringDBSilent
			if tc.changeURL {
				moved := defaultOwnerConfig()
				moved.peeringDBURL = "https://pdb.example.net"
				if err := h.owner.configure(moved); err != nil {
					t.Fatal(err)
				}
			}
			h.resolver.asked, h.resolver.queries = nil, nil
			h.pass()
			h.resolver.answers[tc.want] = fakeAnswer{ipv4: prefixes("203.0.113.0/24")}
			h.clock.at = h.clock.at.Add(time.Hour)
			h.pass()

			if len(h.resolver.asked) == 0 {
				t.Fatal("PeeringDB was asked nothing: without a failed question the test proves nothing")
			}
			if after, _ := h.storedBinding(65001); after != before {
				t.Errorf("binding %+v after the outage, want unchanged %+v", after, before)
			}
			if !slices.Equal(h.resolver.queries, []string{tc.want}) {
				t.Errorf("IRR queried %v, want [%s]", h.resolver.queries, tc.want)
			}
			if got := h.dataset(tc.want).IPv4(); !slices.Equal(got, prefixes("203.0.113.0/24")) {
				t.Errorf("stored list of %s %v, want the refreshed one", tc.want, got)
			}
		})
	}
}

// VALIDATES: while PeeringDB is silent, the AS numbers it never answered for
// cost one question a minute together, not one each; once it answers, the next
// minute confirms them all.
// PREVENTS: the worker held for one HTTP timeout per AS number every minute,
// which delays every IRR fetch and command, and a question asked on each pass.
// METHOD: boot three AS numbers with PeeringDB silent, then count the questions
// of a pass half a minute later, of two passes a minute apart, and of the pass
// after PeeringDB came back.
func TestSilentPeeringDBIsAskedOnceAMinute(t *testing.T) {
	asns := []uint32{65001, 65002, 65003}
	h := newHarness(t, newFakeState(), defaultOwnerConfig())
	h.resolver.pdbErr = errPeeringDBSilent
	for _, asn := range asns {
		h.resolver.answers[literalASSet(asn)] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
	}
	h.writeInterest(consumerBGP, store.Interest{ASNs: asns})
	h.boot()
	if len(h.resolver.asked) != len(asns) {
		t.Fatalf("boot asked %v, want each AS number once", h.resolver.asked)
	}

	for _, step := range []struct {
		name    string
		after   time.Duration
		answers bool
		want    int
	}{
		{name: "half a minute later", after: retryInterval / 2, want: 0},
		{name: "a minute after boot", after: retryInterval / 2, want: 1},
		{name: "the minute after", after: retryInterval, want: 1},
		{name: "PeeringDB is back", after: retryInterval, answers: true, want: len(asns)},
	} {
		if step.answers {
			h.resolver.pdbErr = nil
		}
		h.resolver.asked = nil
		h.clock.at = h.clock.at.Add(step.after)
		h.pass()
		if len(h.resolver.asked) != step.want {
			t.Fatalf("%s: PeeringDB asked %v, want %d questions", step.name, h.resolver.asked, step.want)
		}
	}
	for _, asn := range asns {
		if binding, ok := h.storedBinding(asn); !ok || binding.Unconfirmed {
			t.Errorf("binding of %d %+v (%v) after PeeringDB answered, want it confirmed", asn, binding, ok)
		}
	}
}

// VALIDATES: an AS number bound to a set that is stored already and not due is
// announced at once, with no fetch, and the consumer told reads that binding.
// PREVENTS: a second session, of another AS that PeeringDB maps to the same
// set, rejecting every route until that set's next refresh, or for ever with
// refresh-interval 0.
// METHOD: store AS-X for AS 65001, add AS 65002 to the interest, name AS-X for
// it, run one pass, and read what a consumer of AS 65002 finds at the notice.
func TestBindingToStoredSetIsAnnounced(t *testing.T) {
	state := newFakeState()
	h := newHarness(t, state, defaultOwnerConfig())
	h.resolver.sets[65001], h.resolver.sets[65002] = "AS-X", "AS-X"
	h.resolver.answers["AS-X"] = fakeAnswer{ipv4: prefixes("192.0.2.0/24")}
	h.writeInterest(consumerBGP, store.Interest{ASNs: []uint32{65001}})
	h.boot()
	pointer, ok := h.pointer("AS-X")
	if !ok {
		t.Fatal("boot stored no AS-X: without it the test proves nothing")
	}

	consumer := &consumerNotices{t: t, state: state, asn: 65002}
	h.owner.notices = consumer
	h.resolver.queries = nil
	h.writeInterest(consumerBGP, store.Interest{ASNs: []uint32{65001, 65002}})
	h.owner.interestChanged()
	h.pass()

	if len(h.resolver.queries) != 0 {
		t.Fatalf("IRR queried %v, want nothing: AS-X is stored and not due", h.resolver.queries)
	}
	if len(consumer.notices) != 1 {
		t.Fatalf("notices %+v, want the one that announces the binding", consumer.notices)
	}
	if consumer.bindings[0].ASSet != "AS-X" {
		t.Errorf("a consumer reads binding %+v at the notice, want AS-X", consumer.bindings[0])
	}
	notice := consumer.notices[0]
	if notice.ASSet != "AS-X" || notice.Digest != pointer.Digest || notice.Removed {
		t.Errorf("notice %+v, want the stored AS-X with digest %s", notice, pointer.Digest)
	}
	if notice.Generation != pointer.Generation+1 {
		t.Errorf("notice generation %d, want %d, the next one, so no consumer reads a gap", notice.Generation, pointer.Generation+1)
	}
}
