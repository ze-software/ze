package command

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// escapedUsageAnswer is an answer as json.Marshal encodes it upstream of the
// pipe layer: every angle bracket and ampersand already a unicode escape.
const escapedUsageAnswer = `{"commands":[{"usage":"request cache expire <id> & <more>"},{"usage":"show x"}]}`

// assertUnescaped fails when out lost the characters the payload holds.
func assertUnescaped(t *testing.T, chain, out string) {
	t.Helper()
	if !strings.Contains(out, "<id> & <more>") {
		t.Errorf("%s printed %q; want the usage as written, <id> & <more>", chain, out)
	}
	if strings.Contains(strings.ToLower(out), `\u00`) {
		t.Errorf("%s printed %q; want no unicode escape of <, > or &", chain, out)
	}
}

// TestPipeJSONKeepsAngleBracketsAndAmpersands asks whether every JSON the pipe
// layer prints keeps `<`, `>` and `&` as the characters the payload holds.
//
// VALIDATES: `| json`, `| json compact`, `| ndjson`, a row operator after
// `| json` (which re-encodes its result), and a streamed record written as
// NDJSON all print `<id>`, as the retired `--json` flags did.
// PREVENTS: encoding/json's default HTML escaping turning a usage line's
// `<id>` into a six-character unicode escape on the `| json` an operator
// reads: the bytes decode to the same string, so no parser complains.
func TestPipeJSONKeepsAngleBracketsAndAmpersands(t *testing.T) {
	chains := []struct {
		name string
		ops  []pipeOp
	}{
		{"| json", []pipeOp{{kind: pipeJSON}}},
		{"| json compact", []pipeOp{{kind: pipeJSON, arg: jsonCompact}}},
		{"| ndjson", []pipeOp{{kind: pipeNDJSON}}},
		{"| json compact | first 1", []pipeOp{{kind: pipeJSON, arg: jsonCompact}, {kind: pipeFirst, arg: "1"}}},
	}
	for _, chain := range chains {
		t.Run(chain.name, func(t *testing.T) {
			out, msg := ApplyPipes(escapedUsageAnswer, chain.ops, nil, nil)
			if msg != "" {
				t.Fatalf("%s was refused: %s", chain.name, msg)
			}
			assertUnescaped(t, chain.name, out)
		})
	}

	t.Run("streamed record as NDJSON", func(t *testing.T) {
		record := rpc.Record{Item: []byte(`{"usage":"request cache expire <id> & <more>"}`)}
		var out bytes.Buffer
		if err := writeRecordJSON(&out, record, false); err != nil {
			t.Fatalf("writeRecordJSON: %v", err)
		}
		assertUnescaped(t, "a streamed record", out.String())
	})
}
