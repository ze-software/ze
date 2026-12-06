// Design: docs/architecture/pki/tls-listeners.md -- each looking-glass entry chooses HTTPS or HTTP, one rule for start, reload and doctor
//
// Build-tag-gated registration of the doctor check that reports what the
// looking-glass listeners serve. Compiled only under //go:build ze_lg, like the
// service factory (register_lg.go): a binary without the looking glass has no
// listener to report on.
//
// Related: lg_doctor.go -- lgListenerDiagnostics, the report, and its codes

//go:build ze_lg

package hub

import (
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// lgDoctorExample is the command every looking-glass listener code names first.
const lgDoctorExample = "ze doctor"

// lgDoctorCodes is the explanation metadata of the looking-glass listener codes.
var lgDoctorCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorLGListenUnreadable,
		Title: "ze.looking-glass.listen does not parse",
		Description: "The environment variable ze.looking-glass.listen names the addresses the looking glass binds, and its value is not a list of listen endpoints. " +
			"ze starts without the looking glass, and a reload is refused. Set it to endpoints such as 0.0.0.0:8443, or unset it and name the addresses in `environment looking-glass server`.",
		Examples: []string{lgDoctorExample, "ze show diagnostic doctor-lg-listen-unreadable"},
	},
	{
		Code:  codeDoctorLGTLSUnservable,
		Title: "Looking-glass server entry asks for TLS with no certificate to present",
		Description: "A looking-glass server entry asks for TLS and has no certificate to present. Either it says `tls true`, no certificate is named, and the self-signed certificate is kept in the database store, which the daemon runs without; " +
			"or `environment looking-glass certificate` names a certificate that cannot be presented. " +
			"ze starts and leaves that server down, the other looking-glass servers serve, and a reload is refused. Name a pki certificate that exists in `environment looking-glass certificate`, or run `ze init` and restart ze, or write `tls false` in that server entry to serve HTTP.",
		Examples:     []string{lgDoctorExample, "ze init", "ze show diagnostic doctor-lg-tls-unservable"},
		RelatedCodes: []string{codeDoctorLGPlainHTTP},
	},
	{
		Code:  codeDoctorLGPlainHTTP,
		Title: "Looking-glass server serves plain HTTP for want of a certificate",
		Description: "A looking-glass server entry left `tls` unset, which asks for HTTPS, but no certificate is named and the daemon runs without the database store that keeps the self-signed certificate, so that listener serves plain HTTP. " +
			"Run `ze init` and restart ze to serve HTTPS, or write `tls false` in that server entry to serve HTTP on purpose.",
		Examples:     []string{lgDoctorExample, "ze init", "ze show diagnostic doctor-lg-plain-http"},
		RelatedCodes: []string{codeDoctorLGTLSUnservable},
	},
}

func init() {
	for _, meta := range lgDoctorCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: hub: looking-glass doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "lg-listener-protocol",
		Phase:        diagnostic.DoctorPhaseParsedConfig,
		Order:        728,
		Component:    "lg",
		Dependencies: []string{doctorCheckStorage},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			diagnostic.CodeConfigLGInvalid,
			codeDoctorLGListenUnreadable,
			codeDoctorLGTLSUnservable,
			codeDoctorLGPlainHTTP,
			diagnostic.CodeDoctorStorageUnavailable,
		},
		Check: checkLGListeners,
	}); err != nil {
		panic("BUG: hub: looking-glass listener doctor registration refused: " + err.Error())
	}
}

// checkLGListeners is the parsed-config doctor check: it runs ahead of strict
// ReadConfig so an invalid looking-glass auth-mode or AC-21 credential
// exposure is reported under config-lg-invalid rather than hidden behind a
// loader refusal. Target self-signed capability is passed separately from the
// config read handle.
func checkLGListeners(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, isTree := ctx.Tree.(*zeconfig.Tree)
	if !isTree {
		panic("BUG: hub: the looking-glass listener doctor check ran without a parsed config tree")
	}
	target := zeconfig.LGTargetCapability{
		Store:      ctx.TargetStore,
		InspectErr: ctx.TargetStoreInspectErr,
	}
	if target.Store == zeconfig.LGStoreUnknown {
		if ctx.Store != nil {
			target.Store = zeconfig.LGStorePresent
		} else {
			target.Store = zeconfig.LGStoreAbsent
		}
	}
	return lgListenerDiagnosticsWithTarget(tree, target)
}
