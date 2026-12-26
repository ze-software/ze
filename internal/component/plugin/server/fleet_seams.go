// Design: docs/architecture/fleet-config.md -- narrow fleet visibility and sample-source seams implemented by plugin/server.
// Related: ../../managed/hub/fleet_visibility.go -- FleetScopeContext interface.
// Related: ../../managed/hub/fleet_sample_sources.go -- SampleSourceBackend interface.

package server

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/aaa"
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

// FleetScopeAuth satisfies internal/component/managed/hub.FleetScopeContext.
// It resolves the effective authorizer in the same precedence order as
// Dispatcher.isAuthorizedCommandArgs: c.Authorizer first, then the server
// dispatcher's authorizer. A nil receiver returns ok=false so typed nils fail
// closed.
func (c *CommandContext) FleetScopeAuth() (authorizer aaa.Authorizer, username string, ok bool) {
	if c == nil {
		return nil, "", false
	}
	var effective aaa.Authorizer
	if c.Authorizer != nil {
		effective = c.Authorizer
	} else if d := c.Dispatcher(); d != nil {
		effective = d.authorizer
	}
	return effective, c.Username, true
}

// SampleSourceCommandNames returns every registered builtin command name and
// every running plugin command name (including hidden entries) for
// internal/component/managed/hub.SampleSourceBackend discovery.
func (d *Dispatcher) SampleSourceCommandNames() []string {
	if d == nil {
		return nil
	}
	var names []string
	for _, cmd := range d.Commands() {
		if cmd == nil {
			continue
		}
		names = append(names, cmd.Name)
	}
	if reg := d.Registry(); reg != nil {
		for _, cmd := range reg.All() {
			if cmd == nil {
				continue
			}
			if cmd.Process == nil {
				continue
			}
			if !cmd.Process.Running() {
				continue
			}
			names = append(names, cmd.Name)
		}
	}
	return names
}

// DispatchInternalSampleSource dispatches cmdLine internally against d with
// ReservedInternalRPCIdentity for internal/component/managed/hub.SampleSourceBackend.
func (d *Dispatcher) DispatchInternalSampleSource(ctx context.Context, cmdLine string) (*plugin.Response, error) {
	if d == nil {
		return nil, errors.New("dispatcher is nil")
	}
	cmdCtx := &CommandContext{
		RequestContext: ctx,
		Peer:           "*",
		Username:       aaa.ReservedInternalRPCIdentity,
		Sender:         plugin.OperatorSender(),
	}
	return d.Dispatch(cmdCtx, cmdLine)
}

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
	cmdCtx := &CommandContext{
		Server:         s,
		RequestContext: ctx,
		Peer:           "*",
		Username:       aaa.ReservedInternalRPCIdentity,
		Sender:         plugin.OperatorSender(),
	}
	return d.Dispatch(cmdCtx, cmdLine)
}
