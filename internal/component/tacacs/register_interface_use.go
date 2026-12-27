// Design: docs/architecture/config/yang-config-design.md -- shared outbound source-address check and registration
// Related: config.go -- ExtractConfig, the parser of the same block

package tacacs

import "github.com/ze-software/ze/internal/component/config"

// Each TACACS+ server owns a mandatory source-address leaf. Registering it
// through config.RegisterSourceAddress installs the scoped tree check (refusing
// unspecified addresses and family mismatches), the closed leaf for startup
// (keeping the server in memory without contacting it), and the default
// network-instance InterfaceUse check together.
func init() {
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "tacacs-server-source-address",
		Path:                    "system/authentication/tacacs/server[*]",
		Service:                 "TACACS+ server",
		Feature:                 "TACACS+",
		Effect:                  "Ze keeps this server in the configuration and does not contact it",
		SupportsNetworkInstance: true,
		Target:                  func(_ *config.Tree, key string) string { return key },
	}); err != nil {
		panic("BUG: tacacs: source-address registration: " + err.Error())
	}
}
