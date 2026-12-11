package support

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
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

// VALIDATES: the retired `--json` flag is refused by name, with the pipe that
// renders the manifest as JSON as its fix, before anything is collected.
// PREVENTS: `--json` read as an unknown flag whose fix names no pipe.
func TestArchiveRefusesTheRetiredJSONFlag(t *testing.T) {
	answer := command.AnswerLocal(Answer, commandtest.Args("--json", "--output", t.TempDir()))
	require.Equal(t, 1, answer.Code)
	require.Nil(t, answer.Payload, "a refused flag collected an archive")
	require.Contains(t, answer.Diagnostic, `unexpected flag "--json"`)
	require.Contains(t, answer.Diagnostic, "request support archive | json")
}
