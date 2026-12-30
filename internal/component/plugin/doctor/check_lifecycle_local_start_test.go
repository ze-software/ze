package doctor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: `ze doctor`, run after a refused start, names the time, the
// cause and the fix under the code of the log line.
// PREVENTS: a bad setting reported as a plugin failure, and a log line whose
// code no doctor check answers for.
//
// MUTATION: drop the LastStopStartRefused case of fatalStopRows, and the row
// carries doctor-plugin-fatal-stop.
func TestStartRefusedRowNamesTheCodeTheCauseAndTheFix(t *testing.T) {
	at := time.Date(2026, 12, 30, 9, 30, 0, 0, time.UTC)
	rows := fatalStopRows(&server.LastStop{Entries: []server.LastStopEntry{
		{Reason: server.LastStopStartRefused, Time: at, Detail: "load config: unknown keyword", Fix: "ze config validate"},
		{Reason: server.LastStopStartRefused, Time: at, Detail: "no fix kept"},
	}})
	require.Len(t, rows, 2)
	assert.Equal(t, server.CodeDoctorStartRefused, rows[0].Code)
	assert.Equal(t, diagnostic.SeverityError, rows[0].Severity)
	assert.Equal(t, "ze refused to start at 2026-12-30T09:30:00Z: load config: unknown keyword", rows[0].Message)
	assert.Equal(t, "ze config validate", rows[0].Fix)
	assert.Equal(t, "journalctl -u ze --until 2026-12-30T09:30:00Z", rows[1].Fix)
}

// VALIDATES: the stored spelling reads back as the same reason.
// PREVENTS: an entry the decoder refuses, which would hide every row.
func TestStartRefusedReasonRoundTrips(t *testing.T) {
	text, err := server.LastStopStartRefused.MarshalText()
	require.NoError(t, err)
	assert.Equal(t, "start-refused", string(text))
	var reason server.LastStopReason
	require.NoError(t, reason.UnmarshalText(text))
	assert.Equal(t, server.LastStopStartRefused, reason)
}
