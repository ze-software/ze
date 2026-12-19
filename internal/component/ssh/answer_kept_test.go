// Design: docs/architecture/api/ipc_protocol.md -- SSH exec channel, the answer a failed command keeps.

package ssh

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/storage"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// TestARepairWithBrokenHistoryKeepsItsReportOverTheExecChannel: the report of
// a salvage reaches the operator when its history stays broken. Method: the
// repair's own producer (the one `request data repair` and `request config
// artifact repair` share) grades a skipped entry beside a history pointer
// nothing can repair, then a report too large to send; each answer is read
// over a real SSH connection by the client `ze cli` uses.
//
// VALIDATES: the client's body holds the report as JSON, its message is the
// error, its warnings name what the salvage lacks, the terminator counts one
// document, and the verdict is rpc.VerdictAborted: refused, and what arrived
// is real.
// PREVENTS: the exec channel printing the error alone, while
// docs/guide/command-reference.md says the command fails and keeps the result.
// Without KeepAnswerBesideError in the producer, or without its reader in
// writeExecRefusedAnswer, the body is empty.
func TestARepairWithBrokenHistoryKeepsItsReportOverTheExecChannel(t *testing.T) {
	report := &zefs.RepairReport{
		Recovered: []string{"meta/test/kept"}, RecoveredCount: 1,
		Skipped:      []zefs.EntryStatus{{Key: "meta/test/lost", Status: "crc-mismatch", Error: "checksum"}},
		SkippedCount: 1,
	}
	broken := storage.HistoryFinding{
		Kind: storage.HistoryDanglingPointer, Key: "meta/config/router.conf/active",
		Severity: storage.HistorySeverityError, Detail: "active version does not resolve",
	}
	oversized := broken
	oversized.Detail = strings.Repeat("x", rpc.MaxMessageSize+1)

	cases := []struct {
		name     string
		finding  storage.HistoryFinding
		warnings string
		field    string
		want     any
	}{
		{"the complete report", broken, "1 entries did not read and are not in the salvage", "recovered", float64(1)},
		{"a report too large to send", oversized, "", "salvage-written", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stated string
			srv := answerServer(t, func(string) (*plugin.Response, error) {
				response := storagecli.ArtifactRepairAnswer("salvage", report, []storage.HistoryFinding{tc.finding})
				stated = response.Error
				return response, nil
			})

			var body strings.Builder
			answer, err := sshclient.ExecCommandStream(answerCredentials(t, srv), "request config artifact repair | json compact", &body)
			require.Error(t, err)
			assert.Equal(t, stated, err.Error())
			assert.Equal(t, tc.warnings, answer.Warnings)
			assert.Equal(t, uint64(1), answer.Count, "the terminator does not count the report the channel wrote")
			assert.Equal(t, rpc.VerdictAborted, answer.Verdict)

			require.NotEmpty(t, body.String(), "the report beside the error was not written on stdout")
			var document map[string]any
			require.NoError(t, json.Unmarshal([]byte(body.String()), &document))
			assert.Equal(t, tc.want, document[tc.field])
			assert.Equal(t, "salvage", document["artifact"])
		})
	}
}
