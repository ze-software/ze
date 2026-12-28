// Design: docs/contributing/patching-the-standard-library.md -- vendored jsonschema YAML trim

package vendorpatch

import "testing"

// VALIDATES: kaptinlin-jsonschema-no-yaml.patch is present and applied in
// vendor/github.com/kaptinlin/jsonschema/compiler.go.
// PREVENTS: a re-vendor or deletion from re-linking github.com/goccy/go-yaml
// through the unused application/yaml media-type decoder.
func TestKaptinlinJSONSchemaNoYAMLPatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, Dir+"/kaptinlin-jsonschema-no-yaml.patch", vendorPatchRecovery)
}
