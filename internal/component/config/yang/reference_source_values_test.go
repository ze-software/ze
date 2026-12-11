// Design: docs/architecture/config/yang-config-design.md — the ze:reference extension
// Related: reference_source.go — ReferenceSourceValues, the walk under test

package yang

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestReferenceSourceValuesCollectsEveryLeafNamingTheSource checks that a
// component can learn every value the configuration names through its
// ze:reference source, wherever the referring leaf sits. Method:
// probeSourceModule's leaf and leaf-list naming probe-paint, in two list
// entries, beside a leaf naming another source and a node the schema does not
// describe.
//
// VALIDATES: ReferenceSourceValues reads leaves and leaf-lists inside list
// entries, answers each value once and sorted, and keeps one source's values
// apart from another's.
// PREVENTS: a component that owns referenced names deciding they are unused
// because the leaf naming them sits in a module it cannot name.
func TestReferenceSourceValuesCollectsEveryLeafNamingTheSource(t *testing.T) {
	v := probeSourceValidator(t)
	root := map[string]any{"probe": map[string]any{
		"paint": map[string]any{"red": map[string]any{}},
		"item": map[string]any{
			"a": map[string]any{"color": "red", "colors": []any{"blue", "green"}},
			"b": map[string]any{"color": "red", "lost": "x", "undescribed": "pink"},
		},
	}}
	assert.Equal(t, []string{"blue", "green", "red"}, v.ReferenceSourceValues(root, "probe-paint"))
	assert.Equal(t, []string{"x"}, v.ReferenceSourceValues(root, "probe-unregistered"),
		"a source is read by name, registered or not")
	assert.Empty(t, v.ReferenceSourceValues(root, "probe-nothing"),
		"a source no leaf names has no value")
	assert.Empty(t, v.ReferenceSourceValues(map[string]any{"probe": map[string]any{}}, "probe-paint"),
		"a tree holding no referring leaf names nothing")
}
