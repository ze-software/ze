// Design: docs/features/ai-first.md -- doctor check registration for the system component
// Related: doctor.go -- the four checks registered here
// Related: dns_source.go -- the router dns-source validator registered here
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
)

func init() {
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
		Name:    "system-name-server-source-address",
		Path:    "system/name-server[*]",
		Service: "system name-server",
		Feature: "the DNS name servers of the router",
		Effect:  "keeps this entry in the configuration without asking it; under first-usable, learned servers are not asked either",
		Target:  func(_ *config.Tree, key string) string { return key },
	}); err != nil {
		panic("BUG: system name-server source-address registration refused: " + err.Error())
	}
	registerBackend(BackendPackageManaged, newPackageManagedBackend)
}
