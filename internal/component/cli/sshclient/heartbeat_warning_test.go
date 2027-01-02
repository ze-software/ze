//go:build ze_ssh

// Related: heartbeat_settings.go -- unreadableConfigWarning, unreadableConfigFix, unusableConfigWarning

package sshclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configstorage "github.com/ze-software/ze/internal/component/config/storage"
	resolvecli "github.com/ze-software/ze/internal/component/resolve/cli"
)

// TestUnreadableConfigWarning words each way in which a place for the operator's ze.conf
// can fail.
//
// VALIDATES: spec-commit-monitored AC-24: a default folder that this account has no right
// to read gives no warning. Every other failure gives one with its cause, and the fix is a
// command that works for that failure.
// PREVENTS: a warning at each login on a router whose own folder is closed, and a fix that
// fails in the same way as the read did.
func TestUnreadableConfigWarning(t *testing.T) {
	dir := t.TempDir()
	closed := filepath.Join(dir, "closed.conf")
	writeHostKeyTestFile(t, closed, "system { host laptop; }")
	require.NoError(t, os.Chmod(closed, 0))
	absent := filepath.Join(dir, "absent", "ze.conf")
	const ownFile = `ze --config-file "$HOME/ze.conf" cli`
	other := fmt.Errorf("%w: owner 0", configstorage.ErrOtherOwner)
	unsafe := fmt.Errorf("%w: mode 0755", configstorage.ErrPermissions)

	for _, tc := range []struct {
		name    string
		failure resolvecli.LocalConfigError
		problem string // empty for no warning
		fix     string
	}{
		{name: "default folder, no right", failure: resolvecli.LocalConfigError{Path: absent, Cause: syscall.EACCES}},
		{name: "default folder, operation refused", failure: resolvecli.LocalConfigError{Path: absent, Cause: syscall.EPERM}},
		{name: "default store, no right", failure: resolvecli.LocalConfigError{Path: dir, Cause: syscall.EACCES, Stored: true}},
		{name: "default store of another account", failure: resolvecli.LocalConfigError{Path: dir, Cause: other, Stored: true}},
		{
			name:    "default store of this account, wrong mode",
			failure: resolvecli.LocalConfigError{Path: dir, Cause: unsafe, Stored: true},
			problem: "the configuration store at " + dir + " cannot be read",
			fix:     "ze --config-dir '" + dir + "' doctor",
		},
		{
			name:    "one configuration in a damaged store",
			failure: resolvecli.LocalConfigError{Path: absent, Cause: errors.New("bad checksum"), Stored: true},
			problem: "the configuration store at " + absent + " cannot be read",
			fix:     "ze --config-dir '" + filepath.Dir(absent) + "' doctor",
		},
		{
			name:    "named store of another account",
			failure: resolvecli.LocalConfigError{Path: absent, Cause: other, Stored: true, Named: true},
			problem: "the configuration store at " + absent + " cannot be read",
			fix:     ownFile,
		},
		{
			name:    "named file of this account, no read bit",
			failure: resolvecli.LocalConfigError{Path: closed, Cause: syscall.EACCES, Named: true},
			problem: closed + " cannot be read",
			fix:     "chmod u+r '" + closed + "'",
		},
		{
			name:    "named file out of reach",
			failure: resolvecli.LocalConfigError{Path: absent, Cause: syscall.EACCES, Named: true},
			problem: absent + " cannot be read",
			fix:     ownFile,
		},
		{
			name:    "a folder in place of the file",
			failure: resolvecli.LocalConfigError{Path: absent, Cause: syscall.EISDIR, Named: true},
			problem: absent + " cannot be read",
			fix:     "mv '" + absent + "' '" + absent + ".old'",
		},
		{
			// It can be the configuration folder of the router, so no fix moves it.
			name:    "a folder that the operator named as the file",
			failure: resolvecli.LocalConfigError{Path: dir, Cause: syscall.EISDIR, Named: true},
			problem: dir + " cannot be read",
			fix:     "ze --config-file '" + filepath.Join(dir, "ze.conf") + "' cli",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			warning := unreadableConfigWarning(&tc.failure)
			if tc.problem == "" {
				assert.Nil(t, warning)
				return
			}
			require.NotNil(t, warning)
			assert.Equal(t, tc.problem+": Ze uses no heartbeat setting from it", warning.Problem())
			assert.Equal(t, tc.fix, warning.Fix())
			assert.Equal(t, tc.failure.Cause, warning.Unwrap())
		})
	}
}

// TestUnusableStoredConfigWarning reads a ze.conf that does not parse from the store of the
// configuration folder.
//
// VALIDATES: spec-commit-monitored AC-24: the warning names the configuration and its
// store, and the fix prints the stored text for the validator.
// PREVENTS: `ze config validate <path>` for a path at which there is no file.
func TestUnusableStoredConfigWarning(t *testing.T) {
	_, configDir := heartbeatTestEnvironment(t)
	store, err := configstorage.Create(configDir)
	require.NoError(t, err)
	require.NoError(t, store.WriteFile("ze.conf", []byte("system { ssh {"), 0o600))
	require.NoError(t, store.Close())

	heartbeat, warnings, err := operatorHeartbeatSettings()
	require.NoError(t, err)
	assert.Equal(t, OperatorHeartbeat{}, heartbeat)
	require.Len(t, warnings, 1)
	assert.Equal(t, "ze.conf in the configuration store of "+configDir+
		" is not a valid configuration: Ze uses no heartbeat setting from it", warnings[0].Problem())
	assert.Equal(t, "ze --config-dir '"+configDir+"' config cat 'ze.conf' | ze config validate -", warnings[0].Fix())
}
