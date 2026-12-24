// Design: docs/architecture/doctor-and-health-checks.md -- one busy listener draws one finding
// Related: checks_listener.go -- checkListeners, which leaves the endpoint to the service's check

package doctor

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: spec-doctor-coverage-7-bgp-plugins AC-25: an offline ze doctor on
// a config whose BMP receiver port is taken reports it once, under the code the
// running receiver uses, as the warning every other busy listener draws.
// PREVENTS: the generic listener probe adding a second finding for one fault.
func TestDoctorBusyBMPReceiverDrawsOneFinding(t *testing.T) {
	var lc net.ListenConfig
	holder, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = holder.Close() })
	host, port, err := net.SplitHostPort(holder.Addr().String())
	require.NoError(t, err)

	rows, tree := runChecks(writeTestConfig(t, fmt.Sprintf(`
environment {
    bmp {
        enabled true;
        server main { ip %s; port %s; }
    }
}
`, host, port)))
	require.NotNil(t, tree, "the config loads: %+v", rows)

	var about []diagnostic.Diagnostic
	for i := range rows {
		if strings.Contains(rows[i].Message, holder.Addr().String()) {
			about = append(about, rows[i])
		}
	}
	require.Len(t, about, 1, "one fault draws one finding: %+v", about)
	assert.Equal(t, "doctor-bmp-receiver-not-listening", about[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, about[0].Severity)
}
