// Design: docs/architecture/bgp/README.md -- Policy Filter Chain, "The BGP route view"
// Related: treatment.go -- the registry under test

package policyview

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/policy"
)

// The registry is process-wide and holds treatmentMax entries, so this file
// registers its treatments once, under names no plugin uses.
var (
	fieldTestUnowned   = policy.MustRegisterField("treatment-test-unowned", policy.RouteView{})
	fieldTestCommunity = policy.MustRegisterField("treatment-test-community", policy.RouteView{})
	testCommunity      = [4]byte{0xfd, 0xe8, 0x00, 0x07}

	treatmentTestCommunity = MustRegisterCommunityTreatment(fieldTestCommunity, "treatment-test-owner", testCommunity)
)

// TestTreatmentRegistryRequiresOwner proves that every treatment has an owner,
// and that the owner decides which plugin's filters may set it. Method: register
// one treatment with an empty owner and read the registry after the panic, then
// ask an owned and an open treatment which plugins may set them.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-10, registry half.
// PREVENTS: a treatment registered with no owner, which any plugin's export
// filter could set.
func TestTreatmentRegistryRequiresOwner(t *testing.T) {
	before := len(TreatmentFields())
	assert.PanicsWithValue(t, "BUG: policyview: treatment treatment-test-unowned has no owner", func() {
		MustRegisterTreatment(fieldTestUnowned, "")
	})
	assert.Len(t, TreatmentFields(), before, "a refused registration takes no slot")
	_, registered := TreatmentNamed(fieldTestUnowned.String())
	assert.False(t, registered)

	owned, ok := TreatmentNamed(fieldTestCommunity.String())
	require.True(t, ok)
	assert.Equal(t, "treatment-test-owner", owned.Owner())
	assert.True(t, owned.SettableBy("treatment-test-owner"))
	assert.False(t, owned.SettableBy("another-plugin"))

	assert.Equal(t, TreatmentOwnerAnyFilter, TreatmentPreserveOpaqueAttributes.Owner())
	assert.True(t, TreatmentPreserveOpaqueAttributes.SettableBy("another-plugin"))
}

// TestTreatmentCommunityIsDeclaredPerTreatment proves that the registry answers
// the community of the treatment that declared one, and names no other treatment
// as attaching. Method: read the mask and the value after the registrations above.
//
// VALIDATES: AttachingTreatments, TreatmentCommunity.
// PREVENTS: preserve-opaque-attributes attaching a community nobody declared.
func TestTreatmentCommunityIsDeclaredPerTreatment(t *testing.T) {
	assert.Equal(t, treatmentTestCommunity.Bit(), AttachingTreatments())
	assert.Equal(t, testCommunity[:], TreatmentCommunity(int(treatmentTestCommunity.slot)))
}
