package ribinspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_aspath"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community_match"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestInspectionListFilter proves CompileListFilter and Evaluator match
// configured community-list and as-path-list policies over 4-byte and 2-byte
// wire path attributes and refuse unknown list names with an operator error
// listing the configured names held.
//
// VALIDATES: Spec 11 AC-18 and AC-19 shared configured-list inspection filters
// and their living `ze show rib bgp | limit ... | <view>` refusal fixes.
// PREVENTS: an unknown list name silently answering zero rows, or bgp-rib and
// bgp-adj-rib-in maintaining divergent copies of inspection list compilation.
func TestInspectionListFilter(t *testing.T) {
	t.Run("configured community-list and as-path-list matching", func(t *testing.T) {
		reg, err := policy.RegistryFromSection(sdk.ConfigSection{
			Root: "policy",
			Data: `{
				"as-path-list": {
					"transit": {"entry": [{"regex": "^65001"}]},
					"peering": {"entry": [{"regex": "^65002"}]}
				},
				"community-match": {
					"customers": {"entry": [{"community": "65000:100"}]}
				}
			}`,
		})
		require.NoError(t, err)

		asFilter, err := CompileListFilter(reg, ListKindASPath, "transit", "adj-rib-in")
		require.NoError(t, err)
		require.Equal(t, ListKindASPath, asFilter.Kind())
		require.Equal(t, "transit", asFilter.Name())
		require.Equal(t, FilterASPathList, asFilter.Key())

		commFilter, err := CompileListFilter(reg, ListKindCommunity, "customers", "adj-rib-in")
		require.NoError(t, err)
		require.Equal(t, ListKindCommunity, commFilter.Kind())
		require.Equal(t, "customers", commFilter.Name())
		require.Equal(t, FilterCommunityList, commFilter.Key())

		// 4-byte AS_PATH [65001] + COMMUNITIES [65000:100]
		attrs4Match := []byte{
			0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9,
			0xC0, 8, 4, 0xFD, 0xE8, 0, 100,
		}
		// 2-byte AS_PATH [65001] + COMMUNITIES [65000:200]
		attrs2OtherComm := []byte{
			0x40, 2, 4, 2, 1, 0xFD, 0xE9,
			0xC0, 8, 4, 0xFD, 0xE8, 0, 200,
		}
		// 4-byte AS_PATH [65002] + no COMMUNITIES
		attrs4OtherAS := []byte{
			0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xEA,
		}

		var eval Evaluator

		ok, err := eval.MatchesWireAttrs(asFilter, attrs4Match, false)
		require.NoError(t, err)
		require.True(t, ok)

		ok, err = eval.MatchesWireAttrs(asFilter, attrs2OtherComm, true)
		require.NoError(t, err)
		require.True(t, ok, "2-byte AS_PATH must collapse to 4-byte before policyview matches")

		ok, err = eval.MatchesWireAttrs(asFilter, attrs4OtherAS, false)
		require.NoError(t, err)
		require.False(t, ok)

		ok, err = eval.MatchesWireAttrs(commFilter, attrs4Match, false)
		require.NoError(t, err)
		require.True(t, ok)

		ok, err = eval.MatchesWireAttrs(commFilter, attrs2OtherComm, true)
		require.NoError(t, err)
		require.False(t, ok)

		ok, err = eval.MatchesWireAttrs(commFilter, attrs4OtherAS, false)
		require.NoError(t, err)
		require.False(t, ok)

		// Verify WireAttrBuf + MatchesFramedBody matches identically without a
		// closure or intermediate slice copy.
		framed := append(eval.WireAttrBuf(), attrs4Match...)
		ok, err = eval.MatchesFramedBody(commFilter, framed, false)
		require.NoError(t, err)
		require.True(t, ok)
	})

	t.Run("unknown list refusal lists configured names held", func(t *testing.T) {
		// No policy registry at all: why says none configured, fix drops limit.
		_, err := CompileListFilter(nil, ListKindCommunity, "unknown", "adj-rib-in")
		var refusal *opererr.Error
		require.True(t, errors.As(err, &refusal), "want *opererr.Error, got %T: %v", err, err)
		require.Equal(t, `no community-match named "unknown"`, refusal.Problem())
		require.Equal(t, "No community-match is configured under policy.", refusal.Why())
		require.Equal(t, "ze show rib bgp | adj-rib-in", refusal.Fix())

		// Configured lists: why lists only names of the requested list type in sorted order,
		// and fix places | limit before the view.
		reg, err := policy.RegistryFromSection(sdk.ConfigSection{
			Root: "policy",
			Data: `{
				"as-path-list": {
					"transit": {"entry": [{"regex": "^65001"}]},
					"peering": {"entry": [{"regex": "^65002"}]}
				},
				"community-match": {
					"customers": {"entry": [{"community": "65000:100"}]}
				}
			}`,
		})
		require.NoError(t, err)

		_, err = CompileListFilter(reg, ListKindASPath, "nope", "pre-policy")
		refusal = nil
		require.True(t, errors.As(err, &refusal), "want *opererr.Error, got %T: %v", err, err)
		require.Equal(t, `no as-path-list named "nope"`, refusal.Problem())
		require.Equal(t, "The configured as-path-list names are peering, transit.", refusal.Why())
		require.Equal(t, "ze show rib bgp | limit as-path-list peering | pre-policy", refusal.Fix())

		// Truncation past ListNamesListedMax appends ", and N more.".
		many := make([]string, ListNamesListedMax+3)
		for i := range many {
			many[i] = fmt.Sprintf("list-%02d", i)
		}
		truncErr := unknownListRefusal("received", ListKindCommunity, "community-match", "missing", many)
		refusal = nil
		require.True(t, errors.As(truncErr, &refusal))
		require.Contains(t, refusal.Why(), ", and 3 more.")
		require.Equal(t, "ze show rib bgp | limit community-list list-00 | received", refusal.Fix())
	})

	t.Run("list kind parsing and nil guards", func(t *testing.T) {
		k, ok := ParseListKind(FilterCommunityList)
		require.True(t, ok)
		require.Equal(t, ListKindCommunity, k)
		require.True(t, IsInspectionListFilter(FilterCommunityList))

		k, ok = ParseListKind(FilterASPathList)
		require.True(t, ok)
		require.Equal(t, ListKindASPath, k)
		require.True(t, IsInspectionListFilter(FilterASPathList))

		k, ok = ParseListKind("origin")
		require.False(t, ok)
		require.Equal(t, ListKindUnspecified, k)
		require.False(t, IsInspectionListFilter("origin"))

		_, err := CompileListFilter(nil, ListKindUnspecified, "x", "received")
		require.Error(t, err)

		var eval Evaluator
		_, err = eval.MatchesWireAttrs(nil, nil, false)
		require.Error(t, err)
		_, err = eval.MatchesFramedBody(nil, eval.WireAttrBuf(), false)
		require.Error(t, err)
		_, err = eval.MatchesFramedBody(&ListFilter{}, eval.WireAttrBuf(), false)
		require.Error(t, err)
		_, err = eval.MatchesFramedBody(&ListFilter{kind: ListKindCommunity}, []byte{0, 0}, false)
		require.Error(t, err)
	})
}

// TestQuerySelectedBatchClient proves QuerySelectedBatch dispatches
// CommandQuerySelected in SelectionBatchMax chunks under
// ribevents.GateLookupTimeout and returns an explicit *SelectionQueryError
// (never false or partial verdicts) on dispatch error, timeout, non-done
// status, decode error, or answer count mismatch.
//
// VALIDATES: Spec 11 C-3 and AC-17 cross-plugin selection batch client and
// server request/answer helpers.
// PREVENTS: a stopped, silent, or broken bgp-rib causing Adj-RIB-In rows to
// report selected=false silently.
func TestQuerySelectedBatchClient(t *testing.T) {
	makeQuery := func(i int) SelectionQuery {
		return SelectionQuery{
			Peer:      netip.MustParseAddr("192.0.2.1"),
			PeerOwner: 42,
			Family:    family.IPv4Unicast,
			Prefix:    netip.MustParsePrefix("198.51.100.0/24"),
			PathID:    uint32(i),
			AddPath:   true,
		}
	}

	t.Run("empty queries return nil without dispatch", func(t *testing.T) {
		called := false
		got, err := QuerySelectedBatch(context.Background(), func(context.Context, string, ...string) (string, json.RawMessage, error) {
			called = true
			return selectionStatusDone, nil, nil
		}, nil)
		require.NoError(t, err)
		require.Nil(t, got)
		require.False(t, called)
	})

	t.Run("happy path and deadline check", func(t *testing.T) {
		family.RegisterTestFamilies()
		queries := []SelectionQuery{
			makeQuery(0),
			makeQuery(1),
			{
				Peer:         netip.MustParseAddr("2001:db8::1"),
				PeerOwner:    99,
				ConnectionID: 7,
				Family:       family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN},
				NLRIHex:      "deadbeef",
			},
		}

		var gotCommand string
		var hasDeadline bool
		var remaining time.Duration
		dispatch := func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
			gotCommand = command
			var deadline time.Time
			deadline, hasDeadline = ctx.Deadline()
			if hasDeadline {
				remaining = time.Until(deadline)
			}
			require.Len(t, args, 1)
			ans, err := AnswerSelection(args[0], func(q SelectionQuery) bool {
				return q.PathID == 0 || q.NLRIHex == "deadbeef"
			})
			require.NoError(t, err)
			raw, err := json.Marshal(ans)
			require.NoError(t, err)
			return selectionStatusDone, raw, nil
		}

		got, err := QuerySelectedBatch(context.Background(), dispatch, queries)
		require.NoError(t, err)
		require.Equal(t, CommandQuerySelected, gotCommand)
		require.True(t, hasDeadline, "dispatch context must carry ribevents.GateLookupTimeout deadline")
		require.LessOrEqual(t, remaining, ribevents.GateLookupTimeout)
		require.Equal(t, []bool{true, false, true}, got)
	})

	t.Run("chunking across SelectionBatchMax", func(t *testing.T) {
		total := SelectionBatchMax*2 + 5
		queries := make([]SelectionQuery, total)
		want := make([]bool, total)
		for i := range total {
			queries[i] = makeQuery(i)
			want[i] = i%3 == 0
		}

		var chunkSizes []int
		dispatch := func(_ context.Context, command string, args ...string) (string, json.RawMessage, error) {
			require.Equal(t, CommandQuerySelected, command)
			require.Len(t, args, 1)
			req, err := decodeSelectionRequest(args[0])
			require.NoError(t, err)
			chunkSizes = append(chunkSizes, len(req.Queries))
			ans, err := AnswerSelection(args[0], func(q SelectionQuery) bool {
				return q.PathID%3 == 0
			})
			require.NoError(t, err)
			raw, err := json.Marshal(ans)
			require.NoError(t, err)
			return selectionStatusDone, raw, nil
		}

		got, err := QuerySelectedBatch(context.Background(), dispatch, queries)
		require.NoError(t, err)
		require.Equal(t, []int{SelectionBatchMax, SelectionBatchMax, 5}, chunkSizes)
		require.Equal(t, want, got)
	})

	t.Run("dispatch error refuses without false or further chunks", func(t *testing.T) {
		queries := make([]SelectionQuery, SelectionBatchMax+2)
		for i := range queries {
			queries[i] = makeQuery(i)
		}
		sentinel := errors.New("plugin bgp-rib is stopped")
		calls := 0
		dispatch := func(context.Context, string, ...string) (string, json.RawMessage, error) {
			calls++
			return "", nil, sentinel
		}

		got, err := QuerySelectedBatch(context.Background(), dispatch, queries)
		require.Nil(t, got)
		require.Equal(t, 1, calls, "must stop on first failing chunk")
		require.ErrorIs(t, err, sentinel)
		qErr, ok := errors.AsType[*SelectionQueryError](err)
		require.True(t, ok)
		require.Equal(t, SelectionFailureDispatch, qErr.Kind)
		require.Contains(t, qErr.Error(), "bgp-rib")
	})

	t.Run("timeout refuses with SelectionFailureTimeout", func(t *testing.T) {
		queries := []SelectionQuery{makeQuery(0)}
		dispatch := func(ctx context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			<-ctx.Done()
			return "", nil, ctx.Err()
		}

		got, err := querySelectedBatch(context.Background(), dispatch, 20*time.Millisecond, queries)
		require.Nil(t, got)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		qErr, ok := errors.AsType[*SelectionQueryError](err)
		require.True(t, ok)
		require.Equal(t, SelectionFailureTimeout, qErr.Kind)
		require.Contains(t, qErr.Error(), "bgp-rib")
	})

	t.Run("non-done status refuses with SelectionFailureStatus", func(t *testing.T) {
		queries := []SelectionQuery{makeQuery(0)}
		for _, badStatus := range []string{"error", "pending", ""} {
			got, err := QuerySelectedBatch(context.Background(), func(context.Context, string, ...string) (string, json.RawMessage, error) {
				return badStatus, json.RawMessage(`{"selected":[true]}`), nil
			}, queries)
			require.Nil(t, got)
			qErr, ok := errors.AsType[*SelectionQueryError](err)
			require.True(t, ok, "status=%q", badStatus)
			require.Equal(t, SelectionFailureStatus, qErr.Kind)
			require.Equal(t, badStatus, qErr.Status)
		}
	})

	t.Run("decode error refuses with SelectionFailureDecode", func(t *testing.T) {
		queries := []SelectionQuery{makeQuery(0)}
		got, err := QuerySelectedBatch(context.Background(), func(context.Context, string, ...string) (string, json.RawMessage, error) {
			return selectionStatusDone, json.RawMessage(`{not-json`), nil
		}, queries)
		require.Nil(t, got)
		qErr, ok := errors.AsType[*SelectionQueryError](err)
		require.True(t, ok)
		require.Equal(t, SelectionFailureDecode, qErr.Kind)
	})

	t.Run("count mismatch refuses with SelectionFailureCountMismatch", func(t *testing.T) {
		queries := []SelectionQuery{makeQuery(0), makeQuery(1)}
		for _, tc := range []struct {
			name string
			body string
			got  int
		}{
			{"empty object", `{}`, 0},
			{"short answer", `{"selected":[true]}`, 1},
			{"long answer", `{"selected":[true,false,true]}`, 3},
		} {
			got, err := QuerySelectedBatch(context.Background(), func(context.Context, string, ...string) (string, json.RawMessage, error) {
				return selectionStatusDone, json.RawMessage(tc.body), nil
			}, queries)
			require.Nil(t, got, tc.name)
			qErr, ok := errors.AsType[*SelectionQueryError](err)
			require.True(t, ok, tc.name)
			require.Equal(t, SelectionFailureCountMismatch, qErr.Kind, tc.name)
			require.Equal(t, 2, qErr.Wanted, tc.name)
			require.Equal(t, tc.got, qErr.Got, tc.name)
		}
	})

	t.Run("nil dispatcher and request decode bounds", func(t *testing.T) {
		got, err := QuerySelectedBatch(context.Background(), nil, []SelectionQuery{makeQuery(0)})
		require.Nil(t, got)
		qErr, ok := errors.AsType[*SelectionQueryError](err)
		require.True(t, ok)
		require.Equal(t, SelectionFailureDispatch, qErr.Kind)

		// Oversized request rejected by decodeSelectionRequest.
		over := make([]SelectionQuery, SelectionBatchMax+1)
		rawOver, err := json.Marshal(selectionRequest{Queries: over})
		require.NoError(t, err)
		_, err = decodeSelectionRequest(string(rawOver))
		require.Error(t, err)

		// Invalid nlri-hex rejected by decodeSelectionRequest.
		rawBadHex, err := json.Marshal(selectionRequest{
			Queries: []SelectionQuery{{NLRIHex: "zzzz"}},
		})
		require.NoError(t, err)
		_, err = decodeSelectionRequest(string(rawBadHex))
		require.Error(t, err)

		// Nil lookup rejected by AnswerSelection.
		_, err = AnswerSelection(`{"queries":[]}`, nil)
		require.Error(t, err)
	})
}
