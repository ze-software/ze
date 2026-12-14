// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by firewall-wireguard
// Related: doctor.go -- checkWireguardAccessTable emits doctor-wireguard-access-missing

package wireguard

import "github.com/ze-software/ze/internal/core/diagnostic"

// doctorDiagnosticCodes holds the explanation metadata for the doctor codes
// owned by the firewall-wireguard plugin.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        doctorWireguardAccessMissingCode,
		Title:       "WireGuard source access table not active",
		Description: "A WireGuard interface configures allow-from or deny-from, but the reserved firewall table, chain, term, or set enforcing that list is missing from the kernel.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-wireguard-access-missing"},
	},
}

//nolint:gochecknoinits // registration: diagnostic codes are registered from init
func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewall-wireguard: doctor code registration refused: " + err.Error())
		}
	}
}
