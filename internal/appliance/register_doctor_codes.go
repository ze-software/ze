// Design: docs/architecture/appliance/build-artifacts.md -- doctor diagnostic codes owned by internal/appliance.

package appliance

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeApplianceNoSigningKey is the doctor diagnostic code reported when an
// appliance instance holds no valid ecdsa-sha2-nistp384 or ssh-mldsa-87 image
// signing public key.
const codeApplianceNoSigningKey = "doctor-appliance-no-signing-key"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeApplianceNoSigningKey,
		Title:       "Appliance instance has no image signing key",
		Description: "An appliance instance under the appliance directory lacks a valid ecdsa-sha2-nistp384 or ssh-mldsa-87 public key in secrets/image-signing.pub, so ze appliance build and ze appliance push cannot sign or verify images for it.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-appliance-no-signing-key", "ze appliance key generate <name>"},
	}); err != nil {
		panic("BUG: appliance: doctor code registration refused: " + err.Error())
	}
}
