// Design: docs/architecture/api/process-protocol.md -- authenticated instance identity.
package sdk

import (
	"encoding/json"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// InstanceName returns the configured plugin name acknowledged by the engine
// at Stage 1. Before that acknowledgment it returns an empty string.
func (p *Plugin) InstanceName() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.instanceName
}

func (p *Plugin) acceptInstanceName(answer json.RawMessage) error {
	var out rpc.DeclareRegistrationOutput
	if err := json.Unmarshal(answer, &out); err != nil {
		return err
	}
	p.mu.Lock()
	p.instanceName = out.PluginName
	p.mu.Unlock()
	return nil
}

// ReplayResultVersion returns the optional replay-result protocol version the
// host advertised in its Stage 1 declare-registration answer. Zero means the
// host omitted the field or does not advertise replay-result support.
// Safe for concurrent use.
func (p *Plugin) ReplayResultVersion() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.replayResultVersion
}

// SupportsReplayResult reports whether the host positively advertised
// rpc.ReplayResultVersionV1 in its Stage 1 answer. An older host omitting the
// field, or a host advertising an unknown version, returns false.
// Safe for concurrent use.
func (p *Plugin) SupportsReplayResult() bool {
	return p.ReplayResultVersion() == rpc.ReplayResultVersionV1
}

func (p *Plugin) acceptReplayResultVersion(answer json.RawMessage) error {
	var out rpc.DeclareRegistrationOutput
	if len(answer) > 0 {
		if err := json.Unmarshal(answer, &out); err != nil {
			return err
		}
	}
	version := max(out.ReplayResultVersion, 0)
	p.mu.Lock()
	p.replayResultVersion = version
	p.mu.Unlock()
	return nil
}
