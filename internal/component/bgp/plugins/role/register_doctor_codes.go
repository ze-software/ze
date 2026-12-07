// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/role.

package role

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPRoleRoutesDropped fires when RFC 9234 role or OTC leak
	// checks reject or suppress routes for a peer.
	codeDoctorBGPRoleRoutesDropped = "doctor-bgp-role-routes-dropped"
	// codeDoctorBGPRoleMismatch fires when a BGP session is refused with a
	// Role Mismatch notification per RFC 9234.
	codeDoctorBGPRoleMismatch = "doctor-bgp-role-mismatch"
	// codeDoctorBGPRoleConfigUnapplied fires when a peer's role block carries
	// an invalid role value, invalid export token, or no usable remote IP.
	codeDoctorBGPRoleConfigUnapplied = "doctor-bgp-role-config-unapplied"

	exampleDoctorJSON     = "ze doctor --json"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  doctorPeerNoRoleCode,
		Title: "peers and dynamic groups declare no RFC 9234 role",
		Description: "One or more peers, or dynamic groups, carry no `role { import ... }` block. A declared role states the " +
			"relationship the session carries, and Ze then inserts the RFC 7454 Section 9 upstream check " +
			"(bgp-role:upstream-asn), which rejects a route whose AS path carries one of your transit " +
			"providers' ASNs, and the RFC 9234 Only-To-Customer leak protection. A peer with no role declares " +
			"no relationship, so neither runs on it: the session is accepted and runs with whatever filters " +
			"it names. This is a warning so the omission is visible rather than silent. Remedy: declare " +
			"`role { import provider|customer|peer|rs|rs-client }` on each peer, or leave it out deliberately.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + doctorPeerNoRoleCode},
	},
	{
		Code:  codeDoctorBGPRoleRoutesDropped,
		Title: "BGP routes dropped by RFC 9234 role or OTC leak protection",
		Description: "RFC 9234 Only-To-Customer or RFC 7454 upstream-ASN checks rejected or suppressed routes on one or more " +
			"peers within the last hour. Dropping leaked routes is expected protection behavior; this warning surfaces the peer, " +
			"reason, and count so operators can verify whether a peer is leaking or a role is misconfigured. Remedy: inspect the " +
			"peer's configured role and received routes with `ze show bgp peer | limit peer <peer> | extensive`.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPRoleRoutesDropped},
	},
	{
		Code:  codeDoctorBGPRoleMismatch,
		Title: "BGP session refused due to RFC 9234 Role Mismatch",
		Description: "A BGP session was refused because the local peer's configured RFC 9234 BGP Role is incompatible with " +
			"the BGP Role advertised by the remote peer in OPEN. Remedy: align the peer's `role` leaf with the remote " +
			"relationship (for example provider/customer, peer/peer, or rs/rs-client).",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPRoleMismatch},
	},
	{
		Code:  codeDoctorBGPRoleConfigUnapplied,
		Title: "BGP peer role configuration is invalid or cannot be applied",
		Description: "A peer's `role` configuration names an invalid role value, carries an unrecognized or non-string export " +
			"token, or sits on a peer with no usable remote IP address, so neither the BGP Role capability nor OTC leak " +
			"protection can be applied to that peer. Remedy: fix the peer's `role` leaves or remote IP address and validate " +
			"with `ze config validate`.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPRoleConfigUnapplied},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: role: doctor code registration refused: " + err.Error())
		}
	}
}
