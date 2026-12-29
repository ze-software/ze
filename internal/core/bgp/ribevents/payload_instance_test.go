// Design: docs/architecture/plugin/rib-storage-design.md -- network-instance scoping on ribevents
// Related: payload_instance.go -- EventNetworkInstance

package ribevents

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/events"
)

// VALIDATES: each event of one network instance states that instance.
// PREVENTS: the engine delivering it as an event of the default instance.
//
// MUTATION: answer "" in one EventNetworkInstance.
func TestPayloadsStateTheirNetworkInstance(t *testing.T) {
	t.Parallel()
	for name, payload := range map[string]any{
		"best-change":        &BestChangeBatch{NetworkInstance: "red"},
		"flowspec-change":    &FlowSpecChange{NetworkInstance: "red"},
		"selection-deferred": &SelectionDeferredEvent{NetworkInstance: "red"},
		"selection-complete": &SelectionCompleteEvent{NetworkInstance: "red"},
	} {
		instance, confined := events.PayloadNetworkInstance(payload)
		assert.Equal(t, "red", instance, name)
		assert.True(t, confined, name)
	}
	for name, payload := range map[string]any{
		"default":  &BestChangeBatch{},
		"nil":      (*BestChangeBatch)(nil),
		"untyped":  "{}",
		"no event": nil,
	} {
		instance, confined := events.PayloadNetworkInstance(payload)
		assert.Empty(t, instance, name)
		assert.True(t, confined, name)
	}
}
