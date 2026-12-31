// Design: docs/architecture/api/process-protocol.md -- "Timeout", the bound on a startup stage with no progress
// Related: startup_withhold_fixture.go -- the plugin under test

package fixture

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentLines is a connection that keeps what was written to it.
type sentLines struct {
	net.Conn
	lines []string
}

func (s *sentLines) Write(p []byte) (int, error) {
	s.lines = append(s.lines, string(p))
	return len(p), nil
}

// startupLines is what a plugin writes in its five startup stages.
var startupLines = []string{
	"#1 ze-plugin-engine:declare-registration {}\n",
	"#1 ok\n",
	"#2 ze-plugin-engine:declare-capabilities {}\n",
	"#2 ok\n",
	"#3 ze-plugin-engine:ready {}\n",
}

// VALIDATES: each mode sends every message before the one it withholds, and
// neither that one nor any after it, while the writer is told all were sent.
// PREVENTS: a fault mode that lets the startup go on, or stops it a stage early.
func TestWithholdingConnGoesSilentAtTheChosenMessage(t *testing.T) {
	for _, test := range []struct {
		mode     string
		sent     int
		withheld string
	}{
		{mode: "nothing", sent: 5},
		{mode: "configure-answer", sent: 1, withheld: "ok\n"},
		{mode: "declare-capabilities", sent: 2, withheld: "ze-plugin-engine:declare-capabilities\n"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			verb, err := startupWithholdVerb([]string{test.mode})
			require.NoError(t, err)
			wire := &sentLines{}
			marker := filepath.Join(t.TempDir(), "withheld")
			conn := &withholdingConn{Conn: wire, verb: verb, marker: marker}
			for _, line := range startupLines {
				n, err := conn.Write([]byte(line))
				require.NoError(t, err)
				assert.Equal(t, len(line), n)
			}
			assert.Equal(t, startupLines[:test.sent], wire.lines)
			assert.Equal(t, test.withheld != "", conn.silent.Load())
			written, err := os.ReadFile(marker)
			if test.withheld == "" {
				assert.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.withheld, string(written))
		})
	}
}

// VALIDATES: anything but one known message name is refused.
func TestStartupWithholdRefusesAnUnknownMessage(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"ready"}, {"nothing", "nothing"}} {
		_, err := startupWithholdVerb(args)
		assert.Error(t, err, "arguments %q", args)
	}
}

// VALIDATES: the end of a silent plugin is no fixture failure, and every other
// failed end is one.
// PREVENTS: a fault mode that never withheld its message passing as a stall.
func TestStartupWithholdOutcome(t *testing.T) {
	ended := errors.New("connection closed")

	assert.NoError(t, startupWithholdOutcome(rawVerbOK, true, ended))
	assert.ErrorIs(t, startupWithholdOutcome(rawVerbOK, false, ended), ended)
	assert.Error(t, startupWithholdOutcome(rawVerbOK, false, nil))
	assert.NoError(t, startupWithholdOutcome("", false, nil))
	assert.ErrorIs(t, startupWithholdOutcome("", false, ended), ended)
}
