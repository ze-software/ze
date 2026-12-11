// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/pki.

package pki

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorPKICARootMissing  = "doctor-pki-ca-root-missing"
	codeDoctorPKICARootExpiry   = "doctor-pki-ca-root-expiry"
	codeDoctorPKICARootStatus   = "doctor-pki-ca-root-status"
	codeDoctorPKICARootLegacy   = "doctor-pki-ca-root-legacy"
	codeDoctorPKICARootRecovery = "doctor-pki-ca-root-recovery"
	codeDoctorPKICert           = "doctor-pki-cert"
	exampleDoctorJSON           = "ze doctor '|' json"
	showLocalCARootCommand      = "show pki local-ca pem"
	showPKICertificatesCommand  = "ze show pki certificates"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorPKICARootMissing,
		Title: "Selected local certificate authority pair is absent",
		Description: "No certificate or key exists at the selected local CA source. An eligible start generates the pair after checking the retired working-directory paths. " +
			"Every copy of the previous root that an operator distributed stops working at that point, because the leaves the new root issues carry a different issuer. " +
			"Export the new root with `" + showLocalCARootCommand + "` and give it to each client configured to trust this node.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-pki-ca-root-missing", showLocalCARootCommand},
		RelatedCodes: []string{codeDoctorPKICARootExpiry},
	},
	{
		Code:  codeDoctorPKICARootExpiry,
		Title: "Local certificate authority root is expiring",
		Description: "The selected local certificate authority root expires within 90 days, or is already outside its validity period. " +
			"The window is 90 days rather than the 30 a configured certificate gets, because the root has to be replaced on every client that trusts it and Ze distributes it by hand. " +
			"An expired root is an error: every leaf it issued is refused, so plugin and fleet connections fail.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-pki-ca-root-expiry", showLocalCARootCommand},
		RelatedCodes: []string{codeDoctorPKICARootMissing},
	},
	{
		Code:        codeDoctorPKICARootStatus,
		Title:       "Selected local certificate authority inspection",
		Description: "Offline doctor inspects the selected source under the caller's privileges. A running daemon reports its retained CA and marks the host readiness of a different request source as unverified.",
		Examples:    []string{exampleDoctorJSON, showLocalCARootCommand},
	},
	{
		Code:        codeDoctorPKICARootLegacy,
		Title:       "Retired local CA files block generation",
		Description: "Ze could not rule out material at the retired working-directory paths. Preserve the original pair, restore any missing half from a matching backup, and install the verified files in a protected pki local-ca location.",
		Examples:    []string{exampleDoctorJSON, "ze config validate <config-file>"},
	},
	{
		Code:        codeDoctorPKICARootRecovery,
		Title:       "Automatic config recovery could not retain local CA trust",
		Description: "The automatic rollback candidate could not preserve the startup authority. Run the newer Ze binary or explicitly start with a verified compatible configuration.",
		Examples:    []string{exampleDoctorJSON, "ze config validate <config-file>"},
	},
	{
		Code:        codeDoctorPKICert,
		Title:       "PKI certificate invalid",
		Description: "A PKI CA or device certificate is missing, malformed, expired, or not yet valid.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-pki-cert"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: pki: doctor code registration refused: " + err.Error())
		}
	}
}
