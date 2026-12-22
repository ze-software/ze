// Design: docs/architecture/api/commands.md -- the attribute blocks a named commit holds
// Related: update_text.go -- parseUpdateText, withSectionAttrs

package update

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The attributes written before the sections, and an SR Policy section up to its
// endpoint. The `preference` of such a section is an attribute the section
// writes itself.
const (
	sharedLineAttrs     = "nhop 192.0.2.1 origin igp local-preference 100 "
	sharedPolicySection = "mp ipv4/sr-policy add distinguisher 0 color 300 endpoint "
)

// TestSectionsWithEqualAttributesShareOneBlock parses lines of several sections
// and compares the attribute block each group points to.
//
// VALIDATES: consecutive sections whose attributes are equal point to one block,
// also when each section writes the attribute itself.
// PREVENTS: a named commit holding, and being charged for, one copy of the
// attributes per section.
func TestSectionsWithEqualAttributesShareOneBlock(t *testing.T) {
	for name, sections := range map[string]string{
		"written before the sections": "nlri add 10.0.0.0/24 mp ipv4/multicast add 10.0.1.0/24 nlri add 10.0.2.0/24",
		"written by the sections": sharedPolicySection + "10.0.0.3 preference 300 " +
			sharedPolicySection + "10.0.0.4 preference 300 " +
			sharedPolicySection + "10.0.0.5 preference 300",
	} {
		t.Run(name, func(t *testing.T) {
			result, err := ParseUpdateText(strings.Fields(sharedLineAttrs + sections))
			require.NoError(t, err)
			require.Len(t, result.Groups, 3)
			require.NotNil(t, result.Groups[0].Wire)
			assert.Same(t, result.Groups[0].Wire, result.Groups[1].Wire)
			assert.Same(t, result.Groups[0].Wire, result.Groups[2].Wire)
		})
	}
}

// TestSectionsWithOtherAttributesKeepTheirOwnBlock parses a line whose sections
// carry three different attribute blocks, and each section on a line of its own.
//
// VALIDATES: each group carries the octets its section carries alone.
// PREVENTS: a section announced with the attributes of the one before it.
func TestSectionsWithOtherAttributesKeepTheirOwnBlock(t *testing.T) {
	sections := []string{
		"nlri add 10.0.0.0/24 ",
		sharedPolicySection + "10.0.0.3 preference 300 ",
		sharedPolicySection + "10.0.0.4 preference 400 ",
	}
	result, err := ParseUpdateText(strings.Fields(sharedLineAttrs + strings.Join(sections, "")))
	require.NoError(t, err)
	require.Len(t, result.Groups, len(sections))
	for i, section := range sections {
		alone, err := ParseUpdateText(strings.Fields(sharedLineAttrs + section))
		require.NoError(t, err)
		require.Len(t, alone.Groups, 1)
		require.NotNil(t, alone.Groups[0].Wire)
		require.NotNil(t, result.Groups[i].Wire)
		assert.Equal(t, alone.Groups[0].Wire.Packed(), result.Groups[i].Wire.Packed(), "section %d", i)
	}
	assert.NotEqual(t, result.Groups[0].Wire.Packed(), result.Groups[1].Wire.Packed())
	assert.NotEqual(t, result.Groups[1].Wire.Packed(), result.Groups[2].Wire.Packed())
}
