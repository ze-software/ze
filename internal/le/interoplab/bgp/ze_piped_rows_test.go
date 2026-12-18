package bgp

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// zePipedRowsDocument writes the document Ze prints for a row command sent with
// one row-shaping pipe operation and `| json`. The rows come FIRST so a test
// that rewrites a row field with strings.Replace(..., 1) reaches the row and
// not the chain, whose operation can share a word with a row value
// (`received`).
func zePipedRowsDocument(envelope, operation, rows string) string {
	return `{"` + envelope + `":` + rows + `,"` + zePipeChainKey + `":[{"op":"` + operation + `"}]}`
}

// TestDecodeZePipedRows proves the reader takes the one document a piped row
// query prints and refuses every neighboring shape: the argument form's bare
// array, the RPC envelope with no chain, a chain that lacks the operation the
// caller relies on, and rows that are absent or null. Each refusal is a case a
// checker would otherwise read as "no rows".
func TestDecodeZePipedRows(t *testing.T) {
	type row struct {
		Prefix string `json:"prefix"`
	}
	const rows = `[{"prefix":"10.0.0.0/24"},{"prefix":"10.0.1.0/24"}]`

	// The document of `show rib bgp | best | first 10 | json`: the line as read
	// selects BGP with a `| limit`, the steps carry their arguments, and show
	// rib's counters stand beside the rows.
	live := `{"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"best"},{"op":"first","arg":"10"}],` +
		`"prefixes-total":2,"routes":` + rows + `,"routes-selected":2,"routes-total":2}`
	var got []row
	if err := decodeZePipedRows(live, zeRIBRowsKey, zePipeFirst, &got); err != nil {
		t.Fatalf("live document refused: %v", err)
	}
	if len(got) != 2 || got[0].Prefix != "10.0.0.0/24" || got[1].Prefix != "10.0.1.0/24" {
		t.Fatalf("rows = %+v", got)
	}

	// A measured answer with no row is an empty slice, never nil and never an error.
	got = nil
	if err := decodeZePipedRows(zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, `[]`), zeRIBRowsKey, zePipeReceived, &got); err != nil {
		t.Fatalf("empty rows refused: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty rows decoded to %#v, want an empty slice", got)
	}

	// The operation is found anywhere in the chain: `| received | community X`.
	chained := `{"routes":` + rows + `,"pipe":[{"op":"received"},{"arg":"65000:1","op":"community"}]}`
	if err := decodeZePipedRows(chained, zeRIBRowsKey, zePipeReceived, &got); err != nil {
		t.Fatalf("two-step chain refused: %v", err)
	}

	for name, output := range map[string]string{
		"empty output":         "",
		"null":                 "null",
		"argument-form array":  rows,
		"RPC envelope":         `{"routes":` + rows + `}`,
		"empty object":         `{}`,
		"chain without rows":   `{"pipe":[{"op":"received"}]}`,
		"null rows":            `{"routes":null,"pipe":[{"op":"received"}]}`,
		"rows are an object":   `{"routes":{},"pipe":[{"op":"received"}]}`,
		"another envelope":     zePipedRowsDocument(zePeerRowsKey, zePipeReceived, rows),
		"another operation":    zePipedRowsDocument(zeRIBRowsKey, zePipeAdvertised, rows),
		"empty chain":          `{"routes":` + rows + `,"pipe":[]}`,
		"chain is not a list":  `{"routes":` + rows + `,"pipe":"received"}`,
		"malformed":            `{"routes":` + rows,
		"wrong row type":       zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, `[42]`),
		"operation as a value": `{"routes":` + rows + `,"pipe":[{"op":"match","arg":"received"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var refused []row
			if err := decodeZePipedRows(output, zeRIBRowsKey, zePipeReceived, &refused); err == nil {
				t.Fatalf("accepted %s as the received rows document: %+v", output, refused)
			}
		})
	}

	// A `| limit` is named with its argument: the limit that selects BGP on
	// every `show rib bgp` line is no proof the caller's own limit ran.
	const limited = zePipeLimit + " " + zePipePrefix + " 10.0.0.0/24"
	both := `{"routes":` + rows + `,"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"limit","arg":"prefix 10.0.0.0/24"}]}`
	if err := decodeZePipedRows(both, zeRIBRowsKey, limited, &got); err != nil {
		t.Fatalf("named limit refused: %v", err)
	}
	protocolOnly := `{"routes":` + rows + `,"pipe":[{"op":"limit","arg":"protocol bgp"}]}`
	if err := decodeZePipedRows(protocolOnly, zeRIBRowsKey, limited, &got); err == nil {
		t.Fatal("the limit selecting BGP was read as the caller's prefix limit")
	}
}

// TestDecodeZeBGPRoutes proves the one BGP row reader takes the row bgp-rib
// writes and refuses a row that lacks a key every BGP row carries, the row of
// before child 5 of the show rib set (BGP's facts at the top) included: each
// would otherwise be skipped as another peer's row and read as "no route".
func TestDecodeZeBGPRoutes(t *testing.T) {
	const row = `{"prefix":"10.0.0.0/24","family":"ipv4/unicast","protocol":"bgp","selected":true,"next-hop":"172.30.0.3",` +
		`"hidden":false,"hidden-reason":null,"attributes":{"peer":"172.30.0.3","direction":"received","best":true}}`
	received := func(row string) string {
		return zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, `[`+row+`]`)
	}
	rows, err := decodeZeBGPRoutes(received(row), zePipeReceived)
	if err != nil {
		t.Fatalf("BGP row refused: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want one", rows)
	}
	if rows[0].Prefix != "10.0.0.0/24" || rows[0].Family != "ipv4/unicast" || rows[0].NextHop != "172.30.0.3" {
		t.Fatalf("core keys = %+v", rows[0])
	}
	if rows[0].Attributes.Peer != "172.30.0.3" || rows[0].Attributes.Direction != rpc.DirectionReceived {
		t.Fatalf("attributes = %+v", rows[0].Attributes)
	}
	if winner, err := rows[0].winner(); err != nil || !winner {
		t.Fatalf("winner = %t, %v", winner, err)
	}
	if hidden, reason, err := rows[0].exclusion(); err != nil || hidden || reason != "" {
		t.Fatalf("exclusion = %t %q, %v", hidden, reason, err)
	}

	for name, refused := range map[string]string{
		"no prefix":         strings.Replace(row, `"prefix":"10.0.0.0/24",`, "", 1),
		"no family":         strings.Replace(row, `"family":"ipv4/unicast",`, "", 1),
		"no peer":           strings.Replace(row, `"peer":"172.30.0.3",`, "", 1),
		"no direction":      strings.Replace(row, `"direction":"received",`, "", 1),
		"unknown direction": strings.Replace(row, `"received"`, `"sideways"`, 1),
		"no attributes":     `{"prefix":"10.0.0.0/24","family":"ipv4/unicast"}`,
		"facts at the top":  `{"prefix":"10.0.0.0/24","family":"ipv4/unicast","peer":"172.30.0.3","direction":"received","best":true}`,
		"null row":          `null`,
	} {
		t.Run(name, func(t *testing.T) {
			if rows, err := decodeZeBGPRoutes(received(refused), zePipeReceived); err == nil {
				t.Fatalf("accepted %s as a BGP row: %+v", refused, rows)
			}
		})
	}
	if _, err := decodeZeBGPRoutes(received(row), zePipeAdvertised); err == nil {
		t.Fatal("received rows accepted for an advertised question")
	}

	// A fact the caller asks for and the row lacks is an error, never false.
	bare, err := decodeZeBGPRoutes(received(strings.Replace(row, `,"best":true`, "", 1)), zePipeReceived)
	if err != nil {
		t.Fatalf("row without best refused: %v", err)
	}
	if _, err := bare[0].winner(); err == nil {
		t.Fatal("a row without attributes.best answered whether it won")
	}
	for name, judged := range map[string]string{
		"no hidden":            strings.Replace(row, `"hidden":false,`, "", 1),
		"null hidden":          strings.Replace(row, `"hidden":false`, `"hidden":null`, 1),
		"no hidden-reason":     strings.Replace(row, `"hidden-reason":null,`, "", 1),
		"hidden, no reason":    strings.Replace(row, `"hidden":false`, `"hidden":true`, 1),
		"reason, not hidden":   strings.Replace(row, `"hidden-reason":null`, `"hidden-reason":"next-hop-self"`, 1),
		"reason is not a text": strings.Replace(row, `"hidden-reason":null`, `"hidden-reason":1`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := decodeZeBGPRoutes(received(judged), zePipeReceived)
			if err != nil {
				t.Fatalf("row refused before its exclusion was asked: %v", err)
			}
			if hidden, reason, err := rows[0].exclusion(); err == nil {
				t.Fatalf("%s answered hidden=%t reason=%q", judged, hidden, reason)
			}
		})
	}
}
