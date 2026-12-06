// Design: docs/architecture/api/commands.md -- display selection over nested records

package command

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// recordSelectionPayload has the two different uptime columns in show bgp's
// answer: the daemon's age and each peer's session age. Extra peer fields prove
// the chosen record is narrowed rather than copied as a route around selection.
const recordSelectionPayload = `{"router-id":"192.0.2.254","local-as":65000,"uptime":"2h0m0s","peers-configured":2,"peers-established":1,"peers":[{"address":"192.0.2.1","remote-as":65001,"state":"established","uptime":"1h0m0s","description":"transit"},{"address":"192.0.2.2","remote-as":65002,"state":"idle","uptime":"0s","description":"peering"}]}`

// TestDisplaySelectsTheOneRecordShapeHoldingRequestedFields reproduces the
// uptime collision through the pipe formatter. Only the peer records hold all
// four requested columns, so a shared top-level uptime must not hide the rows.
func TestDisplaySelectsTheOneRecordShapeHoldingRequestedFields(t *testing.T) {
	resetAliasTables(t)
	const selection = "show test summary | display address remote-as state uptime | "
	const want = `[{"address":"192.0.2.1","remote-as":65001,"state":"established","uptime":"1h0m0s"},{"address":"192.0.2.2","remote-as":65002,"state":"idle","uptime":"0s"}]`
	rendered := renderThroughPipes(t, selection+"json", recordSelectionPayload)
	require.False(t, IsPipeError(rendered), "a unique record shape must remain selectable: %s", rendered)
	assert.JSONEq(t, want, rendered)

	rendered = renderThroughPipes(t, selection+"text", recordSelectionPayload)
	for _, value := range []string{"192.0.2.1", "192.0.2.2", "65001", "65002", "established", "idle", "1h0m0s", "0s"} {
		assert.Contains(t, rendered, value)
	}
	for _, value := range []string{"192.0.2.254", "2h0m0s", "transit", "peering"} {
		assert.NotContains(t, rendered, value)
	}
}

// TestDisplayRefusesAColumnSharedByDifferentRecordShapes asks for the one
// column that cannot identify either record. A refusal must name that column
// instead of silently returning one age and discarding the other records.
func TestDisplayRefusesAColumnSharedByDifferentRecordShapes(t *testing.T) {
	resetAliasTables(t)
	_, format, refusal := processPipesChecked("show test summary | display uptime | json")
	require.Empty(t, refusal)
	rendered := format(recordSelectionPayload)
	require.True(t, IsPipeError(rendered), "an ambiguous column answered data: %s", rendered)
	assert.Contains(t, strings.ToLower(rendered), "uptime")
	assert.NotContains(t, rendered, "2h0m0s")
	assert.NotContains(t, rendered, "1h0m0s")
}

// TestDisplayRecordDisambiguationKeepsExplicitAliases protects the summary
// and peers alias expansions declared by peer.registerAliases. Naming aggregate
// fields selects the outer record; naming peers explicitly keeps its rows.
func TestDisplayRecordDisambiguationKeepsExplicitAliases(t *testing.T) {
	resetAliasTables(t)
	RegisterAliases([]string{"show test summary"},
		Alias{Name: "summary", Expansion: "display router-id local-as uptime peers-configured peers-established"},
		Alias{Name: "peers", Expansion: "display peers"},
	)
	for _, alias := range []string{"summary", "peers"} {
		t.Run(alias, func(t *testing.T) {
			rendered := renderThroughPipes(t, "show test summary | "+alias+" | json", recordSelectionPayload)
			require.False(t, IsPipeError(rendered), "the explicit alias must remain useful: %s", rendered)
			if alias == "summary" {
				assert.JSONEq(t, `{"router-id":"192.0.2.254","local-as":65000,"uptime":"2h0m0s","peers-configured":2,"peers-established":1}`, rendered)
				return
			}
			assert.JSONEq(t, `[{"address":"192.0.2.1","remote-as":65001,"state":"established","uptime":"1h0m0s","description":"transit"},{"address":"192.0.2.2","remote-as":65002,"state":"idle","uptime":"0s","description":"peering"}]`, rendered)
		})
	}
}

// TestRecordDisplayRefusesAmbiguousColumns drives the record-processing path,
// where a selector refusal must become a fault and stop pulling data. It must
// never return the original ambiguous item or either age as successful data.
func TestRecordDisplayRefusesAmbiguousColumns(t *testing.T) {
	resetAliasTables(t)
	produced := 0
	records := func(yield func(rpc.Record) bool) {
		for range 2 {
			produced++
			if !yield(rpc.Record{Item: json.RawMessage(recordSelectionPayload)}) {
				return
			}
		}
	}
	selected := collectRecords(applyRecordsForTest(t, "show test summary | display uptime", records))
	require.Len(t, selected, 1)
	assert.Equal(t, 1, produced)
	assert.Empty(t, selected[0].Item)
	assert.Contains(t, string(selected[0].Fault), "uptime")
	assert.NotContains(t, string(selected[0].Fault), "2h0m0s")
	assert.NotContains(t, string(selected[0].Fault), "1h0m0s")
}

// TestRecordDisplaySelectsUniqueNestedShape keeps the same peer fields through
// the record-processing path. Records retain their object shape until a later
// renderer performs the existing sole-container unwrapping.
func TestRecordDisplaySelectsUniqueNestedShape(t *testing.T) {
	resetAliasTables(t)
	records := func(yield func(rpc.Record) bool) {
		yield(rpc.Record{Item: json.RawMessage(recordSelectionPayload)})
	}
	selected := collectRecords(applyRecordsForTest(t, "show test summary | display address remote-as state uptime", records))
	require.Len(t, selected, 1)
	require.Empty(t, selected[0].Fault)
	assert.JSONEq(t, `{"peers":[{"address":"192.0.2.1","remote-as":65001,"state":"established","uptime":"1h0m0s"},{"address":"192.0.2.2","remote-as":65002,"state":"idle","uptime":"0s"}]}`, string(selected[0].Item))
}

// TestDisplayAmbiguityFixRunsAndSelects takes the fix line out of each
// ambiguity refusal and runs it through the same pipe, on the formatted path
// and on the record path. The fix is read from the refusal, never rebuilt here,
// so the refusal can never again print a command the pipe refuses.
//
// VALIDATES: the printed fix is accepted by the pipe and answers the values of
// the container it names: beside an outer scalar, between two sibling
// containers, one record field down, for several fields at once, and when a
// tied container is itself ambiguous, where the fix names the path down.
// PREVENTS: a fix holding a placeholder, or a chain of two displays such as
// `display peers | display uptime`, which validateDisplayNarrowing refuses
// because the second display narrows the first to nothing.
func TestDisplayAmbiguityFixRunsAndSelects(t *testing.T) {
	cases := []struct {
		name       string
		payload    string
		display    string
		fix        string
		want       string // after `| json`, which unwraps a sole array container
		wantRecord string // the record path keeps the object shape
	}{
		{
			name:       "outer scalar beside peer rows",
			payload:    recordSelectionPayload,
			display:    "uptime",
			fix:        "display peers uptime",
			want:       `{"uptime":"2h0m0s","peers":[{"uptime":"1h0m0s"},{"uptime":"0s"}]}`,
			wantRecord: `{"uptime":"2h0m0s","peers":[{"uptime":"1h0m0s"},{"uptime":"0s"}]}`,
		},
		{
			name:       "show event namespaces count",
			payload:    `{"namespaces":[{"namespace":"bgp","count":3},{"namespace":"interface","count":2}],"count":2}`,
			display:    "count",
			fix:        "display namespaces count",
			want:       `{"count":2,"namespaces":[{"count":3},{"count":2}]}`,
			wantRecord: `{"count":2,"namespaces":[{"count":3},{"count":2}]}`,
		},
		{
			name:       "two sibling containers",
			payload:    `{"ipv4":[{"prefix":"10.0.0.0/8","uptime":"11m0s"}],"ipv6":[{"prefix":"2001:db8::/32","uptime":"22m0s"}]}`,
			display:    "uptime",
			fix:        "display ipv4 uptime",
			want:       `[{"uptime":"11m0s"}]`,
			wantRecord: `{"ipv4":[{"uptime":"11m0s"}]}`,
		},
		{
			name:       "tie one record field down",
			payload:    `{"name":"r1","router":{"uptime":"5h0m0s","peers":[{"address":"192.0.2.1","uptime":"7m0s"}]}}`,
			display:    "uptime",
			fix:        "display router peers uptime",
			want:       `{"router":{"uptime":"5h0m0s","peers":[{"uptime":"7m0s"}]}}`,
			wantRecord: `{"router":{"uptime":"5h0m0s","peers":[{"uptime":"7m0s"}]}}`,
		},
		{
			name:       "tied container ambiguous inside",
			payload:    `{"uptime":"9h0m0s","router":{"uptime":"5h0m0s","peers":[{"uptime":"7m0s"}]}}`,
			display:    "uptime",
			fix:        "display router peers uptime",
			want:       `{"uptime":"9h0m0s","router":{"uptime":"5h0m0s","peers":[{"uptime":"7m0s"}]}}`,
			wantRecord: `{"uptime":"9h0m0s","router":{"uptime":"5h0m0s","peers":[{"uptime":"7m0s"}]}}`,
		},
		{
			name:       "clean sibling named before an ambiguous one",
			payload:    `{"a-router":{"uptime":"5h0m0s","peers":[{"uptime":"7m0s"}]},"other":[{"uptime":"3m0s"}]}`,
			display:    "uptime",
			fix:        "display other uptime",
			want:       `[{"uptime":"3m0s"}]`,
			wantRecord: `{"other":[{"uptime":"3m0s"}]}`,
		},
		{
			name:       "every tied sibling ambiguous inside",
			payload:    `{"name":"r1","a":{"uptime":"1m0s","peers":[{"uptime":"2m0s"}]},"b":{"uptime":"3m0s","peers":[{"uptime":"4m0s"}]}}`,
			display:    "uptime",
			fix:        "display a peers uptime",
			want:       `{"a":{"uptime":"1m0s","peers":[{"uptime":"2m0s"}]}}`,
			wantRecord: `{"a":{"uptime":"1m0s","peers":[{"uptime":"2m0s"}]}}`,
		},
		{
			name:       "several fields",
			payload:    `{"address":"192.0.2.9","uptime":"3h0m0s","peers":[{"address":"192.0.2.1","uptime":"4m0s","state":"established"}]}`,
			display:    "uptime address",
			fix:        "display peers address uptime",
			want:       `{"address":"192.0.2.9","uptime":"3h0m0s","peers":[{"address":"192.0.2.1","uptime":"4m0s"}]}`,
			wantRecord: `{"address":"192.0.2.9","uptime":"3h0m0s","peers":[{"address":"192.0.2.1","uptime":"4m0s"}]}`,
		},
	}
	const head = "show test summary | "
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetAliasTables(t)

			_, format, refusal := processPipesChecked(head + "display " + tc.display + " | json")
			require.Empty(t, refusal)
			rendered := format(tc.payload)
			require.True(t, IsPipeError(rendered), "the ambiguous display answered data: %s", rendered)
			fix := ambiguityFix(t, strings.TrimPrefix(rendered, PipeErrorPrefix))
			assert.Equal(t, tc.fix, fix)

			_, format, refusal = processPipesChecked(head + fix + " | json")
			require.Empty(t, refusal, "the pipe refuses the fix %q the refusal printed", fix)
			answered := format(tc.payload)
			require.False(t, IsPipeError(answered), "the fix %q was refused: %s", fix, answered)
			assert.JSONEq(t, tc.want, answered)

			records := func(yield func(rpc.Record) bool) {
				yield(rpc.Record{Item: json.RawMessage(tc.payload)})
			}
			faulted := collectRecords(applyRecordsForTest(t, head+"display "+tc.display, records))
			require.Len(t, faulted, 1)
			require.Empty(t, faulted[0].Item)
			var fault struct {
				Message string `json:"message"`
			}
			require.NoError(t, json.Unmarshal(faulted[0].Fault, &fault))
			recordFix := ambiguityFix(t, fault.Message)
			assert.Equal(t, fix, recordFix)

			selected := collectRecords(applyRecordsForTest(t, head+recordFix, records))
			require.Len(t, selected, 1)
			require.Empty(t, selected[0].Fault, "the record path refused the fix %q", recordFix)
			assert.JSONEq(t, tc.wantRecord, string(selected[0].Item))
		})
	}
}

// ambiguityFix answers the fix line of a rendered display refusal, the exact
// text the operator is told to type.
func ambiguityFix(t *testing.T, message string) string {
	t.Helper()
	refusal, err := opererr.FromRendered(message)
	require.NoError(t, err, "the refusal is not an operator error: %s", message)
	return refusal.Fix()
}
