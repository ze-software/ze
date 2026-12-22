// Design: docs/architecture/host/inventory.md -- runtime FD limit adjustment
// Related: set_fd_linux.go -- handleSetSystemFD

//go:build linux

package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/plugins/host-cmd/yang" // Registers ze-host-set-cmd.
)

// cmdSetSystemFD is the command whose limit leaf handleSetSystemFD reads.
const cmdSetSystemFD = "set system file-descriptors"

// TestSetSystemFDRequiresItsLimit proves the model refuses the command without
// a limit, so help and completion show the argument as required.
//
// VALIDATES: the limit leaf is mandatory in ze-host-set-cmd.
// PREVENTS: the usage line `[limit <limit|max>]`, whose short form refuses.
func TestSetSystemFDRequiresItsLimit(t *testing.T) {
	_, err := command.ValidateModelArgs(cmdSetSystemFD, nil, nil)
	var missing *command.MissingArgumentError
	require.ErrorAs(t, err, &missing)
	assert.Equal(t, leafFDLimit, missing.Leaf)
}

// TestSetSystemFDReadsTheLimitByName proves the handler reads the value of the
// limit leaf however it was typed.
//
// VALIDATES: `limit 0` and `0` are both refused for the value 0.
// PREVENTS: the keyword being read as the value, which refused every keyed
// form with "invalid limit: limit".
// Method: the refused value 0, so no test run changes the process's own limit.
func TestSetSystemFDReadsTheLimitByName(t *testing.T) {
	for _, words := range [][]string{{"0"}, {leafFDLimit, "0"}} {
		validated, err := command.ValidateModelArgs(cmdSetSystemFD, words, nil)
		require.NoError(t, err, "%q", words)
		resp, err := handleSetSystemFD(nil, validated)
		require.NoError(t, err, "%q", words)
		assert.Equal(t, plugin.StatusError, resp.Status, "%q", words)
		assert.Contains(t, resp.Error, "invalid limit: 0\n", "%q", words)
	}
}
