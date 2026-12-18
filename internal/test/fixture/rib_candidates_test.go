// Design: docs/architecture/cli/output-and-pipes.md
// Related: rib_import_policy_fixture.go and rfc4271_prospective_readers.go

package fixture

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// ribTestRow is a complete show rib row of 192.0.2.0/24 from static instance
// 0, with an explicit zero tag; ribTestRowWith replaces one of its keys.
const ribTestRow = `{"prefix":"192.0.2.0/24","family":"ipv4/unicast","protocol":"static","selected":true,` +
	`"next-hop":"198.51.100.1","interface":null,"distance":10,"metric":0,"age":null,"table":"default",` +
	`"route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":0,"tag":0}}`

// ribTestRowWith answers ribTestRow with old replaced by replacement, failing
// the test when old is not in it, so a case can never test the unchanged row.
func ribTestRowWith(t *testing.T, old, replacement string) string {
	t.Helper()
	if !strings.Contains(ribTestRow, old) {
		t.Fatalf("ribTestRow holds no %q", old)
	}
	return strings.Replace(ribTestRow, old, replacement, 1)
}

// ribTestAnswer answers the routes envelope of rows, with the pipe metadata
// pipe ("" for none).
func ribTestAnswer(pipe string, rows ...string) string {
	answer := `{"routes":[` + strings.Join(rows, ",") + `],"routes-total":` + strconv.Itoa(len(rows)) +
		`,"prefixes-total":1,"routes-selected":1`
	if pipe != "" {
		answer += `,"pipe":` + pipe
	}
	return answer + `}`
}

// ribTestExactPipe is the pipe metadata of `show rib | limit exact 192.0.2.0/24`.
const ribTestExactPipe = `[{"op":"limit","arg":"exact 192.0.2.0/24"}]`

// VALIDATES: Both show rib lines the fixtures read preserve an explicit zero tag.
// PREVENTS: Reading the filtered answer without its pipe metadata or losing its path metadata.
func TestRIBCandidatesCommandShapes(t *testing.T) {
	for command, raw := range map[string]string{
		cmdShowRIB:                           ribTestAnswer("", ribTestRow),
		cmdShowRIBExact + importJudgedPrefix: ribTestAnswer(ribTestExactPipe, ribTestRow),
	} {
		got, err := ribCandidatesOf(command, json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		if len(got) != 1 {
			t.Fatalf("%s returned %d prefixes", command, len(got))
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

// VALIDATES: Only an explicit empty routes list for the requested prefix proves absence.
// PREVENTS: A missing routes list or a misplaced selector passing a withdrawal check.
func TestRIBCandidatesAbsence(t *testing.T) {
	const command = cmdShowRIBExact + importJudgedPrefix
	rows, err := ribCandidatesOf(command, json.RawMessage(ribTestAnswer(ribTestExactPipe)))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("empty routes returned %d prefixes", len(rows))
	}
	const pipe = `"pipe":` + ribTestExactPipe
	for _, raw := range []string{
		"", "null", "[]", `{"routes":[],"routes-total":0}`, `{"routes-total":0,` + pipe + `}`,
		`{"routes":null,"routes-total":0,` + pipe + `}`, `{"routes":{},"routes-total":0,` + pipe + `}`,
		`{"routes":[],` + pipe + `}`, `{"routes":[],"routes-total":1,` + pipe + `}`,
		`{"routes":[],"routes-total":0,"pipe":[]}`,
		`{"routes":[],"routes-total":0,"pipe":[{"op":"limit","arg":"exact 198.51.100.0/24"}]}`,
		`{"routes":[],"routes-total":0,"pipe":[{"op":"where","arg":"exact 192.0.2.0/24"}]}`,
		`{"data":[],` + pipe + `}`,
	} {
		if _, err := ribCandidatesOf(command, json.RawMessage(raw)); err == nil {
			t.Errorf("accepted %q as proof of absence", raw)
		}
	}
}

// VALIDATES: An answer the line did not shape, or a row missing a key every
// system RIB row carries, is refused rather than read.
// PREVENTS: A zero value standing in for an omitted key, or a row of another
// prefix or an unselected row passing as the line's answer.
func TestShowRIBRefusesUnshapedAnswers(t *testing.T) {
	other := ribTestRowWith(t, `"prefix":"192.0.2.0/24"`, `"prefix":"198.51.100.0/24"`)
	unselected := ribTestRowWith(t, `"selected":true`, `"selected":false`)
	for name, check := range map[string]struct{ command, raw string }{
		"bare line with pipe metadata": {cmdShowRIB, ribTestAnswer(ribTestExactPipe, ribTestRow)},
		"exact keeps another prefix":   {cmdShowRIBExact + importJudgedPrefix, ribTestAnswer(ribTestExactPipe, ribTestRow, other)},
		"best keeps an unselected row": {cmdShowRIBBest, ribTestAnswer("", unselected)},
		"unknown line":                 {cmdShowRIBNHops, ribTestAnswer("", ribTestRow)},
		"row without selected":         {cmdShowRIB, ribTestAnswer("", ribTestRowWith(t, `"selected":true,`, ""))},
		"row without hidden":           {cmdShowRIB, ribTestAnswer("", ribTestRowWith(t, `"hidden":false,`, ""))},
		"row without metric":           {cmdShowRIB, ribTestAnswer("", ribTestRowWith(t, `"metric":0,`, ""))},
		"row with null distance":       {cmdShowRIB, ribTestAnswer("", ribTestRowWith(t, `"distance":10`, `"distance":null`))},
		"row without protocol":         {cmdShowRIB, ribTestAnswer("", ribTestRowWith(t, `"protocol":"static",`, ""))},
		"row without instance":         {cmdShowRIB, ribTestAnswer("", ribTestRowWith(t, `"instance":0,`, ""))},
		"prefix rows not contiguous":   {cmdShowRIB, ribTestAnswer("", ribTestRow, other, ribTestRow)},
	} {
		if _, err := ribCandidatesOf(check.command, json.RawMessage(check.raw)); err == nil {
			t.Errorf("%s: accepted %s", name, check.raw)
		}
	}
}

// VALIDATES: The rows of one protocol instance gather into one path whose
// next hop is its first row's, selected when any of its rows is; a
// hidden-reason that only repeats hidden-by names no chain.
// PREVENTS: An equal-cost path read as several paths, or a role read as a chain name.
func TestRIBCandidatesGatherPaths(t *testing.T) {
	second := ribTestRowWith(t, `"next-hop":"198.51.100.1"`, `"next-hop":"198.51.100.2"`)
	second = strings.Replace(second, `"selected":true`, `"selected":false`, 1)
	hidden := strings.NewReplacer(`"protocol":"static"`, `"protocol":"bgp"`, `"selected":true`, `"selected":false`,
		`"hidden":false`, `"hidden":true`, `"hidden-reason":null`, `"hidden-reason":"central"`,
		`"instance":0,`, `"instance":0,"hidden-by":"central",`).Replace(ribTestRow)
	got, err := ribCandidatesOf(cmdShowRIB, json.RawMessage(ribTestAnswer("", ribTestRow, second, hidden)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("returned %d prefixes, want one", len(got))
	}
	if len(got[0].Paths) != 2 {
		t.Fatalf("returned %d paths, want the static and the bgp one: %+v", len(got[0].Paths), got[0].Paths)
	}
	static, _ := candidatePathOf(got[0], protocolStatic)
	if static.NextHop != "198.51.100.1" {
		t.Errorf("static path next hop %q, want its first row's", static.NextHop)
	}
	if !static.Selected {
		t.Error("static path is not selected though its first row is")
	}
	bgp, _ := candidatePathOf(got[0], importSourceBGP)
	if !bgp.Hidden {
		t.Error("bgp path is not hidden")
	}
	if bgp.HiddenBy != importHiddenCentral {
		t.Errorf("bgp path hidden by %q, want central", bgp.HiddenBy)
	}
	if bgp.Chain != "" {
		t.Errorf("bgp path names chain %q where hidden-reason only repeats hidden-by", bgp.Chain)
	}
}

// VALIDATES: The received view ties each peer and prefix to its BGP attributes.
// PREVENTS: Accepting the right route with a changed wire attribute.
func TestProspectiveReceivedAttributes(t *testing.T) {
	const raw = `{"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"received"}],"routes":[{"prefix":"192.0.2.0/24","next-hop":"198.18.230.3",
		"attributes":{"peer":"127.0.0.2","local-preference":{"value":200},"origin":{"value":"igp"},"as-path":{"value":[65002]}}}]}`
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
