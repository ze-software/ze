// Design: docs/architecture/config/environment.md -- environment validation authority.
// Related: cmd_validate.go -- the environment-only local invocation.

package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// environmentValidationAnswer uses the same registered-type, recorded-range,
// and startup ze.* / ZE_* scan authority as doctor. Secret values are never
// copied into the result.
func environmentValidationAnswer(command.ValidatedArgs) command.LocalAnswer {
	invalid := env.InvalidValues()
	findings := config.ScanEnvironmentFindings(nil)
	diags := make([]diagnostic.Diagnostic, 0, len(invalid)+len(findings))
	reportedInvalid := make(map[string]bool, len(invalid))
	var reason textbuf.Buffer
	for _, value := range invalid {
		reportedInvalid[env.Normalize(value.Key)] = true
		var message, fix textbuf.Buffer
		message.Str("Environment variable ").Str(value.Key).Str(" is not a valid ").Str(value.Type)
		if value.Kind == env.InvalidOutOfRange {
			message.Str(" in the range ").Str(value.Range)
		}
		message.Str("; Ze cannot use the configured value.")
		fix.Str("env ").Str(value.Key).Byte('=').Str(value.Example).
			Str(" ze config validate --limit environment")
		diags = append(diags, diagnostic.Diagnostic{
			Code: diagnostic.CodeDoctorEnvInvalidValue, Severity: diagnostic.SeverityError,
			Message: message.String(), Path: value.Key, Expected: value.Type,
			Fix: fix.String(),
		})
		reason.Str(message.String()).Byte('\n').Str(fix.String()).Byte('\n')
	}
	for i := range findings {
		f := &findings[i]
		if f.Kind == env.ScanFindingInvalidValue && reportedInvalid[env.Normalize(f.Key)] {
			continue
		}
		code := config.ScanFindingCode(f.Kind)
		if code == "" {
			continue
		}
		diags = append(diags, diagnostic.Diagnostic{
			Code:     code,
			Severity: diagnostic.SeverityError,
			Message:  f.Detail,
			Path:     f.Key,
			Fix:      f.Fix,
		})
		reason.Str(f.Detail).Byte('\n').Str(f.Fix).Byte('\n')
	}
	valid := len(diags) == 0
	answer := command.LocalAnswer{Payload: diagnostic.NewValidateResult("environment", valid, diags, nil)}
	if !valid {
		answer.Code = exitInvalid
		answer.Diagnostic = reason.String()
	}
	return answer
}
