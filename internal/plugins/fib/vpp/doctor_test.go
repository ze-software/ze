// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- doctor checks for no writer and route failure age

package fibvpp

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestFIBVPPNoWriterDoctor verifies AC-8: fib-vpp-no-writer reports non-FIB-source,
// non-disconnected unreachable causes with diagnostic code doctor-fib-vpp-no-writer
// and stays silent when a writer is open, before startup, on errFibSource, or on
// core.ErrNotConnected.
func TestFIBVPPNoWriterDoctor(t *testing.T) {
	meta := diagnostic.Lookup(codeNoWriter)
	require.NotNil(t, meta, "code %s must be registered", codeNoWriter)

	findings, err := answerDoctorCheck(noWriterCheckName, nil, errFibVPPNoConnector)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeNoWriter, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
	assert.True(t, strings.HasPrefix(findings[0].Message, "fib-vpp: "))
	assert.NotContains(t, findings[0].Message, "fib-vpp: fib-vpp:")
	assert.Contains(t, findings[0].Message, "vpp component is not running")
	assert.NotContains(t, findings[0].Message, "ze doctor")
	assert.NotContains(t, findings[0].Message, "configure 'vpp { }'")
	assert.Equal(t, "ze doctor", findings[0].Fix)

	channelErr := fmt.Errorf("fib-vpp: open a GoVPP channel: %w; run 'ze doctor' to see why VPP is not answering",
		errors.New("stream quota exhausted"))
	findings, err = answerDoctorCheck(noWriterCheckName, nil, channelErr)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeNoWriter, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
	assert.True(t, strings.HasPrefix(findings[0].Message, "fib-vpp: "))
	assert.NotContains(t, findings[0].Message, "fib-vpp: fib-vpp:")
	assert.Contains(t, findings[0].Message, "stream quota exhausted")
	assert.NotContains(t, findings[0].Message, "ze doctor")
	assert.NotContains(t, findings[0].Message, "run '")
	assert.NotEmpty(t, findings[0].Fix)

	findings, err = answerDoctorCheck(noWriterCheckName, newFibVPP(&mockBackend{}), nil)
	require.NoError(t, err)
	assert.Empty(t, findings)

	findings, err = answerDoctorCheck(noWriterCheckName, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, findings)

	findings, err = answerDoctorCheck(noWriterCheckName, nil, fmt.Errorf("%w: retval -1", errFibSource))
	require.NoError(t, err)
	assert.Empty(t, findings, "errFibSource belongs to fib-vpp-stale-routes")

	findings, err = answerDoctorCheck(noWriterCheckName, nil, fmt.Errorf("fib-vpp: %w", core.ErrNotConnected))
	require.NoError(t, err)
	assert.Empty(t, findings, "disconnected VPP socket belongs to doctor-vpp-unreachable")
}

// TestFIBVPPRouteFailureAge verifies AC-1 / AC-13 (Decision C-2): routeFailure
// preserves its earliest firstFailed timestamp across repeated failures until
// the route succeeds and clears, clamps negative clock skew to 0s, and includes
// the failure age in failedRoute.message().
func TestFIBVPPRouteFailureAge(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	ch := &testChannel{}
	f := openBoundWriter(t, ch, stillConnected)
	f.now = func() time.Time { return now }

	const target = "10.10.0.0/24"
	ch.retval = -6
	f.processEvent(makeBatch(mainRoute(routeaction.Add, target)))

	// Re-failing 45s later must preserve the original firstFailed timestamp.
	now = now.Add(45 * time.Second)
	f.processEvent(makeBatch(mainRoute(routeaction.Add, target)))

	// Advance to +2m5s and inspect doctor finding age.
	now = now.Add(80 * time.Second)
	findings, err := answerDoctorCheck(routeFailuresCheckName, f, nil)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "(failing for 2m5s)")

	// Negative clock skew clamps cleanly to 0s instead of printing a negative duration.
	now = now.Add(-5 * time.Minute)
	findings, err = answerDoctorCheck(routeFailuresCheckName, f, nil)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "(failing for 0s)")

	// Success clears firstFailed so a later failure at t0+5m resets age to 0s.
	now = time.Unix(1_700_000_000, 0).UTC().Add(5 * time.Minute)
	ch.retval = 0
	f.processEvent(makeBatch(mainRoute(routeaction.Add, target)))
	findings, err = answerDoctorCheck(routeFailuresCheckName, f, nil)
	require.NoError(t, err)
	assert.Empty(t, findings)

	ch.retval = -6
	f.processEvent(makeBatch(mainRoute(routeaction.Add, target)))
	findings, err = answerDoctorCheck(routeFailuresCheckName, f, nil)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "(failing for 0s)")
}
