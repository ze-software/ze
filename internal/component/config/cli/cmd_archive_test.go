package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestCmdArchive_NoArgs verifies error when no arguments are provided.
//
// VALIDATES: Missing arguments produces usage error.
// PREVENTS: Panic or confusing error on missing argument.
func TestCmdArchive_NoArgs(t *testing.T) {
	code := cmdArchiveImpl([]string{})
	assert.Equal(t, exitError, code)
}

// TestCmdArchive_RefusesAConfigFile verifies a config file after the archive
// name is refused before the daemon is asked.
//
// VALIDATES: `ze config archive local test.conf` exits 2, names the unused
// argument, ends with the command that archives, and never reaches the
// credential lookup.
// PREVENTS: the file argument ignored while the daemon archives its own config
// and the command reports success.
func TestCmdArchive_RefusesAConfigFile(t *testing.T) {
	code, stderr := captureStderr(t, func() int { return cmdArchiveImpl([]string{"local", "test.conf"}) })
	assert.Equal(t, exitError, code)
	assert.Contains(t, stderr, `"test.conf" is not used`)
	assert.Contains(t, stderr, "\nfix: ze config archive local\n")
	assert.NotContains(t, stderr, "no credentials", "the refusal comes before the daemon is asked")
}

// TestCmdArchive_NoDaemon verifies error when daemon is not running.
//
// VALIDATES: Archive command fails gracefully when daemon is unreachable.
// PREVENTS: Panic or hang when daemon is not running.
func TestCmdArchive_NoDaemon(t *testing.T) {
	t.Setenv("ze_ssh_port", "19999")
	code := cmdArchiveImpl([]string{"backup"})
	assert.Equal(t, exitError, code)
}
