package doctor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// runDoctorJSON answers the document `ze doctor <args> '|' json` renders and
// the code that route exits on: the local route's answer (answerLocal), its
// payload encoded as the typed chain encodes it before `| json` formats it
// (command renderLocalPayload), and its code, which exitNotReady sets to 1 for
// a box that is not ready. The retired `--json` flag printed the same fields.
func runDoctorJSON(t *testing.T, args ...string) (string, int) {
	t.Helper()
	answer := command.AnswerLocal(answerLocal, commandtest.Args(args...))
	return payloadJSON(t, answer.Payload), answer.Code
}

// payloadJSON answers payload as the JSON a typed `| json` chain renders it
// from: encoding/json over the answer, as the chain encodes it.
func payloadJSON(t *testing.T, payload any) string {
	t.Helper()
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	return string(encoded)
}

// VALIDATES: `--json` is refused by name on the local route, before the
// handler runs, with the ordinary refusal of a flag doctor does not declare
// (command.RefuseUndeclaredFlags): the command's help as the fix, no pipe
// named in its place.
// PREVENTS: `ze doctor --json` reaching the checks with the flag dropped in
// silence, or answered with a spelling that replaced it.
func TestDoctorRefusesTheJSONFlag(t *testing.T) {
	var answer string
	var code int
	var served bool
	stderr := captureStderr(t, func() { answer, code, served = command.ServeLocal(doctorPath+" --json", "") })
	require.True(t, served, "no local route served doctor")
	require.Equal(t, 1, code)
	require.Empty(t, answer, "a refused flag ran the checks")
	require.Contains(t, stderr, `unexpected flag "--json"`)
	require.Contains(t, stderr, `fix: show command help "doctor"`)
	require.NotContains(t, stderr, "doctor | json")
}

// VALIDATES: the local route answers a box that is not ready with exit code
// 1 whether renderDoctor draws it or a typed chain renders it, and the
// daemon's producer (Answer) keeps answering it as data with code 0.
// PREVENTS: `ze doctor '|' json` exiting 0 on a box that is not ready, which
// `ze doctor --json` never did.
// Method: Answer runs on the local route, as TestDoctorAnswerReportsAllAccountsExcluded
// drives it: on the daemon route command.CallerPath refuses a config file
// outside the daemon's config directories before any check runs, and this
// test registers none. The code-0 answer is Answer's own (it never applies
// exitNotReady), so the route does not decide it.
func TestDoctorLocalRouteExitsOneWhenNotReady(t *testing.T) {
	out, code := runDoctorJSON(t, "config", "/nonexistent/ze.conf")
	require.Equal(t, 1, code, "not-ready answer on the local route: %s", out)

	daemon := command.AnswerLocal(func(v command.ValidatedArgs) command.LocalAnswer {
		return Answer(v, nil)
	}, commandtest.Args("config", "/nonexistent/ze.conf"))
	readiness, ok := daemon.Payload.(readinessAnswer)
	require.True(t, ok, "daemon producer answered %T (diagnostic: %s)", daemon.Payload, daemon.Diagnostic)
	require.False(t, readiness.Ready)
	require.Equal(t, 0, daemon.Code, "the daemon route answers a not-ready result as data")
}
