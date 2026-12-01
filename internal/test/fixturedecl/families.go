// Design: docs/architecture/testing/runner-architecture.md -- shared fixture declarations.

package fixturedecl

import (
	"slices"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DoctorBGPEncodeOnly names the fixture that offers a private BGP encoder.
const DoctorBGPEncodeOnly = "plugin/doctor-bgp-encode-only"

var fixtureFamilies = map[string][]rpc.FamilyDecl{
	DoctorBGPEncodeOnly: {{Name: "ipv4/doctor-private", Mode: "encode", AFI: 1, SAFI: 245}},
}

// Families returns a caller-owned copy of the address families the fixture
// declares in Stage 1.
func Families(fixture string) []rpc.FamilyDecl {
	return slices.Clone(fixtureFamilies[fixture])
}
