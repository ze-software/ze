// Design: docs/architecture/plugin/plugin-system.md -- Stage 1 declaration judge and schema diagnostic registrations.
// Related: stage1_checks.go -- JudgeDeclaration.
// Related: doctor_codes.go -- schema diagnostic and event codes.

package stage1

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

func init() {
	registerDoctorCodes()
	plugin.SetDeclarationJudge(JudgeDeclaration)
}
