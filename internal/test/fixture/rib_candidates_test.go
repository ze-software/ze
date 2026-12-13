// Design: docs/architecture/cli/output-and-pipes.md
// Related: rib_import_policy_fixture.go and rfc4271_prospective_readers.go

package fixture

import (
	"encoding/json"
	"strings"
	"testing"
)

// VALIDATES: Both candidate commands preserve an explicit zero tag.
// PREVENTS: Reading the filtered answer as a list or losing its path metadata.
func TestRIBCandidatesCommandShapes(t *testing.T) {
	const rows = `[{"prefix":"192.0.2.0/24","paths":[{"source":"static","tag":0}]}]`
	for command, raw := range map[string]string{
		"show rib candidates":                           rows,
		cmdShowRIBCandidatesPrefix + importJudgedPrefix: `{"data":` + rows + `,"pipe":[{"op":"limit","arg":"prefix 192.0.2.0/24"}]}`,
	} {
		got, err := decodeRIBCandidates[candidateRow](command, json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		if len(got) != 1 {
			t.Fatalf("%s returned %d rows", command, len(got))
		}
		path, found := candidatePathOf(got[0], protocolStatic)
		if !found {
			t.Fatalf("%s lost the static path", command)
		}
		if path.Tag == nil {
			t.Fatalf("%s omitted the tag", command)
		}
		if *path.Tag != 0 {
			t.Fatalf("%s returned tag %d", command, *path.Tag)
		}
	}
}

// VALIDATES: Only an explicit empty array for the requested prefix proves absence.
// PREVENTS: A missing data field or a misplaced selector passing a withdrawal check.
func TestRIBCandidatesAbsence(t *testing.T) {
	const pipe = `"pipe":[{"op":"limit","arg":"prefix 192.0.2.0/24"}]`
	const command = cmdShowRIBCandidatesPrefix + importJudgedPrefix
	rows, err := decodeRIBCandidates[candidateRow](command, json.RawMessage(`{"data":[],`+pipe+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("empty data returned %d rows", len(rows))
	}
	for _, raw := range []string{
		"", "null", "[]", `{"data":[]}`, `{` + pipe + `}`, `{"data":null,` + pipe + `}`,
		`{"data":{},` + pipe + `}`, `{"data":[],"pipe":[]}`,
		`{"data":[],"pipe":[{"op":"limit","arg":"prefix 198.51.100.0/24"}]}`,
		`{"data":[],"pipe":[{"op":"where","arg":"prefix 192.0.2.0/24"}]}`,
	} {
		if _, err := decodeRIBCandidates[candidateRow](command, json.RawMessage(raw)); err == nil {
			t.Errorf("accepted %q as proof of absence", raw)
		}
	}
}

// VALIDATES: The received view ties each peer and prefix to its BGP attributes.
// PREVENTS: Accepting the right route with a changed wire attribute.
func TestProspectiveReceivedAttributes(t *testing.T) {
	const raw = `{"pipe":[{"op":"received"}],"routes":[{"prefix":"192.0.2.0/24","peer":"127.0.0.2",
		"attributes":{"next-hop":"198.18.230.3","local-preference":{"value":200},"origin":{"value":"igp"},"as-path":{"value":[65002]}}}]}`
	expected := map[string]rfc4271ProspectiveReceivedPath{
		importJudgedPrefix: {Peer: rfc4271NextHopPeerA, NextHop: rfc4271NextHopDirect, Preference: 200},
	}
	if err := checkProspectiveReceived(json.RawMessage(raw), expected); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{
		"192.0.2.0":          "192.0.3.0",
		rfc4271NextHopPeerA:  rfc4271NextHopPeerB,
		rfc4271NextHopDirect: "198.18.230.4",
		"200":                "100",
		"igp":                "egp",
		"65002":              "65003",
		"attributes":         "other",
	} {
		if err := checkProspectiveReceived(json.RawMessage(strings.Replace(raw, from, to, 1)), expected); err == nil {
			t.Errorf("accepted %q changed to %q", from, to)
		}
	}
}
