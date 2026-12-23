// Design: docs/architecture/appliance/build-artifacts.md -- doctor diagnostic codes owned by internal/appliance.

package appliance

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeApplianceNoSigningKey is the doctor diagnostic code reported when an
// appliance instance holds no valid ecdsa-sha2-nistp384 or ssh-mldsa-87 image
// signing public key.
const codeApplianceNoSigningKey = "doctor-appliance-no-signing-key"

// codeApplianceModel is the doctor diagnostic code reported for a hardware model
// file that breaks the format, or a model directory that cannot be read.
const codeApplianceModel = "doctor-appliance-model"

func init() {
	for _, meta := range []diagnostic.CodeMeta{
		{
			Code:        codeApplianceNoSigningKey,
			Title:       "Appliance instance has no image signing key",
			Description: "An appliance instance under the appliance directory lacks a valid ecdsa-sha2-nistp384 or ssh-mldsa-87 public key in secrets/image-signing.pub, so ze appliance build and ze appliance push cannot sign or verify images for it.",
			Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-appliance-no-signing-key", "ze appliance key generate <name>"},
		},
		{
			Code:        codeApplianceModel,
			Title:       "Hardware model file is malformed or cannot be read",
			Description: "A file in " + modelDir + " breaks the hardware model format, so Ze cannot use that model, or the directory itself cannot be read, so Ze can use none. The other models stay usable when one file is malformed. The finding names the file and, when a key is wrong, the key and the form it accepts; " + modelDir + "/README.md gives the whole format.",
			Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-appliance-model", modelListCommand},
		},
	} {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: appliance: doctor code registration refused: " + err.Error())
		}
	}
}
