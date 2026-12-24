// Design: docs/architecture/api/process-protocol.md -- runtime owner replacement.
// Related: register_engine_op.go -- RegisterProcessGenerationReady and exact-generation teardown registration.
package server

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/process"
)

// ProcessGenerationReady runs after the full handshake and initialization
// joined and runtime dispatch is live. It MUST use this exact Process and MUST
// join its bounded work before returning. Initial startup and an immediate
// restart own their joins. A deferred transaction completion owns its join
// after peer admission. No per-event goroutine is created.
type ProcessGenerationReady func(context.Context, *Server, *process.Process) error

var processGenerationReady []ProcessGenerationReady // engineOperationMu

func (s *Server) runProcessGenerationReady(ctx context.Context, proc *process.Process) error {
	engineOperationMu.RLock()
	hooks := slices.Clone(processGenerationReady)
	engineOperationMu.RUnlock()
	for _, ready := range hooks {
		if err := ready(ctx, s, proc); err != nil {
			return err
		}
	}
	// An owner with sessions ended the hold itself, once it told proc their
	// OPENs. With no such owner there was none to tell.
	proc.AdmitOpenPolicy()
	return nil
}
