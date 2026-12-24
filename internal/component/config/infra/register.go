// Design: docs/architecture/config/yang-config-design.md -- original-tree validators and closed blocks
// Related: authz.go -- the checks registered here, and the extraction that keeps a refused profile
// Detail: authz_match_doctor.go -- the doctor check registered here

package infra

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// authorizationProfilePath is each authorization profile the operator defines.
const authorizationProfilePath = "system/authorization/profile[*]"

func init() {
	if err := config.RegisterEntryTreeValidator("authorization-profile", authorizationProfilePath, validateAuthorizationProfile); err != nil {
		panic("BUG: config/infra: authorization profile validator registration failed: " + err.Error())
	}
	if err := config.RegisterTreeValidator("authorization-reserved-names", ValidateAuthzConfig); err != nil {
		panic("BUG: config/infra: reserved name validator registration failed: " + err.Error())
	}
	// Without the profile, another profile of the same user would decide the
	// commands this one denies. The start keeps it, and its entry refuses by its
	// action (authz.Entry.matches).
	if err := config.RegisterClosedBlock(authorizationProfilePath, "authorization profile",
		"a deny entry of the profile that cannot be compared denies every command that reaches it, and such an allow entry grants nothing"); err != nil {
		panic("BUG: config/infra: authorization profile block registration failed: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "syslog-source-address",
		Path:    "environment/log",
		Service: "syslog",
		Feature: "syslog",
		Effect:  "Ze sends no log lines or crash records to that syslog server and falls back to standard error until source-address is set",
		Target: func(node *config.Tree, _ string) string {
			dest, _ := node.Get("destination")
			return dest
		},
		Required: func(node *config.Tree, _ string) bool {
			dest, ok := node.Get("destination")
			if !ok {
				return false
			}
			return slogutil.ClassifySyslogDestination(dest) == slogutil.SyslogDestHost
		},
	}); err != nil {
		panic("BUG: config/infra: syslog source-address registration failed: " + err.Error())
	}
	if err := diagnostic.Register(authzMatchCode); err != nil {
		panic("BUG: config/infra: doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(authzMatchDoctorCheck); err != nil {
		panic("BUG: config/infra: doctor check registration failed: " + err.Error())
	}
}
