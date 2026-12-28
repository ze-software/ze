// Design: docs/architecture/config/yang-config-design.md — custom validator registration
// Overview: validators.go — custom validator function definitions

package config

import "github.com/ze-software/ze/internal/component/config/yang"

// RegisterValidators registers all custom validators into the given registry.
// Called during startup after YANG modules are loaded.
func RegisterValidators(reg *yang.ValidatorRegistry) {
	reg.Register("registered-address-family", AddressFamilyValidator())
	reg.Register("nonzero-ipv4", NonzeroIPv4Validator())
	reg.Register("literal-self", LiteralSelfValidator())
	reg.Register("community-range", CommunityRangeValidator())
	reg.Register("bus-message-name", BusMessageNameValidator())
	reg.Register("bus-message-or-none", BusMessageOrNoneValidator())
	reg.Register("bus-path-or-none", BusPathOrNoneValidator())
	reg.Register("bus-participant-path", BusParticipantPathValidator())
	reg.Register("mac-address", MACAddressValidator())
	reg.Register("os-device-name", OSDeviceNameValidator())
	reg.Register("isis-net", ISISNETValidator())
	reg.Register("isis-system-id", ISISSystemIDValidator())
	reg.Register("isis-hostname", ISISHostnameValidator())
	reg.Register("ospf-router-id", ospfRouterIDValidator())
	reg.Register("ospf-area-id", ospfAreaIDValidator())
	reg.Register("redistribute-source", RedistributeSourceValidator())
	reg.Register("login-service", LoginServiceValidator())
	reg.Register("registered-protocol", RegisteredProtocolValidator())
	reg.Register("ipv4-address", IPv4AddressValidator())
	reg.Register("ipv6-address", IPv6AddressValidator())
	reg.Register("ipv4-prefix", IPv4PrefixValidator())
	reg.Register("ipv6-prefix", IPv6PrefixValidator())
	reg.Register("ip-address", IPAddressValidator())
	reg.Register("ip-prefix", IPPrefixValidator())
	reg.Register("set-ref", SetRefValidator())
	reg.Register("port-spec", PortSpecValidator())
	reg.Register("internal-plugin-name", InternalPluginNameValidator())
	reg.Register("external-plugin-name", ExternalPluginNameValidator())
	reg.Register("delegation-source-url", DelegationSourceValidator())
	// Suggestion-only slots referenced by ze-system-conf.yang; config/system
	// populates CompleteFn and DescribeFn through yang.RegisterSuggestion.
	reg.Register("known-dns-servers", yang.CustomValidator{})
	reg.Register("known-peeringdb-urls", yang.CustomValidator{})
	reg.Register("known-asn-lookup-zones", yang.CustomValidator{})
	reg.Register("archive-location", ArchiveLocationValidator())
	reg.Register("archive-username", ArchiveUsernameValidator())
	reg.Register("archive-password", ArchivePasswordValidator())
	reg.Register("archive-timeout", ArchiveTimeoutValidator())
	reg.Register("resolv-conf-path", ResolvConfPathValidator())
	reg.Register("crash-memory-image", crashMemoryImageValidator())
	reg.Register("update-trusted-key", UpdateTrustedKeyValidator())
	reg.Register("log-subsystem", LogSubsystemValidator())
	reg.Register("route-target", RouteTargetValidator())
}
