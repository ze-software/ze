// Design: docs/guide/rpki.md — show bgp rpki | limit <key> <value> | status, | summary
// Related: rpki_command.go — showRPKICommand, parseRPKILimits, countsOf
// Related: rpki.go — statusCommand, summaryCommand, appendSummaryFields

package rpki

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// rpkiNarrowedCase is one `| limit` typed before a view, with the counts the
// narrowed data holds in the newStage3TestRPKIPlugin fixture.
type rpkiNarrowedCase struct {
	name        string
	key, value  string
	ipv4, ipv6  float64
	aspaRecords float64
}

// rpkiNarrowedCases holds VRPs on both sides of each narrowing. The fixture
// (newStage3TestRPKIPlugin) has two IPv4 VRPs for 192.0.2.0/24 (AS65001 and
// AS0), one IPv4 VRP for 198.51.100.0/24 (AS4294967295) and one IPv6 VRP for
// 2001:db8::/32 (AS65002), with ASPA records for customers 65001, 0 and
// 4294967295. Unnarrowed, it counts 3 IPv4 VRPs, 1 IPv6 VRP and 3 ASPA records.
//
// A prefix selects no ASPA record: ASPA records are indexed by customer AS,
// and `| aspas` refuses `| limit prefix`.
func rpkiNarrowedCases() []rpkiNarrowedCase {
	return []rpkiNarrowedCase{
		{name: "prefix", key: limitKeyPrefix, value: "192.0.2.0/24", ipv4: 2, ipv6: 0, aspaRecords: 0},
		{name: "asn", key: limitKeyASN, value: "65001", ipv4: 1, ipv6: 0, aspaRecords: 1},
	}
}

// rpkiViewAfterLimit runs `show bgp rpki | limit <key> <value> | <view>` as
// the dispatcher hands it to the handler, after checking the dispatcher
// accepts the line, and answers the decoded view.
func rpkiViewAfterLimit(t *testing.T, tc rpkiNarrowedCase, view string) (string, map[string]any) {
	t.Helper()
	line := "show bgp rpki | limit " + tc.key + " " + tc.value + " | " + view
	if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
		t.Fatalf("pipe chain %q refused before the plugin: %s", line, errMsg)
	}
	rp := newStage3TestRPKIPlugin()
	return line, decodeObject(t, execRPKIRaw(t, rp, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{tc.key, tc.value}},
		{Name: view},
	}))
}

// VALIDATES: a `| limit` typed before `| status` narrows what the status
// counts. `| limit` is pre-processing: it narrows the command's own data before
// the command answers (docs/architecture/api/commands.md, Design decisions,
// row 34), so `show bgp rpki | limit prefix 192.0.2.0/24 | status` counts the
// VRPs that `| limit prefix 192.0.2.0/24` selects, and `| limit asn 65001`
// counts the VRPs and the ASPA record of AS65001 (rpkiNarrowedCases).
// PREVENTS: the handler answering `| status` over every VRP and ASPA record in
// the cache when the operator narrowed the data first, so the `| limit` typed
// before the view is silently ignored.
func TestRPKIStatusAfterLimitCountsTheNarrowedData(t *testing.T) {
	registerRPKIPipesForTest(t)

	for _, tc := range rpkiNarrowedCases() {
		t.Run(tc.name, func(t *testing.T) {
			line, got := rpkiViewAfterLimit(t, tc, pipeOpStatus)
			if got["vrp-count-ipv4"] != tc.ipv4 {
				t.Errorf("%s vrp-count-ipv4 = %v, want %v (the VRPs the | limit selects, not every VRP)",
					line, got["vrp-count-ipv4"], tc.ipv4)
			}
			if got["vrp-count-ipv6"] != tc.ipv6 {
				t.Errorf("%s vrp-count-ipv6 = %v, want %v (the VRPs the | limit selects, not every VRP)",
					line, got["vrp-count-ipv6"], tc.ipv6)
			}
			if got["aspa-records"] != tc.aspaRecords {
				t.Errorf("%s aspa-records = %v, want %v (the ASPA records the | limit selects, not every record)",
					line, got["aspa-records"], tc.aspaRecords)
			}
		})
	}
}

// VALIDATES: the counters of the bare `show bgp rpki` answer count what a
// `| limit` selected, as its `roas` and `aspas` rows do. `show bgp rpki |
// limit asn 65001` answers the one VRP and the one ASPA record of AS65001, so
// beside them `vrp-count-ipv4` is 1, `vrp-count-ipv6` 0, `vrp-count` 1 and
// `aspa-records` 1. `show bgp rpki | limit prefix 192.0.2.0/24 | get
// vrp-count` reads the same counters through `| get`, and answers the 2 VRPs
// covering 192.0.2.0/24. (Bare `| limit prefix` answers the ROA view, whose
// `covering-vrps` is already narrowed.)
// PREVENTS: whole-cache totals (3 IPv4 VRPs, 1 IPv6, 4 in all, 3 ASPA records)
// printed beside rows the `| limit` narrowed, a total that reads as the count
// of the rows it sits next to.
func TestRPKIOverviewCountersCountTheNarrowedData(t *testing.T) {
	registerRPKIPipesForTest(t)

	t.Run("asn", func(t *testing.T) {
		const line = "show bgp rpki | limit asn 65001"
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Fatalf("pipe chain %q refused before the plugin: %s", line, errMsg)
		}
		got := decodeObject(t, execRPKIRaw(t, newStage3TestRPKIPlugin(), []sdk.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyASN, "65001"}},
		}))
		for _, want := range []struct {
			field string
			count float64
		}{
			{"vrp-count-ipv4", 1},
			{"vrp-count-ipv6", 0},
			{"vrp-count", 1},
			{"aspa-records", 1},
		} {
			if got[want.field] != want.count {
				t.Errorf("%s %s = %v, want %v (what the | limit selected, as the rows beside it)",
					line, want.field, got[want.field], want.count)
			}
		}
		if roas, ok := got["roas"].([]any); !ok || len(roas) != 1 {
			t.Errorf("%s roas = %#v, want the 1 VRP of AS65001", line, got["roas"])
		}
		if aspas, ok := got["aspas"].([]any); !ok || len(aspas) != 1 {
			t.Errorf("%s aspas = %#v, want the 1 ASPA record of AS65001", line, got["aspas"])
		}
	})

	t.Run("prefix through get", func(t *testing.T) {
		const line = "show bgp rpki | limit prefix 192.0.2.0/24 | get vrp-count"
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Fatalf("pipe chain %q refused before the plugin: %s", line, errMsg)
		}
		raw := execRPKIRaw(t, newStage3TestRPKIPlugin(), []sdk.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyPrefix, "192.0.2.0/24"}},
			{Name: pipeOpGet, Args: []string{"vrp-count"}},
		})
		if string(raw) != "2" {
			t.Errorf("%s = %s, want 2 (the VRPs covering 192.0.2.0/24)", line, raw)
		}
	})
}

// VALIDATES: a `| limit` typed before `| summary` narrows what the summary
// counts, as it does for `| status`: `vrp-count` is the VRPs the `| limit`
// selects (2 for 192.0.2.0/24, 1 for AS65001) and `aspa-records` the ASPA
// records it selects (rpkiNarrowedCases).
// PREVENTS: `| summary` counting the whole cache while `| status` counts the
// narrowed data, two views of one line that disagree.
func TestRPKISummaryAfterLimitCountsTheNarrowedData(t *testing.T) {
	registerRPKIPipesForTest(t)

	for _, tc := range rpkiNarrowedCases() {
		t.Run(tc.name, func(t *testing.T) {
			line, got := rpkiViewAfterLimit(t, tc, pipeOpSummary)
			if want := tc.ipv4 + tc.ipv6; got["vrp-count"] != want {
				t.Errorf("%s vrp-count = %v, want %v (the VRPs the | limit selects, not every VRP)",
					line, got["vrp-count"], want)
			}
			if got["aspa-records"] != tc.aspaRecords {
				t.Errorf("%s aspa-records = %v, want %v (the ASPA records the | limit selects, not every record)",
					line, got["aspa-records"], tc.aspaRecords)
			}
		})
	}
}

// TestRPKITwoViewsAreAnInternalFault asks what `show bgp rpki` answers when
// handed both `| status` and `| summary`, which the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": the plugin answers the internal fault naming both views
// (command.TwoViewsFault), in either order.
// PREVENTS: the plugin answering the status view and dropping the summary,
// a silently wrong answer to a fault between the dispatcher and it.
func TestRPKITwoViewsAreAnInternalFault(t *testing.T) {
	rp := newStage3TestRPKIPlugin()
	want := command.TwoViewsFault(commandShowRPKI, pipeOpStatus, pipeOpSummary).Error()
	for _, pipes := range [][]sdk.PipeOperation{
		{{Name: pipeOpStatus}, {Name: pipeOpSummary}},
		{{Name: pipeOpSummary}, {Name: pipeOpStatus}},
	} {
		status, _, err := rp.handleCommandWithPipes(commandShowRPKI, nil, pipes)
		if err == nil {
			t.Fatalf("%+v: answered no error", pipes)
		}
		if status != statusError {
			t.Errorf("%+v: status = %q, want %q", pipes, status, statusError)
		}
		if err.Error() != want {
			t.Errorf("%+v: error = %q, want %q", pipes, err.Error(), want)
		}
	}
}
