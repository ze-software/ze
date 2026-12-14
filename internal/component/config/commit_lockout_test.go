// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard tests
// Related: commit_lockout.go -- CheckCommitLockoutContent

package config_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	_ "github.com/ze-software/ze/internal/component/ssh/yang"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: AC-19 -- CheckCommitLockoutContent parses hierarchical and set
// formats, enforces direct and group-only lockout checks, falls back to the
// full YANG schema when given a partial schema, and fails closed on parse error.
// PREVENTS: config-text commit surfaces bypassing the guard via format or
// partial-schema blind spots.
func TestCheckCommitLockoutContent(t *testing.T) {
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "198.51.100.7:50123", false, true)

	t.Run("hierarchical direct lockout refused", func(t *testing.T) {
		cand := "environment {\n\tssh {\n\t\tallow-from [ 192.0.2.1 ];\n\t}\n}\n"
		err := config.CheckCommitLockoutContent(origin, nil, "", cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.Contains(t, err.Error(), "ssh")
	})

	t.Run("set format group-only lockout refused", func(t *testing.T) {
		prev := "set policy address-group ops cidr 198.51.100.0/24\nset environment ssh allow-from @ops\n"
		cand := "set policy address-group ops cidr 192.0.2.0/24\nset environment ssh allow-from @ops\n"
		err := config.CheckCommitLockoutContent(origin, nil, prev, cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
		assert.NoError(t, config.CheckCommitLockoutContent(origin.WithConfirmed(true), nil, prev, cand))
	})

	t.Run("partial schema falls back to full YANG schema for environment and policy", func(t *testing.T) {
		partial := config.NewSchema()
		cand := "environment {\n\tssh {\n\t\tallow-from [ 192.0.2.1 ];\n\t}\n}\n"
		err := config.CheckCommitLockoutContent(origin, partial, "", cand)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "198.51.100.7")
	})

	t.Run("unparseable candidate fails closed with ErrLockoutConfigParse", func(t *testing.T) {
		err := config.CheckCommitLockoutContent(origin, nil, "", "environment { ssh {")
		require.Error(t, err)
		assert.True(t, errors.Is(err, config.ErrLockoutConfigParse))
	})

	t.Run("unparseable running config with missing remote identity fails closed", func(t *testing.T) {
		missing := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "", false, true)
		err := config.CheckCommitLockoutContent(missing, nil, "environment { ssh {", "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, config.ErrLockoutConfigParse))
	})

	t.Run("local console exempt even for self-locking content", func(t *testing.T) {
		cand := "environment {\n\tssh {\n\t\tallow-from [ none ];\n\t}\n}\n"
		assert.NoError(t, config.CheckCommitLockoutContent(sourceaccess.LocalCommitOrigin(), nil, "", cand))
	})
}
