// Design: docs/architecture/testing/interop.md -- reading Ze's peer rows in a check.
// Related: ze_piped_rows.go -- decodeZePipedRows, which reads the limited form.
package bgp

import (
	"encoding/json"
	"fmt"
	"strings"
)

// zePeerRowsKey is where the pipe layer puts a list answer it records a chain
// beside (command.injectPipeMeta, docs/architecture/api/json-format.md).
const zePeerRowsKey = "data"

// decodeZePeerRows decodes the peer rows of Ze's `show bgp peer` JSON answer
// into rows of T.
//
// The command answers the rows themselves, a JSON list (handleBgpPeers), and
// that is what bare `show bgp peer` prints. A `| limit peer <address>` makes
// the pipe layer record the chain beside the list, which has no place for the
// key, so the answer becomes {"data":[...],"pipe":[{"op":"limit",...}]}; that
// form is read by decodeZePipedRows, which refuses it unless `| limit` is in
// the recorded chain. Any other shape (the retired {"peers":[...]} record
// included) is refused rather than read as an answer that holds no peer.
func decodeZePeerRows[T any](output string) ([]T, error) {
	body := strings.TrimSpace(output)
	var rows []T
	if strings.HasPrefix(body, "[") {
		if err := json.Unmarshal([]byte(body), &rows); err != nil {
			return nil, fmt.Errorf("ze peer rows are not a JSON list of rows: %w", err)
		}
		return rows, nil
	}
	if err := decodeZePipedRows(body, zePeerRowsKey, zePipeLimit, &rows); err != nil {
		return nil, fmt.Errorf("ze peer answer is neither a list of peer rows nor a | limit envelope of them: %w", err)
	}
	return rows, nil
}
