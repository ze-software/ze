// Design: docs/architecture/fleet-config.md -- the rows one label command keeps
// Related: cmd_relay.go -- relayGroupAnswers, relayRowSucceeded

package managed

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the kept rows never pass the total limit, in whatever order the
// devices answer, and the rows that stay are the first ones in name order.
// PREVENTS: a result that depends on which device was fastest, and a hub that
// holds every answer until the last one arrived.
func TestRelayGroupAnswersStayWithinTheLimit(t *testing.T) {
	devices := []string{"d0", "d1", "d2", "d3", "d4", "d5", "d6", "d7"}
	data := json.RawMessage(`"` + strings.Repeat("A", 1_000_000) + `"`)
	const whole = 4 // the fifth row passes 4 MiB

	for name, order := range map[string][]int{
		"in name order": {0, 1, 2, 3, 4, 5, 6, 7},
		"reversed":      {7, 6, 5, 4, 3, 2, 1, 0},
		"mixed":         {5, 0, 7, 2, 6, 1, 4, 3},
	} {
		t.Run(name, func(t *testing.T) {
			g := newRelayGroupAnswers(devices)
			for _, at := range order {
				g.keep(&RelayGroupDeviceResult{Device: devices[at], Status: plugin.StatusDone, Data: data})
				held := 0
				for i := range g.rows {
					held += len(g.rows[i].Data)
				}
				assert.LessOrEqual(t, held, fleet.RelayOutputBytesMax)
			}
			result := g.result("rack=r1", "show version")
			assert.True(t, result.Truncated)
			for i := range result.Devices {
				assert.Equal(t, devices[i], result.Devices[i].Device)
				assert.Equal(t, i >= whole, result.Devices[i].Truncated, devices[i])
				assert.Equal(t, i >= whole, g.isCut(devices[i]), devices[i])
			}
		})
	}
}

// VALIDATES: only a complete answer counts as a success of its device.
func TestRelayRowSucceeded(t *testing.T) {
	for status, want := range map[string]bool{
		plugin.StatusDone:    true,
		plugin.StatusWarning: true,
		plugin.StatusError:   false,
		rpc.VerdictPartial:   false,
		rpc.VerdictAborted:   false,
		rpc.VerdictTruncated: false,
		"":                   false,
	} {
		assert.Equal(t, want, relayRowSucceeded(status), "status %q", status)
	}
}
