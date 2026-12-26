// Design: docs/architecture/fleet-config.md -- narrow fleet visibility and sample-source seams implemented by plugin/server.
// Related: ../../managed/hub/fleet_sample_sources.go -- SampleSourceBackend interface.
// Related: ../dispatch/fleet_seams.go -- CommandContext.FleetScopeAuth and Dispatcher sample-source methods.

package server

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/aaa"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// SampleSourceCommandNames delegates to s's dispatcher so *Server satisfies
// internal/component/managed/hub.SampleSourceBackend.
func (s *Server) SampleSourceCommandNames() []string {
	if s == nil {
		return nil
	}
	return s.Dispatcher().SampleSourceCommandNames()
}

// DispatchInternalSampleSource dispatches cmdLine internally against s's
// dispatcher, passing s on CommandContext.Server so builtin proxy handlers
// can forward to plugins.
func (s *Server) DispatchInternalSampleSource(ctx context.Context, cmdLine string) (*plugin.Response, error) {
	if s == nil {
		return nil, errors.New("plugin server is nil")
	}
	d := s.Dispatcher()
	if d == nil {
		return nil, errors.New("plugin server has no dispatcher")
	}
	cmdCtx := &dispatch.CommandContext{
		Server:         runtimeOf(s),
		RequestContext: ctx,
		Peer:           "*",
		Username:       aaa.ReservedInternalRPCIdentity,
		Sender:         plugin.OperatorSender(),
	}
	return d.Dispatch(cmdCtx, cmdLine)
}
