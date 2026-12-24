// Design: docs/architecture/api/process-protocol.md -- the network instance of an execute-command request
// Related: sdk_callbacks.go -- OnExecuteCommand and OnExecuteInstanceCommand

package sdk

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: spec-vrf-4a AC-2: a request that names a network instance is
// refused by a plugin whose handler takes none, and reaches the handler that
// takes one with the name and the table. The bare request reaches both.
// PREVENTS: a plugin that knows no instance answering for one with the data of
// the default instance.
//
// MUTATION: remove the `instance.Name != ""` refusal of refuseInstance, or hand
// `CommandInstance{}` in place of `input.NamedInstance()` in executeCommandAnswer.
func TestExecuteCommandInstanceReachesOnlyAHandlerThatTakesOne(t *testing.T) {
	const (
		bareRequest = `{"serial":"1","command":"show x"}`
		redRequest  = `{"serial":"2","command":"show x","instance":"red","instance-table":1001}`
	)
	send := func(p *Plugin, params string) error {
		_, err := p.callbacks[callbackExecuteCommand](json.RawMessage(params))
		return err
	}

	calls := 0
	plain := &Plugin{callbacks: make(map[string]callbackHandler)}
	plain.OnExecuteCommand(func(string, string, []string, string, []PipeOperation) (string, any, error) {
		calls++
		return rpc.StatusDone, nil, nil
	})
	require.NoError(t, send(plain, bareRequest))
	assert.Equal(t, 1, calls)
	require.ErrorContains(t, send(plain, redRequest), "does not answer in a network instance")
	assert.Equal(t, 1, calls, "the handler ran for an instance it was never told of")

	var instances []CommandInstance
	aware := &Plugin{callbacks: make(map[string]callbackHandler)}
	aware.OnExecuteInstanceCommand(func(instance CommandInstance, _, _ string, _ []string, _ string, _ []PipeOperation) (string, any, error) {
		instances = append(instances, instance)
		return rpc.StatusDone, nil, nil
	})
	require.NoError(t, send(aware, bareRequest))
	require.NoError(t, send(aware, redRequest))
	assert.Equal(t, []CommandInstance{{}, {Name: "red", TableID: 1001}}, instances)
}
