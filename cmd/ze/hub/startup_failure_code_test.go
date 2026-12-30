// Design: docs/architecture/doctor-and-health-checks.md -- every problem site names a doctor code
// Related: main.go -- logStartupFailure

package hub

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: the log line of a failed start names the code of its cause. A
// refusal the operator can correct is doctor-start-refused and raises no event.
// A command table two builtins broke is doctor-internal-defect and raises one.
// PREVENTS: a bad setting reported under the code that says "Nothing in the
// configuration causes it", which sends the operator to the maintainer.
//
// MUTATION: log diagnostic.CodeDoctorInternalDefect on the last line of
// logStartupFailure, and the first case is red. Drop ErrWireMethodHeld from reportBuiltinDefect, and the
// second case is red.
func TestStartupFailureCodeFollowsTheCause(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		code   string
		events int
	}{
		{"bad setting", errors.New("unknown keyword"), codeDoctorStartRefused, 0},
		{"wire collision", fmt.Errorf("%w: ze:x", plugindispatch.ErrWireMethodHeld), diagnostic.CodeDoctorInternalDefect, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinLogEnv(t)
			slogutil.ResetSystemLogConfig()
			t.Cleanup(slogutil.ResetSystemLogConfig)
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			stage := "stage of " + tc.name

			stderrDuringRun(t, func() int {
				logStartupFailure(stage, tc.cause)
				return 0
			})

			entries, err := slogutil.GlobalLogRing().Snapshot(0, "error", "daemon")
			require.NoError(t, err)
			var codes []any
			for _, entry := range entries {
				attrs, attrErr := entry.Attributes()
				require.NoError(t, attrErr)
				if attrs["stage"] == stage {
					codes = append(codes, attrs["code"])
				}
			}
			require.Equal(t, []any{tc.code}, codes)
			require.Len(t, report.Errors(0), tc.events)
		})
	}
}
