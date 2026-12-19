// Design: docs/functional-tests.md -- process orchestration, steps that read several daemon answers together
// Related: live_answer_fixture.go -- the claims under test
// Related: diag_correlation_fixture.go -- the reload and watchdog decisions under test
// Related: diag_drift_fixture.go -- the archive and bad header decisions under test
// Related: subsystem_list_check_fixture.go -- the row decisions under test

package fixture

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the first claim that does not hold is the one reported, with the
// command and the answer.
func TestLiveAnswerRequire(t *testing.T) {
	answer := &liveAnswer{command: "show x", stdout: "the answer"}
	require.NoError(t, answer.require(liveClaim{"first", true}, liveClaim{"second", true}))
	err := answer.require(liveClaim{"first", true}, liveClaim{"second", false}, liveClaim{"third", false})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "second")
	assert.NotContains(t, err.Error(), "third")
	assert.Contains(t, err.Error(), "show x")
	assert.Contains(t, err.Error(), "the answer")
}

// VALIDATES: a refusal needs the failure status and every text.
// PREVENTS: a check that accepts either one.
func TestLiveAnswerRefused(t *testing.T) {
	refusal := &liveAnswer{code: 1, stderr: `plugin "ghost" is not running`}
	require.NoError(t, refusal.refused("ghost", "not running"))
	assert.Error(t, refusal.refused("ghost", "fix:"), "a text is missing")
	served := &liveAnswer{code: 0, stdout: "ghost"}
	assert.Error(t, served.refused("ghost"), "the command succeeded")
}

// VALIDATES: an absent field is neither zero nor false.
func TestIsValue(t *testing.T) {
	zero := 0
	assert.True(t, isValue(&zero, 0))
	assert.False(t, isValue(&zero, 1))
	assert.False(t, isValue[int](nil, 0))
}

// VALIDATES: the good rows answer the external pid, and each wrong row fails.
func TestJudgeSubsystemRows(t *testing.T) {
	judge := func(t *testing.T, rows string) (int, error) {
		t.Helper()
		var list subsystemListRows
		require.NoError(t, json.Unmarshal([]byte(`{"subsystems":[`+rows+`]}`), &list))
		return judgeSubsystemRows(&liveAnswer{command: subsystemListCommand, stdout: rows}, &list)
	}
	inside := `{"name":"in-hostname","stage":"Running","running":true,"command-count":0,"process-mode":"internal"`
	separate := `{"name":"my-ddos","stage":"Running","running":true,"command-count":2,"process-mode":"external"`
	pid, err := judge(t, inside+`},`+separate+`,"pid":4242}`)
	require.NoError(t, err)
	assert.Equal(t, 4242, pid)

	for name, rows := range map[string]string{
		"a pid on the internal row":      inside + `,"pid":7},` + separate + `,"pid":4242}`,
		"a null pid on the internal row": inside + `,"pid":null},` + separate + `,"pid":4242}`,
		"no pid on the external row":     inside + `},` + separate + `}`,
		"a zero pid":                     inside + `},` + separate + `,"pid":0}`,
		"a text pid":                     inside + `},` + separate + `,"pid":"4242"}`,
		"no external row":                inside + `}`,
		"no internal row":                separate + `,"pid":4242}`,
	} {
		_, err := judge(t, rows)
		assert.Error(t, err, name)
	}
}

// VALIDATES: this process is live, and a pid that has exited is not.
func TestRequireLiveProcess(t *testing.T) {
	require.NoError(t, requireLiveProcess(os.Getpid()))
	assert.Error(t, requireLiveProcess(exitedPID(t)))
}

// VALIDATES: a probe is healthy only when it is listed and says it has not
// stalled.
func TestDiagWatchdogHealthy(t *testing.T) {
	var watchdog diagWatchdog
	require.NoError(t, json.Unmarshal([]byte(
		`{"probes":[{"name":"good","stalled":false},{"name":"bad","stalled":true},{"name":"silent"}]}`), &watchdog))
	assert.True(t, watchdog.healthy("good"))
	assert.False(t, watchdog.healthy("bad"))
	assert.False(t, watchdog.healthy("silent"), "a probe that says nothing")
	assert.False(t, watchdog.healthy("absent"))
}

// VALIDATES: a history entry is the reload it should be only with every field.
func TestDiagReloadEntryRecords(t *testing.T) {
	answer := &liveAnswer{command: diagReloadHistory}
	judge := func(t *testing.T, text string) error {
		t.Helper()
		var entry diagReloadEntry
		require.NoError(t, json.Unmarshal([]byte(text), &entry))
		return answer.require(entry.records(1, dynReloadOutcomeOK, "op-1")...)
	}
	require.NoError(t, judge(t, `{"generation":1,"operation-id":"op-1","trigger":"t","outcome":"applied","duration-ms":0}`))
	for _, text := range []string{
		`{"generation":2,"operation-id":"op-1","trigger":"t","outcome":"applied","duration-ms":0}`,
		`{"generation":1,"operation-id":"op-2","trigger":"t","outcome":"applied","duration-ms":0}`,
		`{"generation":1,"operation-id":"op-1","outcome":"applied","duration-ms":0}`,
		`{"generation":1,"operation-id":"op-1","trigger":"t","outcome":"failed","duration-ms":0}`,
		`{"generation":1,"operation-id":"op-1","trigger":"t","outcome":"applied"}`,
	} {
		assert.Error(t, judge(t, text), text)
	}
}

// VALIDATES: a selection with no row, or with one row of another operation, is
// not the rows of the operation.
func TestDiagOperationRows(t *testing.T) {
	judge := func(text string) bool {
		var rows diagOperationRows
		require.NoError(t, json.Unmarshal([]byte(text), &rows))
		return rows.allOf("op-1")
	}
	assert.True(t, judge(`{"entries":[{"operation-id":"op-1"},{"operation-id":"op-1"}]}`))
	assert.False(t, judge(`{"entries":[]}`))
	assert.False(t, judge(`{"entries":[{"operation-id":"op-1"},{"operation-id":"op-2"}]}`))

	rows := []map[string]any{{diagOperationKey: "op-1"}, {}, {diagOperationKey: "op-2"}}
	assert.Equal(t, rows[:1], diagHeldRows(rows, "op-1"))
	assert.Empty(t, diagHeldRows(rows, "op-3"))
}

// VALIDATES: an archive passes only with each module collected and no error.
func TestDiagArchiveCollected(t *testing.T) {
	judge := func(text string) error {
		var archive diagArchive
		require.NoError(t, json.Unmarshal([]byte(text), &archive))
		return archive.collected("daemon", []string{"drift", "health"})
	}
	require.NoError(t, judge(`{"modules":{"drift":{"collected":true},"health":{"collected":true}}}`))
	assert.Error(t, judge(`{"modules":{"drift":{"collected":true}}}`), "a module is absent")
	assert.Error(t, judge(`{"modules":{"drift":{"collected":true},"health":{"collected":false}}}`), "not collected")
	assert.Error(t, judge(`{"modules":{"drift":{"collected":true},"health":{"collected":true,"error":"boom"}}}`), "an error")
}

// VALIDATES: the step sends the 19 octets of the bad header, and returns once
// the listener closes.
func TestDiagSendBadHeader(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close() //nolint:errcheck // the test is over
	received := make(chan []byte, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			received <- nil
			return
		}
		header := make([]byte, 19)
		_, _ = io.ReadFull(conn, header) //nolint:errcheck // a short read differs from the header below
		conn.Close()                     //nolint:errcheck,gosec // the close is what the step waits for
		received <- header
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	require.NoError(t, diagSendBadHeader(t.Context(), port))
	assert.Equal(t, diagBadHeader, <-received)
	assert.Len(t, diagBadHeader, 19)
}
