// Design: docs/architecture/api/process-protocol.md -- runtime exit disposition engine operation.
// Related: dispatch_registry.go -- engineOps entry for MethodSetExitDisposition.
// Related: dispatch.go -- emitParticipantExit reading Process.KeepsOnExit.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// opSetExitDisposition records the calling process incarnation's runtime exit
// disposition ("keep" or "withdraw"). An operator-written on-exit leaf still
// overrides it, and the statement is refused before Stage 5 ready completes.
func (s *Server) opSetExitDisposition(_ context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	if proc == nil {
		return nil, errors.New("set-exit-disposition has no plugin owner")
	}
	if stage := proc.Stage(); stage != plugin.StageRunning {
		return nil, fmt.Errorf("set-exit-disposition from plugin %s arrived at startup stage %s, before its startup handshake ended: state the disposition from OnStarted or a later callback", proc.Name(), stage)
	}
	var input rpc.SetExitDispositionInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid set-exit-disposition params: ").Err(err).String()}
	}
	if err := input.Validate(); err != nil {
		return nil, &rpc.RPCCallError{Message: err.Error()}
	}
	if err := proc.SetExitDisposition(input.Disposition); err != nil {
		return nil, &rpc.RPCCallError{Message: err.Error()}
	}
	return nil, nil //nolint:nilnil // no result payload; (nil,nil) is success-with-no-content
}
