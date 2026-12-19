package ribevents

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayScript answers RelayReplay's reads from a fixed list of
// (status, page) pairs, recording each call's arguments.
type replayScript struct {
	answers []struct {
		status string
		page   string
	}
	calls [][]string
}

func (s *replayScript) dispatch(_ context.Context, command string, args ...string) (string, json.RawMessage, error) {
	if command != ReplayRoutesCommand {
		return "", nil, errors.New("unexpected command " + command)
	}
	s.calls = append(s.calls, slices.Clone(args))
	if len(s.calls) > len(s.answers) {
		return "", nil, errors.New("read past the scripted pages")
	}
	answer := s.answers[len(s.calls)-1]
	return answer.status, json.RawMessage(answer.page), nil
}

func script(pairs ...string) *replayScript {
	s := &replayScript{}
	for i := 0; i+1 < len(pairs); i += 2 {
		s.answers = append(s.answers, struct {
			status string
			page   string
		}{pairs[i], pairs[i+1]})
	}
	return s
}

const oneRoute = `{"source-peer":"10.0.0.9","family":"ipv4/unicast","nlri-hex":"180a0000"}`

// TestRelayReplayRelaysEveryPageThroughTheCaller covers the owner's loop.
//
// Method: script a two-page walk with a cut, and a relay that records pages.
//
// VALIDATES: each page is relayed through the caller's relay before the next is
// read, the cursor resumes from the page's last-index, the cut rides on every
// read, and the progress sums the pages.
// PREVENTS: a page left unrelayed, or a resume that re-reads the same page.
func TestRelayReplayRelaysEveryPageThroughTheCaller(t *testing.T) {
	s := script(
		"done", `{"routes":[`+oneRoute+`,`+oneRoute+`],"last-index":4,"more":true}`,
		"done", `{"routes":[`+oneRoute+`],"last-index":9,"more":false,"ingested-msg-id":12}`,
	)
	var pages []int
	relay := func(_ context.Context, destination string, routes []rpc.StoredRoute) error {
		if destination != "192.0.2.2" {
			t.Errorf("relayed to %q, want 192.0.2.2", destination)
		}
		pages = append(pages, len(routes))
		return nil
	}
	progress, err := RelayReplay(t.Context(), s.dispatch, relay, "192.0.2.2", 0, "7")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pages, []int{2, 1}) {
		t.Fatalf("relayed pages %v, want [2 1]", pages)
	}
	want := [][]string{{"192.0.2.2", "0", "7"}, {"192.0.2.2", "4", "7"}}
	if !slices.EqualFunc(s.calls, want, slices.Equal[[]string]) {
		t.Fatalf("reads %v, want %v", s.calls, want)
	}
	if progress.Replayed != 3 || progress.LastIndex != 9 {
		t.Fatalf("progress %+v, want 3 routes ending at 9", progress)
	}
	if progress.IngestedMsgID == nil || *progress.IngestedMsgID != 12 {
		t.Fatalf("ingested %v, want 12 from the last page", progress.IngestedMsgID)
	}
}

// TestRelayReplayStopsOnFailure covers every way the loop must end early.
//
// VALIDATES: a relay refusal, a non-done status, an undecodable page and a page
// that claims more without advancing each end the walk with an error, and no
// page after the failure is read.
// PREVENTS: a refused relay being read as a delivered replay, and an endless
// loop on a store that does not advance.
func TestRelayReplayStopsOnFailure(t *testing.T) {
	refused := errors.New("send refused")
	for _, tt := range []struct {
		name     string
		s        *replayScript
		relayErr error
		reads    int
		want     error
	}{
		{name: "relay refused", s: script("done", `{"routes":[`+oneRoute+`],"last-index":3,"more":true}`,
			"done", `{"routes":[],"more":false}`), relayErr: refused, reads: 1, want: refused},
		{name: "status error", s: script("error", `{}`), reads: 1},
		{name: "undecodable", s: script("done", `not json`), reads: 1},
		{name: "stalled cursor", s: script("done", `{"routes":[`+oneRoute+`],"last-index":5,"more":true}`,
			"done", `{"routes":[`+oneRoute+`],"last-index":5,"more":true}`), reads: 2, want: errReplayPageStalled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			relay := func(context.Context, string, []rpc.StoredRoute) error { return tt.relayErr }
			_, err := RelayReplay(t.Context(), tt.s.dispatch, relay, "192.0.2.2", 0, "")
			if err == nil {
				t.Fatal("the walk must fail")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("error %v, want %v", err, tt.want)
			}
			if len(tt.s.calls) != tt.reads {
				t.Fatalf("read %d pages, want %d", len(tt.s.calls), tt.reads)
			}
		})
	}
}

// TestRelayReplayPathRelaysTheAnsweredPath pins the revalidation half of the
// owner relay: the store answers one path's state and the CALLER relays it.
//
// VALIDATES: an answered route is relayed to the destination through the
// caller's relay, live (not marked initial); an empty answer (destination is
// the source) relays nothing; a refused or undecodable answer is an error and
// relays nothing.
// PREVENTS: a revalidated path that reaches the destination only when the
// store, which holds no send grant, relays it.
func TestRelayReplayPathRelaysTheAnsweredPath(t *testing.T) {
	const route = `{"source-peer":"192.0.2.1","family":"ipv4/unicast","nlri-hex":"18cb0071","withdraw":true}`
	cases := []struct {
		name, status, page string
		want               int
		wantErr            bool
	}{
		{name: "one path", status: "done", page: `{"routes":[` + route + `],"last-index":0,"more":false}`, want: 1},
		{name: "destination is the source", status: "done", page: `{"routes":[],"last-index":0,"more":false}`},
		{name: "refused", status: "error", page: `{}`, wantErr: true},
		{name: "undecodable", status: "done", page: `[`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotArgs []string
			dispatch := func(_ context.Context, command string, args ...string) (string, json.RawMessage, error) {
				if command != ReplayPathCommand {
					return "", nil, errors.New("unexpected command " + command)
				}
				gotArgs = slices.Clone(args)
				return tc.status, json.RawMessage(tc.page), nil
			}
			var relayed []rpc.StoredRoute
			relay := func(_ context.Context, destination string, routes []rpc.StoredRoute) error {
				if destination != "192.0.2.2" {
					t.Errorf("relayed to %s, want 192.0.2.2", destination)
				}
				relayed = append(relayed, routes...)
				return nil
			}
			n, err := RelayReplayPath(t.Context(), dispatch, relay, "192.0.2.2", "192.0.2.1", "ipv4/unicast", "203.0.113.0/24", "7", 1, 41)
			if !slices.Equal(gotArgs, []string{"192.0.2.2", "192.0.2.1", "ipv4/unicast", "203.0.113.0/24", "7", "1", "41"}) {
				t.Errorf("read the store with %v", gotArgs)
			}
			if tc.wantErr != (err != nil) {
				t.Fatalf("error = %v, want error %v", err, tc.wantErr)
			}
			if n != tc.want || len(relayed) != tc.want {
				t.Fatalf("relayed %d (reported %d), want %d", len(relayed), n, tc.want)
			}
			if tc.want == 1 && (!relayed[0].Withdraw || relayed[0].InitialUpdate) {
				t.Errorf("relayed %+v, want the answered live withdrawal", relayed[0])
			}
			if tc.want == 1 && !relayed[0].ValidationChange {
				t.Errorf("relayed %+v, want it marked as a validation change", relayed[0])
			}
		})
	}
}

const oneIPv6Route = `{"source-peer":"10.0.0.9","family":"ipv6/unicast","nlri-hex":"3020010db80001","msg-id":10}`

// TestAdjRIBInReplayRoutesFamilySelector covers the family-scoped replay loop
// (RelayReplayFamily) and tuple-cursor parsing/ordering contract.
//
// VALIDATES: first page sends "<peer> 0 [<cut>] family <afi/safi>" and resume
// pages send "<peer> <msg-id>:<seq> [<cut>] family <afi/safi>"; a decreasing
// store sequence with an increasing MsgID advances cleanly; an empty final page
// without an aggregate ingest watermark succeeds only when it echoes the
// requested family; missing/mismatched family echoes (on empty or non-empty
// pages), wrong-family routes, missing/malformed/non-advancing tuple cursors,
// empty pages with more=true, and invalid family/cut inputs are all refused
// before relaying any route.
// PREVENTS: an older store that ignores the family suffix silently supplying
// unfiltered routes, or a stalled/regressed cursor looping or duplicating data.
func TestAdjRIBInReplayRoutesFamilySelector(t *testing.T) {
	t.Run("multi_page_with_cut_and_decreasing_sequence_on_resume", func(t *testing.T) {
		s := script(
			"done", `{"routes":[`+oneIPv6Route+`,`+oneIPv6Route+`],"last-index":0,"more":true,"family":"ipv6/unicast","last-cursor":"10:8"}`,
			"done", `{"routes":[`+oneIPv6Route+`,`+oneIPv6Route+`],"last-index":0,"more":true,"family":"ipv6/unicast","last-cursor":"20:3"}`,
			"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"20:9","ingested-msg-id":55}`,
		)
		var pages []int
		relay := func(_ context.Context, destination string, routes []rpc.StoredRoute) error {
			if destination != "192.0.2.2" {
				t.Errorf("relayed to %q, want 192.0.2.2", destination)
			}
			pages = append(pages, len(routes))
			return nil
		}
		progress, err := RelayReplayFamily(t.Context(), s.dispatch, relay, "192.0.2.2", family.IPv6Unicast, "50")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(pages, []int{2, 2, 1}) {
			t.Fatalf("relayed pages %v, want [2 2 1]", pages)
		}
		wantCalls := [][]string{
			{"192.0.2.2", "0", "50", ReplayFamilyArgument, "ipv6/unicast"},
			{"192.0.2.2", "10:8", "50", ReplayFamilyArgument, "ipv6/unicast"},
			{"192.0.2.2", "20:3", "50", ReplayFamilyArgument, "ipv6/unicast"},
		}
		if !slices.EqualFunc(s.calls, wantCalls, slices.Equal[[]string]) {
			t.Fatalf("reads %v, want %v", s.calls, wantCalls)
		}
		wantCursor := ReplayTupleCursor{MsgID: 20, Sequence: 9}
		if progress.Replayed != 5 || progress.LastCursor != wantCursor {
			t.Fatalf("progress %+v, want 5 routes ending at %+v", progress, wantCursor)
		}
		if progress.IngestedMsgID == nil || *progress.IngestedMsgID != 55 {
			t.Fatalf("ingested %v, want 55 from the last page", progress.IngestedMsgID)
		}
	})

	t.Run("empty_final_page_echoes_family_without_ingested_watermark", func(t *testing.T) {
		s := script("done", `{"routes":[],"last-index":0,"more":false,"family":"ipv6/unicast"}`)
		relayed := 0
		relay := func(_ context.Context, _ string, routes []rpc.StoredRoute) error {
			relayed += len(routes)
			return nil
		}
		progress, err := RelayReplayFamily(t.Context(), s.dispatch, relay, "192.0.2.2", family.IPv6Unicast, "")
		if err != nil {
			t.Fatal(err)
		}
		if relayed != 0 || progress.Replayed != 0 || !progress.LastCursor.IsZero() || progress.IngestedMsgID != nil {
			t.Fatalf("progress %+v relayed %d, want empty forked result", progress, relayed)
		}
		wantCalls := [][]string{{"192.0.2.2", "0", ReplayFamilyArgument, "ipv6/unicast"}}
		if !slices.EqualFunc(s.calls, wantCalls, slices.Equal[[]string]) {
			t.Fatalf("reads %v, want %v", s.calls, wantCalls)
		}
	})

	t.Run("refuses_missing_or_mismatched_family_echo_and_bad_cursors", func(t *testing.T) {
		refused := errors.New("relay refused")
		cases := []struct {
			name        string
			s           *replayScript
			relayErr    error
			wantErr     error
			wantReads   int
			wantRelayed int
		}{
			{
				name:      "non-empty page omitted family echo",
				s:         script("done", `{"routes":[`+oneIPv6Route+`],"last-index":1,"more":false,"last-cursor":"10:1"}`),
				wantErr:   errReplayFamilyMissing,
				wantReads: 1,
			},
			{
				name:      "empty final page omitted family echo",
				s:         script("done", `{"routes":[],"last-index":0,"more":false}`),
				wantErr:   errReplayFamilyMissing,
				wantReads: 1,
			},
			{
				name:      "non-empty page wrong family echo",
				s:         script("done", `{"routes":[`+oneRoute+`],"last-index":0,"more":false,"family":"ipv4/unicast","last-cursor":"10:1"}`),
				wantErr:   errReplayFamilyMismatch,
				wantReads: 1,
			},
			{
				name:      "empty final page wrong family echo",
				s:         script("done", `{"routes":[],"last-index":0,"more":false,"family":"ipv4/unicast"}`),
				wantErr:   errReplayFamilyMismatch,
				wantReads: 1,
			},
			{
				name:      "matching family echo carrying wrong-family route",
				s:         script("done", `{"routes":[`+oneRoute+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"10:1"}`),
				wantErr:   errReplayFamilyMismatch,
				wantReads: 1,
			},
			{
				name:      "non-empty page missing last-cursor",
				s:         script("done", `{"routes":[`+oneIPv6Route+`],"last-index":1,"more":false,"family":"ipv6/unicast"}`),
				wantErr:   errReplayCursorInvalid,
				wantReads: 1,
			},
			{
				name:      "non-empty page bare integer last-cursor",
				s:         script("done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"5"}`),
				wantErr:   errReplayCursorInvalid,
				wantReads: 1,
			},
			{
				name:      "non-empty page zero msg-id cursor",
				s:         script("done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"0:5"}`),
				wantErr:   errReplayCursorInvalid,
				wantReads: 1,
			},
			{
				name:      "non-empty page zero sequence cursor",
				s:         script("done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"5:0"}`),
				wantErr:   errReplayCursorInvalid,
				wantReads: 1,
			},
			{
				name:      "empty page claiming more",
				s:         script("done", `{"routes":[],"last-index":0,"more":true,"family":"ipv6/unicast"}`),
				wantErr:   errReplayTupleStalled,
				wantReads: 1,
			},
			{
				name: "equal tuple cursor on page 2",
				s: script(
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":true,"family":"ipv6/unicast","last-cursor":"10:8"}`,
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"10:8"}`,
				),
				wantErr:     errReplayTupleStalled,
				wantReads:   2,
				wantRelayed: 1,
			},
			{
				name: "regressed msg-id on page 2",
				s: script(
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":true,"family":"ipv6/unicast","last-cursor":"10:8"}`,
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"9:99"}`,
				),
				wantErr:     errReplayTupleStalled,
				wantReads:   2,
				wantRelayed: 1,
			},
			{
				name: "same msg-id regressed sequence on page 2",
				s: script(
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":true,"family":"ipv6/unicast","last-cursor":"10:8"}`,
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":false,"family":"ipv6/unicast","last-cursor":"10:5"}`,
				),
				wantErr:     errReplayTupleStalled,
				wantReads:   2,
				wantRelayed: 1,
			},
			{
				name: "relay error stops walk",
				s: script(
					"done", `{"routes":[`+oneIPv6Route+`],"last-index":0,"more":true,"family":"ipv6/unicast","last-cursor":"10:8"}`,
					"done", `{"routes":[],"last-index":0,"more":false,"family":"ipv6/unicast"}`,
				),
				relayErr:  refused,
				wantErr:   refused,
				wantReads: 1,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				relayed := 0
				relay := func(_ context.Context, _ string, routes []rpc.StoredRoute) error {
					if tc.relayErr != nil {
						return tc.relayErr
					}
					relayed += len(routes)
					return nil
				}
				progress, err := RelayReplayFamily(t.Context(), tc.s.dispatch, relay, "192.0.2.2", family.IPv6Unicast, "")
				if err == nil {
					t.Fatal("the walk must fail")
				}
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				if len(tc.s.calls) != tc.wantReads {
					t.Fatalf("reads = %d, want %d", len(tc.s.calls), tc.wantReads)
				}
				if relayed != tc.wantRelayed || progress.Replayed != tc.wantRelayed {
					t.Fatalf("relayed = %d (progress %d), want %d", relayed, progress.Replayed, tc.wantRelayed)
				}
			})
		}
	})

	t.Run("invalid_family_or_cut_refused_before_dispatch", func(t *testing.T) {
		s := script()
		relay := func(context.Context, string, []rpc.StoredRoute) error { return nil }
		if _, err := RelayReplayFamily(t.Context(), s.dispatch, relay, "192.0.2.2", family.Family{AFI: 999, SAFI: 99}, ""); err == nil {
			t.Fatal("unregistered family must fail")
		}
		if _, err := RelayReplayFamily(t.Context(), s.dispatch, relay, "192.0.2.2", family.IPv6Unicast, "badcut"); err == nil {
			t.Fatal("invalid cut must fail")
		}
		if len(s.calls) != 0 {
			t.Fatalf("expected 0 dispatches on invalid inputs, got %d", len(s.calls))
		}
	})

	t.Run("parse_tuple_cursor_boundaries", func(t *testing.T) {
		got, err := ParseReplayTupleCursor("0")
		if err != nil || !got.IsZero() || got.Format() != "0" {
			t.Fatalf("ParseReplayTupleCursor(0) = (%+v, %v)", got, err)
		}
		got, err = ParseReplayTupleCursor("18446744073709551615:42")
		if err != nil || got.MsgID != ^uint64(0) || got.Sequence != 42 || got.Format() != "18446744073709551615:42" {
			t.Fatalf("ParseReplayTupleCursor(max:42) = (%+v, %v)", got, err)
		}
		for _, bad := range []string{"", "00", "5", "0:0", "0:5", "5:0", ":5", "5:", "1:2:3", "-1:2", "1:-2", "abc:1", "1:abc"} {
			if _, err := ParseReplayTupleCursor(bad); err == nil {
				t.Errorf("ParseReplayTupleCursor(%q) succeeded, want error", bad)
			}
		}
	})
}
