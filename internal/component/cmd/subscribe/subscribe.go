// Design: docs/architecture/api/commands.md — event subscription handlers
// Overview: doc.go — bgp-cmd-subscribe plugin registration

package subscribe

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Sentinel errors for subscribe/unsubscribe handlers.
var (
	// ErrNoProcessContext is returned when the command context has no process.
	ErrNoProcessContext = errors.New("no process context")

	// ErrNoSubscriptionManager is returned when no subscription manager is available.
	ErrNoSubscriptionManager = errors.New("no subscription manager")
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-cmd:bgp-subscribe", Handler: handleSubscribe},
		plugindispatch.RPCRegistration{WireMethod: "ze-cmd:bgp-unsubscribe", Handler: handleUnsubscribe},
	)
}

// handleSubscribe handles the "subscribe" command.
func handleSubscribe(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	sub, err := pluginserver.ParseSubscription(validated)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  err.Error(),
		}, err
	}

	if ctx.Process == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "subscribe requires a process context",
		}, ErrNoProcessContext
	}

	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		return plugin.OperatorErrorResponse(opererr.New("subscription manager not available", "subscriptions require the running plugin server", "ze show system subsystem list")), ErrNoSubscriptionManager
	}
	if srv == nil {
		return plugin.OperatorErrorResponse(opererr.New("subscription manager not available", "subscriptions require the running plugin server", "ze show system subsystem list")), ErrNoSubscriptionManager
	}
	subs := srv.Subscriptions()
	if subs == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "subscription manager not available",
		}, ErrNoSubscriptionManager
	}

	// An operator typed this at a RUNNING daemon, so it is a live override: it
	// is delivered whether or not the peer's config grants the type, and the
	// next config apply discards it (pluginserver.Server.DiscardRuntimeSubscriptions).
	// The config document stays the durable truth about what the daemon feeds.
	sub.Runtime = true
	subs.Add(ctx.Process, sub)

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"namespace": sub.Namespace.String(),
			"event":     sub.EventType.String(),
			"direction": sub.Direction.String(),
		},
	}, nil
}

// handleUnsubscribe handles the "unsubscribe" command.
func handleUnsubscribe(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	sub, err := pluginserver.ParseSubscription(validated)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  err.Error(),
		}, err
	}

	if ctx.Process == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "unsubscribe requires a process context",
		}, ErrNoProcessContext
	}

	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		return plugin.OperatorErrorResponse(opererr.New("subscription manager not available", "subscriptions require the running plugin server", "ze show system subsystem list")), ErrNoSubscriptionManager
	}
	if srv == nil {
		return plugin.OperatorErrorResponse(opererr.New("subscription manager not available", "subscriptions require the running plugin server", "ze show system subsystem list")), ErrNoSubscriptionManager
	}
	subs := srv.Subscriptions()
	if subs == nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "subscription manager not available",
		}, ErrNoSubscriptionManager
	}

	removed := subs.Remove(ctx.Process, sub)

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"removed":   removed,
			"namespace": sub.Namespace.String(),
			"event":     sub.EventType.String(),
		},
	}, nil
}
