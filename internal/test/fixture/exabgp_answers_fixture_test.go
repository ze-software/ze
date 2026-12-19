package fixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exabgpMutation is one change to an accepted input, and the words of the
// refusal it must get.
type exabgpMutation struct {
	name, before, after, cause string
}

// refuseExaBGPMutations applies each change to the accepted text and requires
// judge to refuse it for the cause the change made.
func refuseExaBGPMutations(t *testing.T, accepted string, judge func(lines []string) error, mutations []exabgpMutation) {
	t.Helper()
	require.NoError(t, judge(strings.Split(accepted, "\n")))
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			require.Contains(t, accepted, tc.before, "the change must reach the accepted text")
			changed := strings.Replace(accepted, tc.before, tc.after, 1)
			require.ErrorContains(t, judge(strings.Split(changed, "\n")), tc.cause)
		})
	}
}

const base64TestParsed = `{ "type": "state", "neighbor": { "address": { "peer": "127.0.0.2" }, "state": "connected" } }
{ "type": "state", "neighbor": { "address": { "peer": "127.0.0.2" }, "state": "up" } }
{ "type": "open", "neighbor": { "open": { "asn": 65002, "router_id": "192.0.2.1" } } }
{ "type": "update", "neighbor": { "message": { "update": { "attribute": { "origin": "igp", "as-path": { "0": { "element": "as-sequence", "value": [ 65002, 65100 ] } } }, "announce": { "ipv4 unicast": { "192.0.2.1": [ { "nlri": "10.10.0.0/24", "path-information": "0.0.0.7" } ] } } } }, "negotiated": { } } }
{ "type": "update", "neighbor": { "message": { "update": { "attribute": { "as-path": { "0": { "element": "as-sequence", "value": [ 65002 ] } } }, "announce": { "ipv6 unicast": { "2001:db8::1": [ { "nlri": "2001:db8:1::/48", "path-information": "0.0.0.9" } ] } } } } } }
{ "type": "update", "neighbor": { "message": { "eor": { "afi": "ipv4", "safi": "unicast" } } } }
`

// base64TestConsolidated adds to each message of base64TestParsed its packet.
func base64TestConsolidated(t *testing.T) string {
	t.Helper()
	text := base64TestParsed
	for _, packet := range []struct{ before, header, body string }{
		{`{ "type": "open",`, base64PacketMarker + "003D01", "0x04FDEA"},
		{`{ "type": "update", "neighbor": { "message": { "update": { "attribute": { "origin"`, base64IPv4Header, base64IPv4Body},
		{`{ "type": "update", "neighbor": { "message": { "update": { "attribute": { "as-path"`, base64IPv6Header, base64IPv6Body},
		{`{ "type": "update", "neighbor": { "message": { "eor"`, base64EORHeader, base64EORBody},
	} {
		require.Equal(t, 1, strings.Count(text, packet.before), packet.before)
		member := `{ "header": "` + packet.header + `", "body": "` + packet.body + `", `
		text = strings.Replace(text, packet.before, member+strings.TrimPrefix(packet.before, "{ "), 1)
	}
	return text
}

// TestJudgeBase64Events pins what each of the three forms must hold.
//
// VALIDATES: every value the .ci's peer sent is compared whole, the parsed form
// carries no packet, and the consolidated form carries the exact one.
// PREVENTS: a check that passes on an event that never arrived, on an extra
// member of a route, and on one form that carries the other's members.
func TestJudgeBase64Events(t *testing.T) {
	t.Run("parsed", func(t *testing.T) {
		refuseExaBGPMutations(t, base64TestParsed, judgeBase64Parsed, []exabgpMutation{
			{"never up", `"state": "up"`, `"state": "down"`, "no state up event"},
			{"up of another peer", `"127.0.0.2" }, "state": "up"`, `"127.0.0.3" }, "state": "up"`, "of another peer"},
			{"no open", `"type": "open"`, `"type": "notification"`, "no open event"},
			{"other AS", `"asn": 65002`, `"asn": 65003`, "asn is 65003, want 65002"},
			{"other router", `"router_id": "192.0.2.1"`, `"router_id": "192.0.2.2"`, "router_id is 192.0.2.2"},
			{"no IPv4", `"ipv4 unicast"`, `"ipv4 multicast"`, "no IPv4 unicast UPDATE"},
			{"no IPv6", `"ipv6 unicast"`, `"ipv6 multicast"`, "no IPv6 unicast UPDATE"},
			{"no End-of-RIB", `"eor"`, `"update"`, "no IPv4 End-of-RIB"},
			{"spacing at the start", `{ "type": "update"`, `{"type": "update"`, "does not open"},
			{"spacing at the end", `"negotiated": { } } }`, `"negotiated": { } }}`, "does not close"},
			{"no negotiated", `"negotiated"`, `"other"`, "no negotiated block"},
			{"short path", `[ 65002, 65100 ]`, `[ 65002 ]`, "as-path > 0 is"},
			{"a set", `"as-sequence"`, `"as-set"`, "as-path > 0 is"},
			{"other origin", `"igp"`, `"egp"`, "origin is egp"},
			{"no path id", `, "path-information": "0.0.0.7"`, ``, "192.0.2.1 is"},
			{"extra member", `"0.0.0.7"`, `"0.0.0.7", "label": 3`, "192.0.2.1 is"},
			{"other IPv6 path id", `"0.0.0.9"`, `"0.0.0.8"`, "2001:db8::1 is"},
			{"other End-of-RIB", `"safi": "unicast"`, `"safi": "multicast"`, "eor is"},
			{"a packet", `{ "type": "open"`, `{ "header": "0x", "type": "open"`, "a parsed event carries a header"},
			{"broken line", `{ "type": "open"`, `"type": "open"`, "decode"},
		})
	})
	t.Run("consolidated", func(t *testing.T) {
		refuseExaBGPMutations(t, base64TestConsolidated(t), judgeBase64Consolidated, []exabgpMutation{
			{"OPEN marker", `"` + base64PacketMarker + "003D01", `"0x003D01`, "does not start with the marker"},
			{"OPEN type", "003D01", "003D02", "is not of type 01"},
			{"OPEN body text", `"0x04FDEA"`, `"04FDEA"`, "no hexadecimal text"},
			{"OPEN body empty", `"0x04FDEA"`, `"0x"`, "the OPEN body is empty"},
			{"OPEN body number", `"0x04FDEA"`, `4`, "the body is no text"},
			{"IPv4 header", "003702", "003802", "want the header " + base64IPv4Header},
			{"IPv4 body", base64IPv4Body, base64IPv6Body, "want the body " + base64IPv4Body},
			{"IPv6 header", "004702", "004802", "want the header " + base64IPv6Header},
			{"End-of-RIB body", `"` + base64EORBody + `"`, `"0x"`, "want the body " + base64EORBody},
		})
		require.ErrorContains(t, judgeBase64Consolidated(strings.Split(base64TestParsed, "\n")), "no header in")
	})
	t.Run("text", func(t *testing.T) {
		update := base64TextUpdateStart + "\n" + base64TextUpdateEnd + "\n"
		accepted := strings.Join(base64TextLines, "\n") + "\n" + base64TextOpen + "hold_time 180\n" + strings.Repeat(update, 3)
		refuseExaBGPMutations(t, accepted, judgeBase64Text, []exabgpMutation{
			{"part of a line", base64TextLines[1], base64TextLines[1] + " med 1", "no line"},
			{"no End-of-RIB", "route eor", "route", "no line"},
			{"no open", "receive open version 4 asn 65002", "receive open version 4 asn 65003", "no line that starts with"},
			{"one start too few", base64TextUpdateStart, "", "2 lines"},
			{"one end too many", base64TextUpdateEnd, base64TextUpdateEnd + "\n" + base64TextUpdateEnd, "4 lines"},
		})
	})
}

const (
	neighborTestRowsV4 = `[{"fsm": "ESTABLISHED", "state": "up", "peer": {"address": "127.0.0.2", "id": "192.0.2.2"}}, {"fsm": "IDLE", "state": "down", "peer": {"address": "127.0.0.3"}}, {"fsm": "IDLE", "state": "down", "peer": {"address": "127.0.0.4"}}]`
	neighborTestRowsV6 = `[{"fsm": "ESTABLISHED", "state": "up", "prefixes": {}, "peer": {"address": "127.0.0.2"}}, {"fsm": "IDLE", "state": "down", "peer": {"address": "127.0.0.3"}}, {"fsm": "DISABLED", "state": "down", "peer": {"address": "127.0.0.4"}}]`
	neighborTestOne    = `[{"peer": {"address": "127.0.0.2"}}]`
)

// neighborTestAnswers holds one accepted answer for every file the check reads.
var neighborTestAnswers = map[string]string{
	"s4.summary": showNeighborSummaryHeader + "\n127.0.0.2 65002 0:00:01 established\n127.0.0.3 65003 down idle\n127.0.0.4 65004 down idle\ndone",
	"s4.extensive": "Neighbor 127.0.0.2\n    Session                         Local\n    Setup                           Local          Remote\n" +
		"    Capability                      Local          Remote\n    Families                        Local          Remote        Add-Path\n    ipv4 unicast\n" +
		"    Message Statistic                Sent        Received\n    ESTABLISHED 192.0.2.2\ndone",
	"s4.config":     "neighbor 127.0.0.4 {\n    local-address 127.0.0.1;\n    local-as 65001;\n    peer-as 65004;\n    family {\n        ipv4 unicast;\n    }\n}\ndone",
	"s4.json":       neighborTestRowsV4 + "\ndone",
	"s4.disack":     "done",
	"s4.noack":      neighborTestOne,
	"s4.enack":      "done",
	"s4.ann":        "done",
	"s6.json":       neighborTestRowsV6 + "\ndone",
	"s6.one":        neighborTestOne + "\ndone",
	"s6.ann":        "done",
	"scoped.show":   neighborTestOne + "\ndone",
	"scoped.denied": "error",
	"scoped.status": `{"peers": {"neighbor 127.0.0.2 local-ip 127.0.0.1": "established"}}` + "\ndone",
}

// TestShowNeighborAnswers pins the check of each stored answer, then the driver.
//
// VALIDATES: each file refuses the leak, the wrong state word and the missing
// terminator it is there for, and the driver reads every file.
// PREVENTS: a peer, a secret or another endpoint's program in an answer that
// must not name it, and a file nobody judges.
func TestShowNeighborAnswers(t *testing.T) {
	mutations := map[string][]exabgpMutation{
		"s4.summary": {
			{"header", "#sent", "sent", "the header is not"},
			{"disabled word", "down idle\ndone", "down disabled\ndone", `the row of 127.0.0.4 lacks "idle"`},
			{"order", "\n127.0.0.2", "\n127.0.0.9", "row 1 is not of 127.0.0.2"},
			{"a peer too few", "127.0.0.3 65003 down idle\n", "", "want the header and three peers"},
			{"no end", "\ndone", "", "want done"},
		},
		"s4.extensive": {
			{"no table", "Message Statistic", "Messages", "is absent"},
			{"leak", "ESTABLISHED", "ESTABLISHED 127.0.0.3", `"127.0.0.3" is present`},
		},
		"s4.config": {
			{"secret", "peer-as 65004;", "peer-as 65004;\n" + showNeighborSecret, "is present"},
			{"password word", "peer-as 65004;", "peer-as 65004;\n    md5-password x;", `"md5" is present`},
			{"another program", "peer-as 65004;", "peer-as 65004;\n    run le test fixture exabgp/script x;", "is present"},
			{"no family", "ipv4 unicast", "ipv6 unicast", "is absent"},
		},
		"s4.json": {
			{"prefixes", `"fsm": "IDLE"`, `"prefixes": {}, "fsm": "IDLE"`, "holds prefixes"},
			{"disabled word", `"IDLE", "state": "down", "peer": {"address": "127.0.0.4"}`, `"DISABLED", "state": "down", "peer": {"address": "127.0.0.4"}`, "is not IDLE"},
			{"peer id", `"id": "192.0.2.2"`, `"id": "192.0.2.3"`, "has not the peer id"},
			{"a row twice", "127.0.0.3", "127.0.0.2", "no row of 127.0.0.3"},
		},
		"s4.disack": {{"error", "done", "error", "want done alone"}},
		"s4.noack": {
			{"acknowledged", "]", "]\ndone", "want the array alone"},
			{"another peer", "127.0.0.2", "127.0.0.3", "no row of 127.0.0.2"},
		},
		"s6.json": {
			{"no prefixes", `"prefixes"`, `"other"`, "holds no prefixes"},
			{"idle word", `"DISABLED"`, `"IDLE"`, "is not DISABLED"},
			{"down peer is up", `"state": "down"`, `"state": "up"`, "the row of 127.0.0.3 is not down"},
		},
		"scoped.show": {
			{"leak", "]", `, {"peer": {"address": "127.0.0.3"}}]`, "2 rows, want 1"},
			{"no array", "[", `{"a": [`, "decode"},
		},
		"scoped.denied": {{"a reason", "error", "error: no peer 127.0.0.3\nerror", "want error alone"}},
		"scoped.status": {
			{"leak", `"established"`, `"established", "neighbor 127.0.0.3 local-ip": "down"`, "shows 2 peers"},
			{"other peer", "127.0.0.2", "127.0.0.22", "want 127.0.0.2 alone"},
			{"no peers", `"peers"`, `"other"`, "names no peers"},
		},
	}
	dir := t.TempDir()
	require.Len(t, showNeighborAnswers, len(neighborTestAnswers))
	for _, answer := range showNeighborAnswers {
		accepted, found := neighborTestAnswers[answer.file]
		require.True(t, found, answer.file)
		require.NoError(t, os.WriteFile(filepath.Join(dir, answer.file), []byte(accepted+"\n"), 0o600))
		t.Run(answer.file, func(t *testing.T) {
			refuseExaBGPMutations(t, accepted, answer.judge, mutations[answer.file])
		})
	}
	require.NoError(t, showNeighborAnswersDriver(t.Context(), []string{dir}))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scoped.denied"), []byte("done\n"), 0o600))
	require.ErrorContains(t, showNeighborAnswersDriver(t.Context(), []string{dir}), "scoped.denied: want error alone")
	require.NoError(t, os.Remove(filepath.Join(dir, "s6.one")))
	require.ErrorContains(t, showNeighborAnswersDriver(t.Context(), []string{dir}), "s6.one")
	require.ErrorContains(t, showNeighborAnswersDriver(t.Context(), nil), showNeighborUsage)
}

// TestEndpointEvents pins the check of two scripts bound to one peer each.
//
// VALIDATES: the first script read one UPDATE with the segmented AS_PATH, both
// commands were acknowledged with no event before, and the second script read
// nothing but the stop.
// PREVENTS: an event of the other peer passing as an acknowledgment or a stop.
func TestEndpointEvents(t *testing.T) {
	event := `{ "type": "update", "neighbor": { "message": { "update": { "attribute": { "as-path": { "0": { "element": "as-sequence", "value": [ 65002, 65100 ] } } }, "announce": { "ipv4 unicast": { "192.0.2.1": [ { "nlri": "10.10.0.0/24" } ] } } } } } }`
	refuseExaBGPMutations(t, event, judgeEndpointEvent, []exabgpMutation{
		{"type", `"update", "neighbor"`, `"state", "neighbor"`, "type is state"},
		{"flat path", `{ "0": { "element": "as-sequence", "value": [ 65002, 65100 ] } }`, `[ 65002, 65100 ]`, "is absent"},
		{"two-octet path", "65100", "23456", "[65002, 65100]"},
		{"prefix", "10.10.0.0/24", "10.11.0.0/24", "lacks 10.10.0.0/24"},
		{"second event", event, event + "\n" + event, "2 lines, want one event"},
	})

	for _, accepted := range [][]string{nil, {""}, {"shutdown"}, {"shutdown now", ""}} {
		require.NoError(t, judgeEndpointExtra(accepted), "%q", accepted)
	}
	for _, refused := range []string{event, "neighbor 127.0.0.2 up", "shutdowns"} {
		require.ErrorContains(t, judgeEndpointExtra([]string{"shutdown", refused}), "receives nothing from")
	}

	dir := t.TempDir()
	args := make([]string, 0, 4)
	for name, content := range map[string]string{"events": event, "ack": statusDone, "other": statusDone} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o600))
	}
	for _, name := range []string{"events", "ack", "other", "extra"} {
		args = append(args, filepath.Join(dir, name))
	}
	require.NoError(t, endpointEventsDriver(t.Context(), args), "no file of later lines is no event")
	require.NoError(t, os.WriteFile(args[3], []byte(event+"\n"), 0o600))
	require.ErrorContains(t, endpointEventsDriver(t.Context(), args), "receives nothing from")
	require.NoError(t, os.WriteFile(args[2], []byte(event+"\n"), 0o600))
	require.ErrorContains(t, endpointEventsDriver(t.Context(), args), "want done alone")
	require.ErrorContains(t, endpointEventsDriver(t.Context(), args[:3]), endpointEventsUsage)
}

// TestRefusalReason pins both forms of a refused command.
//
// VALIDATES: a form is refused when it is asked for as the other, and a refusal
// needs a reason and the closing error.
// PREVENTS: an API 4 script that gets JSON, or an API 6 script that gets text.
func TestRefusalReason(t *testing.T) {
	const asJSON, asText = `{"error": "not allowed"}`, "error: not allowed"
	for shape, line := range map[string]string{renderJSON: asJSON, renderText: asText} {
		reason, err := refusalReason(shape, []string{line, "error"})
		require.NoError(t, err)
		assert.Equal(t, "not allowed", reason)
	}
	for _, tc := range []struct {
		name, shape string
		lines       []string
		cause       string
	}{
		{"text for JSON", renderJSON, []string{asText, "error"}, "decode"},
		{"JSON for text", renderText, []string{asJSON, "error"}, "does not start with"},
		{"accepted", renderJSON, []string{asJSON, "done"}, `the last line is "done"`},
		{"no reason line", renderText, []string{"error"}, "1 lines"},
		{"a line more", renderText, []string{asText, "error", "error"}, "3 lines"},
		{"empty JSON reason", renderJSON, []string{`{"error": ""}`, "error"}, "the reason is empty"},
		{"empty text reason", renderText, []string{"error: ", "error"}, "the reason is empty"},
		{"other member", renderJSON, []string{`{"answer": "error"}`, "error"}, "no error member"},
		{"flag for a reason", renderJSON, []string{`{"error": true}`, "error"}, "is no text"},
		{"unknown shape", "yaml", []string{asText, "error"}, `unknown shape "yaml"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := refusalReason(tc.shape, tc.lines)
			require.ErrorContains(t, err, tc.cause)
		})
	}
	path := filepath.Join(t.TempDir(), "refused")
	require.NoError(t, os.WriteFile(path, []byte(asJSON+"\nerror\n"), 0o600))
	require.NoError(t, refusalShapeDriver(t.Context(), []string{renderJSON, path}))
	require.ErrorContains(t, refusalShapeDriver(t.Context(), []string{path}), refusalShapeUsage)
}

// TestWrapperPIDs pins what one pid file may hold in each mode.
//
// VALIDATES: a respawn is two starts with two pids, and no respawn is one start.
// PREVENTS: a script started twice by one wrapper passing as a respawn.
func TestWrapperPIDs(t *testing.T) {
	for _, tc := range []struct {
		name, mode, content, cause string
	}{
		{"respawned", wrapperPIDsTwoDistinct, "101\n102\n", ""},
		{"kept", wrapperPIDsExactlyOne, "101\n", ""},
		{"same wrapper", wrapperPIDsTwoDistinct, "101\n101\n", "kept pid 101"},
		{"one start", wrapperPIDsTwoDistinct, "101\n", "got 1"},
		{"three starts", wrapperPIDsTwoDistinct, "101\n102\n103\n", "got 3"},
		{"restarted", wrapperPIDsExactlyOne, "101\n102\n", "got 2"},
		{"never started", wrapperPIDsExactlyOne, "\n", "got 0"},
		{"orphan", wrapperPIDsExactlyOne, "1\n", "pid 1 is no wrapper"},
		{"no pid", wrapperPIDsExactlyOne, "pid\n", "the pid"},
		{"unknown mode", "two", "101\n", `unknown mode "two"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pids")
			require.NoError(t, os.WriteFile(path, []byte(tc.content), 0o600))
			err := wrapperPIDsDriver(t.Context(), []string{tc.mode, path})
			if tc.cause == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.cause)
		})
	}
	require.ErrorContains(t, wrapperPIDsDriver(t.Context(), nil), wrapperPIDsUsage)
}
