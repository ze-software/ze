// Design: docs/architecture/fleet-config.md -- reporting a hub session that cannot open
// Related: session_failure.go -- classifySessionFailure and Diagnostic under test
// Related: client.go -- runConnection and logReconnectWarning under test
//
// VALIDATES: a hub whose chain holds a CA that may not sign certificates is refused by the
// connection itself, before the token is sent, and the operator reads one fix, the reissue
// of that CA, in the doctor row and in the reconnect warning.
// PREVENTS: advice to run ze init for a chain ze init cannot repair, and a second fix inside
// the error text of either one.

package managed

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestPathRuleRefusalGivesItsOwnFix(t *testing.T) {
	const wantFix = "reissue that CA certificate with keyCertSign in its key usage"
	chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageNoBit)
	server := chain.Serve(t, 0)

	var got HubSessionFailure
	err := runConnection(t.Context(), &ClientConfig{
		Name: "edge-01", Server: server.Address, Token: testHubToken, HubRoot: chain.Root, SourceAddress: "auto",
		ConnectTimeout:   2 * time.Second,
		OnSessionFailure: func(f HubSessionFailure) { got = f },
	}, newBackoff(time.Second, time.Minute, 0))
	certpathtest.RequireRefusal(t, err)
	require.Equal(t, HubSessionStepHandshake, got.Step)
	require.Equal(t, HubSessionCauseCertOther, got.Cause)

	rows := diagnoseHubSessionState(&ClientState{Running: true, LastFailure: got}, time.Now())
	require.Len(t, rows, 1)
	require.Equal(t, CodeDoctorHubCertificateUnverified, rows[0].Code)
	require.Equal(t, wantFix, rows[0].Fix)
	require.Contains(t, rows[0].Message, "does not set keyCertSign")
	require.NotContains(t, rows[0].Message, "fix: ")
	require.NotContains(t, rows[0].Message, "ze init --managed")

	var buf syncLogBuffer
	capture := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	origLogger := logger
	logger = func() *slog.Logger { return capture }
	t.Cleanup(func() { logger = origLogger })
	logReconnectWarning(time.Second, err)
	logged := buf.String()
	require.Contains(t, logged, "code="+CodeDoctorHubCertificateUnverified)
	require.Contains(t, logged, `fix="`+wantFix+`"`)
	require.Contains(t, logged, "does not set keyCertSign")
	require.NotContains(t, logged, "fix: ")
	require.NotContains(t, logged, "ze init --managed")
}
