// Design: docs/architecture/api/ipc_protocol.md -- SSH exec channel: the envelope scalars of a streamed answer
// Related: answer.go -- writeExecRecordsWithOptions, execRecordWalk.scalars

package ssh

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// streamedRIBRoutes is past the buffering window, so the answer is streamed.
const streamedRIBRoutes = rpc.AnswerBufferThreshold + 44

// streamedRIBAnswer is the answer of `show rib bgp` as it leaves the engine's
// provider forward: routes rows under the routes envelope, the last one a path
// to the first prefix that is not selected, and the three counters once the
// walk has ended. The counters are read off the rows the walk handed over, so
// a walk the exec channel left undrained counts short. The finisher that
// derives them in the daemon is proven where it runs
// (TestShowRibFinisherCountsStreamedBGPAnswer). failure, when stated, is what
// the producer reports after its last row.
func streamedRIBAnswer(routes int, failure string) *plugin.Response {
	response := &plugin.Response{Status: plugin.StatusDone}
	walked := 0
	response.Data = plugin.Records{
		Key: "routes",
		Rows: func(yield func(rpc.RowRecord) bool) {
			var row rpc.RawRow
			for n := range routes {
				prefix, selected := n, true
				if n == routes-1 {
					prefix, selected = 0, false
				}
				row = fmt.Appendf(row[:0], `{"prefix":"10.%d.%d.0/24","protocol":"bgp","selected":%t}`, prefix/256, prefix%256, selected)
				walked++
				if !yield(rpc.RowRecord{Item: &row}) {
					return
				}
			}
			response.Error = failure
		},
		Scalars: func() []rpc.EnvelopeScalar {
			return []rpc.EnvelopeScalar{
				{Key: "routes-total", Value: json.RawMessage(strconv.Itoa(walked))},
				{Key: "prefixes-total", Value: json.RawMessage(strconv.Itoa(walked - 1))},
				{Key: "routes-selected", Value: json.RawMessage(strconv.Itoa(walked - 1))},
			}
		},
	}
	return response
}

// streamRIB runs line as `ze cli` does, over a real SSH exec channel, and
// returns what the operator reads.
func streamRIB(t *testing.T, line, failure string) (string, sshclient.Answer, error) {
	t.Helper()
	srv := answerServer(t, func(string) (*plugin.Response, error) {
		return streamedRIBAnswer(streamedRIBRoutes, failure), nil
	})
	var body strings.Builder
	answer, err := sshclient.ExecCommandStream(answerCredentials(t, srv), line, &body)
	return strings.TrimSpace(body.String()), answer, err
}

// TestCLIStreamedShowRibBGPCarriesCounters asks what an operator reads of the
// counters of a `show rib bgp` answer long enough to be streamed.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3, C-10, R-11 -- the three counters
// stand beside `routes` in `| json`, above the rows in `| text`, and on the
// last line of `| ndjson`; they count every row of the answer under
// `| first 5`, because the exec channel drains the walk; the terminator counts
// the rows alone; and an answer whose producer failed states none.
// PREVENTS: `ze cli` showing the counters of a short answer and dropping them
// from a long one, and a count of the rows that arrived read as the whole.
func TestCLIStreamedShowRibBGPCarriesCounters(t *testing.T) {
	type counters struct {
		Routes   []json.RawMessage `json:"routes"`
		Total    *int              `json:"routes-total"`
		Prefixes *int              `json:"prefixes-total"`
		Selected *int              `json:"routes-selected"`
	}
	total, distinct := streamedRIBRoutes, streamedRIBRoutes-1

	for line, rows := range map[string]int{
		"show rib bgp | json":           streamedRIBRoutes,
		"show rib bgp | first 5 | json": 5,
	} {
		t.Run(line, func(t *testing.T) {
			body, answer, err := streamRIB(t, line, "")
			require.NoError(t, err)
			var got counters
			require.NoError(t, json.Unmarshal([]byte(body), &got), "%.200s", body)
			assert.Len(t, got.Routes, rows)
			assert.Equal(t, &total, got.Total, "routes-total")
			assert.Equal(t, &distinct, got.Prefixes, "prefixes-total")
			assert.Equal(t, &distinct, got.Selected, "routes-selected")
			assert.Equal(t, uint64(rows), answer.Count, "a counter is not a record")
			assert.Equal(t, rpc.VerdictDone, answer.Verdict)
		})
	}

	t.Run("show rib bgp | text", func(t *testing.T) {
		body, _, err := streamRIB(t, "show rib bgp | text", "")
		require.NoError(t, err)
		for key, value := range map[string]int{"routes-total": total, "prefixes-total": distinct, "routes-selected": distinct} {
			assert.Regexp(t, `(?m)^\s*`+key+`\s+`+strconv.Itoa(value)+`\s*$`, body)
		}
	})

	t.Run("show rib bgp | ndjson", func(t *testing.T) {
		body, answer, err := streamRIB(t, "show rib bgp | ndjson", "")
		require.NoError(t, err)
		lines := strings.Split(body, "\n")
		require.Len(t, lines, streamedRIBRoutes+1)
		assert.Equal(t, `{"prefixes-total":299,"routes-selected":299,"routes-total":300}`, lines[streamedRIBRoutes])
		assert.Equal(t, uint64(streamedRIBRoutes), answer.Count)
	})

	for _, line := range []string{"show rib bgp | json", "show rib bgp | ndjson"} {
		t.Run(line+", failed after its rows", func(t *testing.T) {
			const failure = "the RIB walk stopped before its last peer"
			body, answer, err := streamRIB(t, line, failure)
			require.EqualError(t, err, failure)
			assert.Equal(t, rpc.VerdictAborted, answer.Verdict)
			assert.Contains(t, body, "10.0.1.0/24", "the rows that arrived are real")
			assert.NotContains(t, body, "routes-total")
			assert.NotContains(t, body, "prefixes-total")
			assert.NotContains(t, body, "routes-selected")
		})
	}
}
