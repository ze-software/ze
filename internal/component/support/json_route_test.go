package support

import (
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// printArchiveJSON prints on stdout the document `ze request support archive
// <args> '|' json` renders: the local route's answer (Answer), its manifest
// encoded as the typed chain encodes a payload before `| json` formats it. It
// answers the route's exit code. The retired `--json` flag printed the same
// fields.
func printArchiveJSON(validated command.ValidatedArgs) int {
	answer := command.AnswerLocal(Answer, validated)
	if answer.Code != 0 {
		return answer.Code
	}
	encoded, err := json.Marshal(answer.Payload)
	if err != nil {
		return 1
	}
	if _, err := os.Stdout.Write(encoded); err != nil {
		return 1
	}
	return 0
}

// VALIDATES: the retired `--json` flag is refused by name on the local route,
// with the pipe that renders the manifest as JSON as its fix, before the
// handler runs and so before anything is collected: the route refuses a flag
// the path does not declare (command.RefuseUndeclaredFlags).
// PREVENTS: `--json` read as an unknown flag whose fix names no pipe.
// Method: Answer served under its path for this test (the registration lives
// in internal/plugins/support), through command.ServeLocal.
func TestArchiveRefusesTheRetiredJSONFlag(t *testing.T) {
	ran := false
	t.Cleanup(command.AddLocalDataForTest(archivePath, func(validated command.ValidatedArgs) command.LocalAnswer {
		ran = true
		return Answer(validated)
	}))
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	saved := os.Stderr
	os.Stderr = writer
	answer, code, served := command.ServeLocal(archivePath+" --json --output "+t.TempDir(), "")
	os.Stderr = saved
	require.NoError(t, writer.Close())
	stderr, err := io.ReadAll(reader)
	require.NoError(t, err)

	require.True(t, served, "no local route served %s", archivePath)
	require.Equal(t, 1, code)
	require.Empty(t, answer)
	require.False(t, ran, "a refused flag reached the handler, which collects an archive")
	require.Contains(t, string(stderr), `unexpected flag "--json"`)
	require.Contains(t, string(stderr), "fix: request support archive | json")
}
