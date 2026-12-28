//go:build ze_ssh

// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: service_not_started_test.go -- the reports that need no SSH schema

package hub

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// VALIDATES: when multiple leaves of one excluded service name the same
// left-out definition alongside another failure, excludedBlockReport prints
// the repeated left-out definition once while preserving every distinct cause.
// PREVENTS: duplicating a left-out definition's problem, why, and fix for each
// leaf in the same excluded service block.
func TestExcludedBlockReportDeduplicatesRepeatedLeftOut(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-test-ssh-leftout-conf.yang", `module ze-test-ssh-leftout-conf {
		namespace "urn:ze:test:ssh:leftout";
		prefix tssh;
		import ze-hub-conf { prefix hub; }
		import ze-ssh-conf { prefix ssh; }
		import ze-policy-conf { prefix policy; }
		augment "/hub:environment/ssh:ssh" {
			leaf-list first-acl { type policy:address-member; }
			leaf-list second-acl { type policy:address-member; }
			leaf-list third-acl { type policy:address-member; }
		}
	}`))

	const input = `policy {
		address-group bad { cidr [ 10.0.0.1/24 ]; }
		address-group bad2 { cidr [ 10.0.1.1/24 ]; }
	}
	environment {
		ssh {
			first-acl [ @bad ];
			second-acl [ @bad ];
			third-acl [ @bad2 ];
		}
	}`
	cfgPath := filepath.Join(t.TempDir(), "ssh-dedup.conf")
	result, err := zeconfig.ReadConfigForStart(input, cfgPath, nil)
	require.NoError(t, err)

	var sshBlock *zeconfig.ExcludedBlock
	for i := range result.ExcludedBlocks {
		if result.ExcludedBlocks[i].Path == "environment/ssh" {
			sshBlock = &result.ExcludedBlocks[i]
			break
		}
	}
	require.NotNil(t, sshBlock)
	require.Nil(t, sshBlock.LeftOut)

	diag := serviceNotStartedDiagnostic(excludedBlockReport(*sshBlock, cfgPath, hubFollowed{}))
	const badFix = "delete policy address-group bad cidr 10.0.0.1/24, then set policy address-group bad cidr 10.0.0.0/24"
	const bad2Fix = "delete policy address-group bad2 cidr 10.0.1.1/24, then set policy address-group bad2 cidr 10.0.1.0/24"
	require.Equal(t, 1, strings.Count(diag.Message, "names @bad,"), diag.Message)
	require.Equal(t, 1, strings.Count(diag.Message, "names @bad2,"), diag.Message)
	require.Equal(t, 1, strings.Count(diag.Fix, badFix), diag.Fix)
	require.Equal(t, 1, strings.Count(diag.Fix, bad2Fix), diag.Fix)
}
