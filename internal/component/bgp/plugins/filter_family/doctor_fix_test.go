// Design: docs/architecture/doctor-and-health-checks.md -- the fix of a missing family filter.
// Related: handler.go -- fixShowFamilyFilter

package filter_family

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestDoctorFilterFamilyFixIsACommand reads the fix of a chain that names a
// filter nothing defines.
//
// VALIDATES: AC-41: the fix is a command Ze answers, also when the configuration
// has no `policy family-filter` at all.
// PREVENTS: `ze show config policy family-filter`, which the command tree does
// not have.
func TestDoctorFilterFamilyFixIsACommand(t *testing.T) {
	resetFilterDoctorState(t)
	tx := newFamilyConfigTx(acceptingNotifier())
	require.NoError(t, tx.Configure([]sdk.ConfigSection{{
		Root: configRootBGP,
		Data: `{"bgp":{"filter":{"import":{"filters":["bgp-filter-family:Missing"],"final":"accept"}}}}`,
	}}))

	findings, err := answerDoctorCheck(filterFamilyInstancesDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, "ze show config running", findings[0].Fix)
}
