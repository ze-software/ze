// Design: docs/architecture/api/process-protocol.md -- "Runtime inspection", the host fallback
// Related: raw_no_inspect_fixture.go -- the plugin under test

package fixture

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// rawDaemonStep is one exchange of the scripted daemon: what it sends, or the
// line it must read.
type rawDaemonStep struct {
	send string
	want string
}

// playRawDaemon runs the steps against the plugin's side of a pipe, and answers
// what went wrong. It closes its end when the script ends, so a plugin that
// waits for more fails.
func playRawDaemon(conn net.Conn, steps []rawDaemonStep) <-chan []string {
	unexpected := make(chan []string, 1)
	go func() {
		defer conn.Close() //nolint:errcheck // the end of the script
		in, out := rpc.NewFrameReader(conn), rpc.NewFrameWriter(conn)
		var wrong []string
		for _, step := range steps {
			if step.send != "" {
				if err := out.Write([]byte(step.send)); err != nil {
					wrong = append(wrong, "send "+step.send+": "+err.Error())
				}
				continue
			}
			line, err := in.Read()
			if err != nil {
				wrong = append(wrong, "want "+step.want+": "+err.Error())
				break
			}
			if string(line) != step.want {
				wrong = append(wrong, "want "+step.want+", got "+string(line))
			}
		}
		unexpected <- wrong
	}()
	return unexpected
}

func rawWirePair(t *testing.T) (rawPluginWire, net.Conn) {
	t.Helper()
	plugin, daemon := net.Pipe()
	t.Cleanup(func() { plugin.Close() }) //nolint:errcheck,gosec // the test is over
	return rawPluginWire{in: rpc.NewFrameReader(plugin), out: rpc.NewFrameWriter(plugin)}, daemon
}

// VALIDATES: the five stages run in order, then runtime-inspect is refused as
// an unknown method and bye is acknowledged and ends the plugin.
// PREVENTS: a plugin that answers runtime-inspect, which would leave the host
// fallback unproven.
func TestRawNoInspectWire(t *testing.T) {
	wire, daemon := rawWirePair(t)
	played := playRawDaemon(daemon, []rawDaemonStep{
		{want: `#1 ze-plugin-engine:declare-registration {"protocol-version":1}`},
		{send: "#1 ok"},
		{send: "#1 ze-plugin-callback:configure {}"},
		{want: "#1 ok"},
		{want: "#2 ze-plugin-engine:declare-capabilities {}"},
		{send: "#2 ok"},
		{send: "#2 ze-plugin-callback:share-registry {}"},
		{want: "#2 ok"},
		{want: "#3 ze-plugin-engine:ready {}"},
		{send: "#3 ok"},
		{send: `#4 ze-plugin-callback:runtime-inspect {"kind":"goroutines"}`},
		{want: `#4 error {"code":"error","message":"unknown method: ze-plugin-callback:runtime-inspect"}`},
		{send: `#5 ze-plugin-callback:bye {"reason":"shutdown"}`},
		{want: "#5 ok"},
	})
	require.NoError(t, wire.start([]byte(`{"protocol-version":1}`)))
	require.NoError(t, wire.serve())
	assert.Empty(t, <-played)
}

// VALIDATES: a stage the daemon refuses ends the plugin with the daemon's text.
func TestRawNoInspectReportsARefusedStage(t *testing.T) {
	wire, daemon := rawWirePair(t)
	played := playRawDaemon(daemon, []rawDaemonStep{
		{want: "#1 ze-plugin-engine:declare-registration {}"},
		{send: `#1 error {"message":"no protocol version"}`},
	})
	err := wire.start([]byte("{}"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no protocol version")
	assert.Empty(t, <-played)
}

// VALIDATES: a daemon that closes the connection ends the plugin with no error.
func TestRawNoInspectEndsWithTheConnection(t *testing.T) {
	wire, daemon := rawWirePair(t)
	played := playRawDaemon(daemon, nil)
	require.NoError(t, wire.serve())
	assert.Empty(t, <-played)
}
