// Design: docs/architecture/api/process-protocol.md -- context-aware config verification callbacks
// Related: sdk_callbacks.go -- legacy OnConfigVerify and OnConfigOperationVerify callbacks
// Related: capability_declaration.go -- composeCapabilityVerify preserves Warnings on ConfigVerifyOutput

package sdk

import (
	"encoding/json"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ConfigVerifyWithContextHandler handles context-aware config verification in
// the reload pipeline. It receives the full candidate config sections and the
// optional trusted committing session origin (nil when the engine supplied
// none), returning structured warnings and nil to accept or an error to reject.
type ConfigVerifyWithContextHandler func(sections []ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error)

// ConfigOperationVerifyWithContextHandler handles context-aware operation
// verification. It receives the operation input (including optional Origin) and
// returns structured warnings and nil to accept or an error to reject.
type ConfigOperationVerifyWithContextHandler func(ConfigOperationVerifyInput) ([]rpc.VerifyWarning, error)

// OnConfigVerifyWithContext sets the context-aware handler for config
// verification requests (reload pipeline). It behaves like OnConfigVerify,
// except the handler also receives the optional trusted VerifyOrigin and may
// return structured VerifyWarning entries.
//
// A plugin that registered neither OnConfigApply nor DeclareAppliesNothing is
// still refused before the handler runs.
func (p *Plugin) OnConfigVerifyWithContext(fn ConfigVerifyWithContextHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackConfigVerify] = p.configVerifyWithContextCallback(fn)
}

// configVerifyWithContextCallback wraps a context-aware verify handler.
func (p *Plugin) configVerifyWithContextCallback(fn ConfigVerifyWithContextHandler) callbackHandler {
	return func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigVerifyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError("unmarshal config-verify: " + err.Error())
		}
		p.mu.Lock()
		applies := p.configApplyRegistered
		p.mu.Unlock()
		if !applies {
			roots := make([]string, 0, len(input.Sections))
			for i := range input.Sections {
				roots = append(roots, input.Sections[i].Root)
			}
			return marshalStatusError(p.refuseWithoutApply(roots))
		}
		warnings, err := fn(input.Sections, input.Origin)
		if err != nil {
			if len(warnings) == 0 {
				return marshalStatusError(err.Error())
			}
			return json.Marshal(&rpc.ConfigVerifyOutput{
				Status:   rpc.StatusError,
				Error:    err.Error(),
				Warnings: warnings,
			})
		}
		if len(warnings) == 0 {
			return marshalStatusOK(nil)
		}
		return json.Marshal(&rpc.ConfigVerifyOutput{
			Status:   rpc.StatusOK,
			Warnings: warnings,
		})
	}
}

// OnConfigOperationVerifyWithContext sets the context-aware handler for
// operation verification. It behaves like OnConfigOperationVerify, except the
// handler may return structured VerifyWarning entries.
func (p *Plugin) OnConfigOperationVerifyWithContext(fn ConfigOperationVerifyWithContextHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackOpVerify] = func(params json.RawMessage) (json.RawMessage, error) {
		var input rpc.ConfigOperationVerifyInput
		if err := json.Unmarshal(params, &input); err != nil {
			return marshalStatusError("unmarshal config-operation-verify: " + err.Error())
		}
		warnings, err := fn(input)
		if err != nil {
			if len(warnings) == 0 {
				return marshalStatusError(err.Error())
			}
			return json.Marshal(&rpc.ConfigOperationVerifyOutput{
				Status:   rpc.StatusError,
				Error:    err.Error(),
				Warnings: warnings,
			})
		}
		return json.Marshal(&rpc.ConfigOperationVerifyOutput{
			Status:   rpc.StatusOK,
			Warnings: warnings,
		})
	}
}
