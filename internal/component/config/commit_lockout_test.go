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
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50123", false, true)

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
		missing := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "", false, true)
		err := config.CheckCommitLockoutContent(missing, nil, "environment { ssh {", "")
		require.Error(t, err)
		assert.True(t, errors.Is(err, config.ErrLockoutConfigParse))
	})

	t.Run("local console exempt even for self-locking content", func(t *testing.T) {
		cand := "environment {\n\tssh {\n\t\tallow-from [ none ];\n\t}\n}\n"
		assert.NoError(t, config.CheckCommitLockoutContent(sourceaccess.LocalCommitOrigin(), nil, "", cand))
	})
}

// VALIDATES: spec-vrf-management-listeners Phase 3 -- when a registered commit
// check declares "environment" in Roots, config.LockoutMap lowers "environment"
// through PruneInactive + ToPluginMap and sourceaccess.CheckCommitLockout
// evaluates allow-from, deny-from, @address-group, and inactive: entries
// identically to the non-lowered map while omitting deactivated entries from
// the lowered environment block.
// PREVENTS: lowering "environment" for the session-listener commit check
// silently breaking or altering source access list lockout evaluation.
func TestSourceListsReadTheLoweredEnvironment(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	parse := func(t *testing.T, text string) *config.Tree {
		t.Helper()
		p := config.NewParser(schema)
		p.SkipUnknownRoots()
		tree, parseErr := p.Parse(text)
		require.NoError(t, parseErr)
		return tree
	}

	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50123", false, true)
	allowedOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "192.0.2.10:50123", false, true)

	cases := []struct {
		name         string
		prev         string
		cand         string
		origin       sourceaccess.CommitOrigin
		wantRefused  bool
		wantContains string
	}{
		{
			name:         "single allow-from refuses non-matching session",
			cand:         "environment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ 192.0.2.0/24 ];\n\t}\n}\n",
			origin:       origin,
			wantRefused:  true,
			wantContains: "198.51.100.7",
		},
		{
			name:        "single allow-from admits matching session",
			cand:        "environment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ 192.0.2.0/24 ];\n\t}\n}\n",
			origin:      allowedOrigin,
			wantRefused: false,
		},
		{
			name:         "multi-member allow-from refuses non-matching session",
			cand:         "environment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ 192.0.2.0/24 203.0.113.0/24 ];\n\t}\n}\n",
			origin:       origin,
			wantRefused:  true,
			wantContains: "198.51.100.7",
		},
		{
			name:         "deny-from refuses matching session",
			cand:         "environment {\n\tssh {\n\t\tenabled true;\n\t\tdeny-from [ 198.51.100.7 203.0.113.0/24 ];\n\t}\n}\n",
			origin:       origin,
			wantRefused:  true,
			wantContains: "198.51.100.7",
		},
		{
			name:        "deny-from admits non-matching session",
			cand:        "environment {\n\tssh {\n\t\tenabled true;\n\t\tdeny-from [ 198.51.100.7 203.0.113.0/24 ];\n\t}\n}\n",
			origin:      allowedOrigin,
			wantRefused: false,
		},
		{
			name:         "address-group allow-from refuses session excluded by group",
			prev:         "policy {\n\taddress-group ops {\n\t\tcidr [ 198.51.100.0/24 ];\n\t}\n}\nenvironment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ @ops ];\n\t}\n}\n",
			cand:         "policy {\n\taddress-group ops {\n\t\tcidr [ 192.0.2.0/24 ];\n\t}\n}\nenvironment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ @ops ];\n\t}\n}\n",
			origin:       origin,
			wantRefused:  true,
			wantContains: "198.51.100.7",
		},
		{
			name:        "address-group allow-from admits session covered by group",
			cand:        "policy {\n\taddress-group ops {\n\t\tcidr [ 192.0.2.0/24 ];\n\t}\n}\nenvironment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ @ops ];\n\t}\n}\n",
			origin:      allowedOrigin,
			wantRefused: false,
		},
		{
			name:         "inactive server entry beside active allow-from still refuses",
			cand:         "environment {\n\tssh {\n\t\tenabled true;\n\t\tallow-from [ 192.0.2.0/24 ];\n\t\tinactive: server old {\n\t\t\tip 127.0.0.1;\n\t\t\tport 2222;\n\t\t}\n\t\tserver main {\n\t\t\tip 127.0.0.1;\n\t\t\tport 2223;\n\t\t}\n\t}\n}\n",
			origin:       origin,
			wantRefused:  true,
			wantContains: "198.51.100.7",
		},
		{
			name:        "inactive deny-from member does not refuse session",
			cand:        "environment {\n\tssh {\n\t\tenabled true;\n\t\tdeny-from [ inactive:198.51.100.7 203.0.113.0/24 ];\n\t}\n}\n",
			origin:      origin,
			wantRefused: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prevTree := parse(t, tc.prev)
			candTree := parse(t, tc.cand)

			// Baseline: no commit checks registered ("environment" uses ToMap).
			restoreBaseline := sourceaccess.ReplaceCommitChecksForTest()
			basePrev := config.LockoutMap(prevTree, schema)
			baseCand := config.LockoutMap(candTree, schema)
			baseErr := sourceaccess.CheckCommitLockout(tc.origin, basePrev, baseCand)
			restoreBaseline()

			// Lowered: a registered commit check declares Roots: []string{"environment"}.
			var sawLoweredCand map[string]any
			restoreLowered := sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
				Name:  "test-env-root",
				Roots: []string{"environment"},
				Judge: func(_ sourceaccess.CommitOrigin, _, candidate map[string]any) error {
					sawLoweredCand = candidate
					return nil
				},
			})
			defer restoreLowered()

			loweredPrev := config.LockoutMap(prevTree, schema)
			loweredCand := config.LockoutMap(candTree, schema)
			loweredErr := sourceaccess.CheckCommitLockout(tc.origin, loweredPrev, loweredCand)

			if tc.wantRefused {
				require.Error(t, baseErr)
				require.Error(t, loweredErr)
				assert.Equal(t, baseErr.Error(), loweredErr.Error())
				assert.Contains(t, loweredErr.Error(), tc.wantContains)
			} else {
				assert.NoError(t, baseErr)
				assert.NoError(t, loweredErr)
				assert.NotNil(t, sawLoweredCand)
			}
		})
	}

	t.Run("inactive server entry is pruned from lowered environment", func(t *testing.T) {
		candTree := parse(t, "environment {\n\tssh {\n\t\tenabled true;\n\t\tinactive: server old {\n\t\t\tip 192.0.2.1;\n\t\t\tport 22;\n\t\t}\n\t\tserver main {\n\t\t\tip 127.0.0.1;\n\t\t\tport 2222;\n\t\t}\n\t}\n}\n")
		restore := sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
			Name:  "test-env-prune",
			Roots: []string{"environment"},
			Judge: func(_ sourceaccess.CommitOrigin, _, _ map[string]any) error { return nil },
		})
		defer restore()

		lowered := config.LockoutMap(candTree, schema)
		envMap, ok := lowered["environment"].(map[string]any)
		require.True(t, ok)
		sshMap, ok := envMap["ssh"].(map[string]any)
		require.True(t, ok)
		servers, ok := sshMap["server"].(map[string]any)
		require.True(t, ok)
		assert.NotContains(t, servers, "old", "inactive server entry must be pruned from lowered environment")
		assert.Contains(t, servers, "main")
	})
}
