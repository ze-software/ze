// Design: docs/architecture/cli/output-and-pipes.md -- SSH PTY and ZE_CLI_WIDTH forwarding and validation.
package ssh

import (
	"bytes"
	"errors"
	"iter"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	sshWidthPeerRow1 = `{"address":"192.0.2.10","asn":65001,"description":"upstream-transit-west","peer":"edge1","prefixes":1200,"state":"established"}`
	sshWidthPeerRow2 = `{"address":"192.0.2.20","asn":65002,"description":"upstream-transit-east","peer":"edge2","prefixes":3400,"state":"established"}`
	sshWidthPeersDoc = `{"peers":[` + sshWidthPeerRow1 + `,` + sshWidthPeerRow2 + `]}`
)

func sshWidthPeerRecords() iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		r1 := rpc.RawRow(sshWidthPeerRow1)
		if !yield(rpc.RowRecord{Item: &r1}) {
			return
		}
		r2 := rpc.RawRow(sshWidthPeerRow2)
		yield(rpc.RowRecord{Item: &r2})
	}
}

// runRawSSHExecWithOptions runs one SSH exec command with optional PTY width
// and ordered environment pairs (allowing duplicate-key tests).
func runRawSSHExecWithOptions(
	t *testing.T,
	server *Server,
	line string,
	ptyWidth int,
	envPairs [][2]string,
) (stdout, stderr string, runErr error) {
	t.Helper()
	client, err := gossh.Dial("tcp", server.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test server key is generated per run.
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	session, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	if ptyWidth > 0 {
		require.NoError(t, session.RequestPty("xterm-256color", 40, ptyWidth, gossh.TerminalModes{}))
	}
	for _, pair := range envPairs {
		require.NoError(t, session.Setenv(pair[0], pair[1]))
	}
	var out, errOut bytes.Buffer
	session.Stdout = &out
	session.Stderr = &errOut
	runErr = session.Run(line)
	return out.String(), errOut.String(), runErr
}

// TestSSHExecForwardsPTYAndEnvWidthToPipeRenderer proves that SSH exec
// forwards terminal width into BOTH whole-document answers (writeExecAnswer)
// and streamed row-generator answers (writeExecRecords -> RenderRecordsWithOptions),
// prefers PTY window width over ZE_CLI_WIDTH, treats absent width as unbounded
// horizontal (C-1(a)), keeps | json byte-identical across widths, and refuses
// malformed or duplicate ZE_CLI_WIDTH on both exec and interactive routes.
//
// VALIDATES: AC-6 SSH exec width plumbing and boundary validation.
// PREVENTS: ZE_CLI_WIDTH ignored on writeExecRecords, PTY width overridden by
// env width, or forged ZE_CLI_WIDTH accepted silently.
func TestSSHExecForwardsPTYAndEnvWidthToPipeRenderer(t *testing.T) {
	t.Setenv("ze.cli.format", "text")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	t.Run("whole document and streamed records honor ZE_CLI_WIDTH and PTY precedence", func(t *testing.T) {
		docSrv := answerServer(t, func(string) (*plugin.Response, error) {
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data:   plugin.RawJSON(sshWidthPeersDoc),
			}, nil
		})
		recSrv := answerServer(t, func(string) (*plugin.Response, error) {
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data:   plugin.Records{Key: "peers", Rows: sshWidthPeerRecords()},
			}, nil
		})

		for _, tc := range []struct {
			name string
			srv  *Server
		}{
			{name: "whole-document", srv: docSrv},
			{name: "streamed-records", srv: recSrv},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// Absent width: unbounded horizontal per C-1(a).
				unbounded, stderr, err := runRawSSHExecWithOptions(t, tc.srv, "show bgp peer | text", 0, nil)
				require.NoError(t, err, stderr)
				firstLine, _, _ := strings.Cut(unbounded, "\n")
				assert.Contains(t, firstLine, "address")
				assert.Contains(t, firstLine, "description")
				assert.Contains(t, firstLine, "state")

				// Medium ZE_CLI_WIDTH=62: auto-transposes (horizontal 70 > 62, transposed 57 <= 62).
				transposed, stderr, err := runRawSSHExecWithOptions(t, tc.srv, "show bgp peer | text", 0,
					[][2]string{{sshclient.EnvCLIWidth, "62"}})
				require.NoError(t, err, stderr)
				transposedFirst, _, _ := strings.Cut(transposed, "\n")
				assert.Contains(t, transposedFirst, "address")
				assert.Contains(t, transposedFirst, "192.0.2.10")
				assert.Contains(t, transposedFirst, "192.0.2.20")

				// Narrow ZE_CLI_WIDTH=40: stacked vertical blocks.
				vertical, stderr, err := runRawSSHExecWithOptions(t, tc.srv, "show bgp peer | text", 0,
					[][2]string{{sshclient.EnvCLIWidth, "40"}})
				require.NoError(t, err, stderr)
				blocks := strings.Split(strings.TrimSpace(vertical), "\n\n")
				require.Len(t, blocks, 2, "expected 2 stacked vertical blocks, got:\n%s", vertical)
				assert.Contains(t, blocks[0], "192.0.2.10")
				assert.NotContains(t, blocks[0], "192.0.2.20")
				assert.Contains(t, blocks[1], "192.0.2.20")

				// PTY width (40) takes precedence over ZE_CLI_WIDTH (120).
				ptyWins, stderr, err := runRawSSHExecWithOptions(t, tc.srv, "show bgp peer | text", 40,
					[][2]string{{sshclient.EnvCLIWidth, "120"}})
				require.NoError(t, err, stderr)
				ptyBlocks := strings.Split(strings.TrimSpace(strings.ReplaceAll(ptyWins, "\r\n", "\n")), "\n\n")
				require.Len(t, ptyBlocks, 2, "PTY width 40 must beat ZE_CLI_WIDTH=120, got:\n%s", ptyWins)

				// Structured | json stays byte-identical across widths.
				wideJSON, stderr, err := runRawSSHExecWithOptions(t, tc.srv, "show bgp peer | json", 0,
					[][2]string{{sshclient.EnvCLIWidth, "120"}})
				require.NoError(t, err, stderr)
				narrowJSON, stderr, err := runRawSSHExecWithOptions(t, tc.srv, "show bgp peer | json", 0,
					[][2]string{{sshclient.EnvCLIWidth, "40"}})
				require.NoError(t, err, stderr)
				assert.Equal(t, wideJSON, narrowJSON)
			})
		}
	})

	t.Run("bounds 1 and 10000 accepted", func(t *testing.T) {
		for _, raw := range []string{"1", "10000"} {
			width, err := execCLIWidth([]string{sshclient.EnvCLIWidth + "=" + raw}, routeSSHExec)
			require.NoError(t, err, raw)
			assert.Positive(t, width)
			_, err = parseSessionRequest([]string{sshclient.EnvCLIWidth + "=" + raw})
			require.NoError(t, err, raw)
		}
	})

	t.Run("invalid and duplicate ZE_CLI_WIDTH refused on exec and interactive routes", func(t *testing.T) {
		var dispatched atomic.Bool
		srv := answerServer(t, func(string) (*plugin.Response, error) {
			dispatched.Store(true)
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(sshWidthPeersDoc)}, nil
		})

		invalidValues := []string{"0", "-5", "10001", "abc", "+80", "", "80 "}
		for _, bad := range invalidValues {
			stdout, stderr, err := runRawSSHExecWithOptions(t, srv, "show bgp peer | text", 0,
				[][2]string{{sshclient.EnvCLIWidth, bad}})
			require.Error(t, err, "bad ZE_CLI_WIDTH=%q must be refused", bad)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, sshclient.EnvCLIWidth)
			assert.Contains(t, stderr, routeSSHExec)

			_, reqErr := parseSessionRequest([]string{sshclient.EnvCLIWidth + "=" + bad})
			require.Error(t, reqErr, "interactive route must refuse ZE_CLI_WIDTH=%q", bad)
			_, isOperErr := errors.AsType[*opererr.Error](reqErr)
			assert.True(t, isOperErr, "refusal must be *opererr.Error, got %T", reqErr)
			assert.ErrorContains(t, reqErr, sshclient.EnvCLIWidth)
			assert.ErrorContains(t, reqErr, routeInteractiveSSH)
		}

		// Duplicate ZE_CLI_WIDTH refused on both routes.
		stdout, stderr, err := runRawSSHExecWithOptions(t, srv, "show bgp peer | text", 0,
			[][2]string{
				{sshclient.EnvCLIWidth, "80"},
				{sshclient.EnvCLIWidth, "100"},
			})
		require.Error(t, err, "duplicate ZE_CLI_WIDTH must be refused")
		assert.Empty(t, stdout)
		assert.Contains(t, stderr, sshclient.EnvCLIWidth)
		assert.Contains(t, stderr, "more than once")

		_, dupErr := parseSessionRequest([]string{
			sshclient.EnvCLIWidth + "=80",
			sshclient.EnvCLIWidth + "=100",
		})
		require.Error(t, dupErr)
		_, isOperErr := errors.AsType[*opererr.Error](dupErr)
		assert.True(t, isOperErr, "duplicate refusal must be *opererr.Error, got %T", dupErr)
		assert.ErrorContains(t, dupErr, sshclient.EnvCLIWidth)
		assert.ErrorContains(t, dupErr, routeInteractiveSSH)

		assert.False(t, dispatched.Load(), "no handler runs when ZE_CLI_WIDTH is refused")
	})
}
