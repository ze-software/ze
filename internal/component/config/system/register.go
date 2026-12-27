// Design: docs/features/ai-first.md -- doctor check registration for the system component
// Related: doctor.go -- the four checks registered here
// Related: dns_source.go -- the router dns-source validator registered here
// Detail: dns_no_server.go -- the runtime doctor-dns-no-server check registered here
//
// The system component is not a plugin, so it registers through the component
// path (diagnostic.RegisterDoctorCheck) rather than a plugin Registration's
// DoctorChecks field. Keeping the checks and their registration under
// internal/component/config/system means removing the component removes its
// diagnostics with it.

package system

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

func init() {
	slogutil.RegisterSubsystem("config.system", "System configuration extraction and validation")
	slogutil.RegisterSubsystem("dns.resolv", "Router resolv.conf writer and reverse DNS lookups")
	slogutil.RegisterSubsystem("update.check", "Release update manifest polling and verification")
	slogutil.RegisterSubsystem("update.apply", "Automated self-update staging and restart")
	registerSystemDoctorChecks()
	// The host name check runs wherever a config is validated (ze config
	// validate, a commit, a reload), before an applier sets the kernel name.
	if err := config.RegisterTreeValidator("system-host-name", validateSystemHostTree); err != nil {
		panic("BUG: system host name validator registration refused: " + err.Error())
	}
	// The router's dns-source list is refused at the same places: a list of
	// two sources with no mode, a received-interface with no received, a
	// class the router cannot use.
	if err := config.RegisterTreeValidator("system-dns-source", validateRouterDNSSourceTree); err != nil {
		panic("BUG: system dns-source validator registration refused: " + err.Error())
	}
	// The dns-source selection checks read the registry the consumers
	// publish into, which only the daemon fills, so they register in the
	// runtime phase: show doctor runs them, the local ze doctor never does.
	if err := diagnostic.RegisterDoctorCheck(dnsSourceDoctorCheck); err != nil {
		panic("BUG: dns-source doctor check registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(dnsNoServerDoctorCheck); err != nil {
		panic("BUG: dns-no-server doctor check registration refused: " + err.Error())
	}
	// system/update-check is an additional service, so an invalid trusted-key
	// or update-check block is isolated at ze start under doctor-service-not-started
	// while ze config validate, commit, and reload still refuse it.
	if err := config.RegisterServiceBlock("system/update-check", "system update-check"); err != nil {
		panic("BUG: system update-check service block registration refused: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:       "system-update-check-source-address",
		Path:       "system/update-check",
		Service:    "system update-check",
		Feature:    "the system update check",
		WholeBlock: true,
		Target: func(node *config.Tree, _ string) string {
			rawURL, _ := node.Get("url")
			return urlTargetHost(rawURL)
		},
		Required: func(node *config.Tree, _ string) bool {
			rawURL, _ := node.Get("url")
			return rawURL != ""
		},
	}); err != nil {
		panic("BUG: system update-check source-address registration refused: " + err.Error())
	}
	// system/name-server[*] carries per-server outbound source-address: the
	// shared check refuses unspecified addresses and family mismatches, the
	// closed leaf keeps offending entries in the tree at start so configured
	// holds its class under first-usable, and InterfaceUse guards VRFs.
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "system-name-server-source-address",
		Path:                    "system/name-server[*]",
		Service:                 "system name-server",
		Feature:                 "the DNS name servers of the router",
		Effect:                  "keeps this entry in the configuration without asking it; under first-usable, learned servers are not asked either",
		SupportsNetworkInstance: true,
		Target:                  func(_ *config.Tree, key string) string { return key },
	}); err != nil {
		panic("BUG: system name-server source-address registration refused: " + err.Error())
	}
	// system/peeringdb keeps stored AS-SET bindings untouched at start when
	// url or source-address is missing or unusable, contacting nobody.
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "system-peeringdb-source-address",
		Path:    "system/peeringdb",
		Service: "system peeringdb",
		Feature: "the PeeringDB client",
		Effect:  "keeps stored AS-SET bindings without contacting PeeringDB",
		Target: func(node *config.Tree, _ string) string {
			rawURL, _ := node.Get("url")
			return urlTargetHost(rawURL)
		},
		Required: func(node *config.Tree, _ string) bool {
			rawURL, _ := node.Get("url")
			return rawURL != ""
		},
	}); err != nil {
		panic("BUG: system peeringdb source-address registration refused: " + err.Error())
	}
	if err := config.RegisterClosedBlock("system/peeringdb/url", "system peeringdb", "keeps stored AS-SET bindings without contacting PeeringDB"); err != nil {
		panic("BUG: system peeringdb url closed block registration refused: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("system-peeringdb-url", "system/peeringdb/url", validatePeeringDBURLTree); err != nil {
		panic("BUG: system peeringdb url validator registration refused: " + err.Error())
	}
	// system/rir/delegation-source[*] requires source-address whenever url is
	// set (local file imports need no source-address), and refuses
	// source-address without url. Both leaves stay closed at start.
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "system-rir-delegation-source-source-address",
		Path:    "system/rir/delegation-source[*]",
		Service: "system rir delegation-source",
		Feature: "the RIR delegation-source client",
		Effect:  "keeps this entry without downloading its delegation file",
		Target: func(node *config.Tree, _ string) string {
			rawURL, _ := node.Get("url")
			return urlTargetHost(rawURL)
		},
		Required: func(node *config.Tree, _ string) bool {
			rawURL, _ := node.Get("url")
			return rawURL != ""
		},
	}); err != nil {
		panic("BUG: system rir delegation-source source-address registration refused: " + err.Error())
	}
	if err := config.RegisterClosedBlock("system/rir/delegation-source[*]/url", "system rir delegation-source", "keeps this entry without downloading its delegation file"); err != nil {
		panic("BUG: system rir delegation-source url closed block registration refused: " + err.Error())
	}
	if err := config.RegisterEntryLeafTreeValidator("system-rir-delegation-source-url", "system/rir/delegation-source[*]/url", validateRIRDelegationSourceURL); err != nil {
		panic("BUG: system rir delegation-source url validator registration refused: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "syslog-source-address",
		Path:                    "system/log/syslog/host[*]",
		Service:                 "syslog",
		Feature:                 "syslog",
		Effect:                  "Ze sends no log lines to that syslog collector until source-address is set",
		Target:                  func(_ *config.Tree, key string) string { return key },
		SupportsNetworkInstance: true,
	}); err != nil {
		panic("BUG: system syslog host source-address registration refused: " + err.Error())
	}
	registerBackend(BackendPackageManaged, newPackageManagedBackend)
}
