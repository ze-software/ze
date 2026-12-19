// Design: docs/architecture/doctor-and-health-checks.md -- the authorization entries that decide nothing
// Overview: register.go -- the init() that installs the check and its code
// Related: authz_match.go -- unknownMatchEntry, the finding and its fix

package infra

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeDoctorAuthzMatchUnknownCommand names an authorization entry that begins no
// command line. The warning of a profile load and the doctor check both carry it.
const codeDoctorAuthzMatchUnknownCommand = "doctor-authz-match-unknown-command"

// authzMatchCode is the explanation `ze show diagnostic` prints for the code.
var authzMatchCode = diagnostic.CodeMeta{
	Code:  codeDoctorAuthzMatchUnknownCommand,
	Title: "Authorization entry matches no command",
	Description: "The match of an authorization entry begins no command line, so a deny entry refuses nothing " +
		"and an allow entry grants nothing. Either the entry is misspelled, or it leaves out a value that the " +
		"command shows between its words: `request peer pause` is written `request peer <selector> pause`, and Ze " +
		"compares an entry with the value in that place. The finding names the profile and the entry, and says what to " +
		"write. Ze judges the commands it was built with and those of the YANG modules its plugins declare that Ze " +
		"could read. An entry with regex true is not judged.",
	Examples: []string{"ze doctor", "ze show diagnostic " + codeDoctorAuthzMatchUnknownCommand},
}

// authzMatchDoctorCheck reports each such entry of the configuration doctor reads.
var authzMatchDoctorCheck = diagnostic.DoctorCheck{
	Name:         "authz-match",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2014,
	Component:    "authz",
	Dependencies: []string{"authorization-profiles"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorAuthzMatchUnknownCommand},
	Check:        checkAuthzMatch,
}

// checkAuthzMatch answers one warning for each prefix entry of the profiles the
// configuration defines that begins no command line.
//
// A nil tree is the missing-config phase, which this check does not run in, and a
// context carrying anything else is a runner defect the runner's own type assertion
// reports (doctorTree, internal/component/doctor/registry.go).
func checkAuthzMatch(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards authzMatchDoctorCheck -- a context that carries no config tree is the runner's defect, which doctorTree reports, and not a configuration with no bad entry.
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	system := tree.GetContainer("system")
	if system == nil {
		return nil
	}
	authorization := system.GetContainer("authorization")
	if authorization == nil {
		return nil
	}
	unknown, err := unknownMatchEntries(operatorProfiles(authorization.GetList("profile")))
	if err != nil {
		var message textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorAuthzMatchUnknownCommand,
			Severity: diagnostic.SeverityError,
			Message:  message.Str("the authorization entries were not checked: ").Err(err).String(),
			Path:     "system/authorization",
			Fix:      "Contact your Ze maintainer for a corrected build.",
		}}
	}
	findings := make([]diagnostic.Diagnostic, 0, len(unknown))
	for i := range unknown {
		refusal := unknown[i].refusal()
		var message, path textbuf.Buffer
		findings = append(findings, diagnostic.Diagnostic{
			Code:     codeDoctorAuthzMatchUnknownCommand,
			Severity: diagnostic.SeverityWarning,
			Message:  message.Str(refusal.Problem()).Str("; ").Str(refusal.Why()).String(),
			Path: path.Str("system/authorization/profile[").Str(unknown[i].profile).Str("]/").Str(unknown[i].section).
				Str("/entry[").Uint(uint64(unknown[i].number)).Byte(']').String(),
			Fix: refusal.Fix(),
		})
	}
	return findings
}
