// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: service_not_started.go -- excludedBlockReport, keptBlockRefusal

package hub

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestKeptBlockReportSaysWhatItDoes asks what the operator reads about a block
// the start kept although validation refuses it.
//
// VALIDATES: the finding carries the problem, the effect the block's owner
// registered and a fix that ends in a commit, and never says that something is
// not started or left out. A cause that is no operator error names the block to
// correct.
// PREVENTS: a report that says a block is left out while it denies commands.
// MUTATION: skip the KeptEffect branch of excludedBlockReport; the finding says
// the block is not started.
func TestKeptBlockReportSaysWhatItDoes(t *testing.T) {
	block := zeconfig.ExcludedBlock{
		Service:    "guard noc",
		Path:       "system/guard[noc]",
		KeptEffect: "its broken entry denies every command",
		Cause:      opererr.New("guard noc entry 10 has no match", "nothing can be compared with it", "set system guard noc entry 10 match <command>"),
	}
	diag := serviceNotStartedDiagnostic(excludedBlockReport(block, "ze.conf"))
	require.Equal(t, codeDoctorServiceNotStarted, diag.Code)
	require.Contains(t, diag.Message, "guard noc entry 10 has no match")
	require.Contains(t, diag.Message, "its broken entry denies every command"+keepsRunning)
	require.NotContains(t, diag.Message, "not started")
	require.NotContains(t, diag.Message, "left out")
	require.Equal(t, "set system guard noc entry 10 match <command>, then commit", diag.Fix)

	block.Cause = errors.New("a value is refused")
	diag = serviceNotStartedDiagnostic(excludedBlockReport(block, "ze.conf"))
	require.Contains(t, diag.Message, "a value is refused")
	require.Contains(t, diag.Fix, "`system guard noc`")
}
