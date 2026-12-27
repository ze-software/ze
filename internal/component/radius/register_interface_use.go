// Design: docs/architecture/config/yang-config-design.md -- per-server source-address check, closed leaf, and network-instance check
// Related: config.go -- ExtractConfig, the parser of the same server list

package radius

import "github.com/ze-software/ze/internal/component/config"

// Register the shared source-address check, startup closed leaf, and
// default-instance InterfaceUse check together for every RADIUS login server.
func init() {
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "radius-source-address",
		Path:                    "system/authentication/radius/server[*]",
		Service:                 "RADIUS authentication",
		Feature:                 "RADIUS authentication",
		Effect:                  "the server is kept in the configuration and not contacted",
		IPv4Only:                true,
		SupportsNetworkInstance: true,
		Target: func(_ *config.Tree, key string) string {
			return key
		},
		Required: func(_ *config.Tree, _ string) bool {
			return true
		},
	}); err != nil {
		panic("BUG: radius: source-address registration: " + err.Error())
	}
}
