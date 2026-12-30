// Design: docs/architecture/api/process-protocol.md -- final cached-write receipts.
package sdk

import (
	"context"
	"encoding/json"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// cachedWriteCall runs a cached write over JSON. A bound one returns only what its
// receipt proves, also when ctx ended while the engine still wrote (MuxConn.CallCachedWrite).
// A receipt without a failure is a success then too: the engine wrote the change, or
// queued it for a client that is behind and will write it, so nothing is owed.
func (p *Plugin) cachedWriteCall(ctx context.Context, method string, input any, bound bool, deadline int64) error {
	var result json.RawMessage
	var err error
	if !bound {
		_, err = p.callEngineWithResult(ctx, method, input)
		return err
	}
	if p.engineBridgeActive() {
		result, err = p.callEngineWithResult(ctx, method, input)
	} else {
		result, err = p.engineMux.CallCachedWrite(ctx, method, input)
	}
	if err != nil {
		return err
	}
	var output *rpc.CachedWriteOutput
	if err := json.Unmarshal(result, &output); err != nil {
		return err
	}
	return output.Validate(deadline)
}
