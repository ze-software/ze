// Design: docs/architecture/testing/interop.md -- real VPP kept across a Ze restart

package testdeployment

import (
	"strings"
	"testing"
)

// VALIDATES: the reader answers the Ze name of a tag Ze wrote, and nothing for
// an interface with no tag or with the tag of someone else.
func TestRestartProofReadsVPPTags(t *testing.T) {
	for output, want := range map[string]string{
		"gre0: ze:again-gre\n":          "again-gre",
		"loop1.300: ze:again-dum.300\n": "again-dum.300",
		"local0: (none)\n":              "",
		"loop4: operator\n":             "",
		"":                              "",
	} {
		if got := vppTagName(output); got != want {
			t.Errorf("vppTagName(%q) = %q, want %q", output, got, want)
		}
	}
}

// VALIDATES: the configuration of the second Ze lacks the interfaces it must
// delete, and only those.
func TestRestartReloadRemovesTheNamedInterfaces(t *testing.T) {
	before, after := restartConfig(restartKeptBlock, restartGoneBlock), restartConfig(restartKeptBlock)
	for _, name := range restartGone {
		if !strings.Contains(before, name) || strings.Contains(after, name) {
			t.Errorf("%s must be in the first configuration only", name)
		}
	}
	for _, name := range []string{"again-dum", "vlan-id 300", "again-ipip ", "again-ipip2", "again-vxlan"} {
		if !strings.Contains(after, name) {
			t.Errorf("%s must stay in the second configuration", name)
		}
	}
}
