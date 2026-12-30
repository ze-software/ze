package server

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: a start refused before ze served leaves its stage, cause and fix
// where the next `ze doctor` reads them, and a second refusal of the same run
// adds no entry.
// PREVENTS: a refused start that only the log of a dead process names, and one
// fault reported as two rows.
//
// MUTATION: drop the namesCauseOf guard from RecordStartRefused, and the
// record holds two entries.
func TestStartRefusedStopIsRecordedOnce(t *testing.T) {
	useLastStopStore(t)

	RecordStopCleanupLate("rib", "still draining")
	require.True(t, RecordStartRefused("load config", opererr.New("unknown keyword", "no schema defines it", "ze config validate")),
		"an effect of the stop hid its cause")
	require.False(t, RecordStartRefused("starting engine", errors.New("later effect")))

	record, found, err := ReadLastStop()
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, record.Entries, 2)
	entry := record.Entries[1]
	assert.Equal(t, LastStopStartRefused, entry.Reason)
	assert.Equal(t, CodeDoctorStartRefused, entry.Reason.Code())
	assert.Equal(t, "load config: unknown keyword. no schema defines it", entry.Detail)
	assert.Equal(t, "ze config validate", entry.Fix)
}

// VALIDATES: a more exact record of the same refusal is the only one kept.
// PREVENTS: a refused plugin module reported a second time as a refused start.
func TestStartRefusedStopYieldsToTheExactReason(t *testing.T) {
	useLastStopStore(t)

	refusal := errors.New("module does not compile")
	require.True(t, RecordRefusedSchemaStop(refusal))
	require.False(t, RecordStartRefused("external plugin schema", refusal))

	record, _, err := ReadLastStop()
	require.NoError(t, err)
	require.Len(t, record.Entries, 1)
	assert.Equal(t, LastStopSchemaRefused, record.Entries[0].Reason)
}

// VALIDATES: a daemon with no store records nothing and says so.
func TestStartRefusedStopWithNoStore(t *testing.T) {
	require.False(t, RecordStartRefused("read config", errors.New("no such file")))
}
