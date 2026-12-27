// Design: docs/architecture/api/commands.md — BGP cache operation handlers

package cache

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	actionRetain  = "retain"
	actionRelease = "release"
	actionExpire  = "expire"
	actionForward = "forward"
)

// errMissingID is the only argument error the cache commands raise. The
// selector is not among them: it reaches `send bgp <selector> cached <id>`
// through ctx, and Dispatch refuses the command before the handler runs when
// nothing bound it (RequiresSelector).
var errMissingID = errors.New("missing id")

const cmdShowCache = "show cache"

type instanceCacheForwarder interface {
	ForwardUpdateInInstance(networkInstance string, sel *selector.Selector, id uint64, pluginName string, sender plugin.Sender) error
}

func effectiveInstance(ctx *plugindispatch.CommandContext) string {
	if ctx == nil {
		return ""
	}
	inst := ctx.Instance
	if inst == "" {
		inst = ctx.NetworkInstance
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

func instanceCommand(bare, instance string) string {
	if instance == "" {
		return bare
	}
	words := strings.Fields(bare)
	if len(words) == 0 {
		return bare
	}
	return textbuf.Join(command.WithInstance(words, instance), " ")
}

func init() {
	command.RegisterInstanceCommand(
		cmdShowCache,
		"request cache retain",
		"request cache release",
		"request cache expire",
		"send bgp cached",
	)
	command.RegisterShape([]string{cmdShowCache}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowCache})
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:cache-list", Handler: handleCacheListRPC},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:cache-retain", Handler: handleCacheRetainRPC},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:cache-release", Handler: handleCacheReleaseRPC},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:cache-expire", Handler: handleCacheExpireRPC},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:cache-forward", Handler: handleCacheForwardRPC, RequiresSelector: true},
	)
}

func handleCacheListRPC(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return handleBgpCacheList(ctx)
}

func handleCacheRetainRPC(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) < 1 {
		fault := opererr.New(
			"missing cache entry id",
			"retaining a cached UPDATE requires its numeric cache id",
			instanceCommand("request cache retain <id>", effectiveInstance(ctx)),
		)
		return plugin.OperatorErrorResponse(fault), errMissingID
	}
	return dispatchCacheByID(ctx, actionRetain, args[0])
}

func handleCacheReleaseRPC(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) < 1 {
		fault := opererr.New(
			"missing cache entry id",
			"releasing a cached UPDATE requires its numeric cache id",
			instanceCommand("request cache release <id>", effectiveInstance(ctx)),
		)
		return plugin.OperatorErrorResponse(fault), errMissingID
	}
	return dispatchCacheByID(ctx, actionRelease, args[0])
}

func handleCacheExpireRPC(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) < 1 {
		fault := opererr.New(
			"missing cache entry id",
			"expiring a cached UPDATE requires its numeric cache id",
			instanceCommand("request cache expire <id>", effectiveInstance(ctx)),
		)
		return plugin.OperatorErrorResponse(fault), errMissingID
	}
	return dispatchCacheByID(ctx, actionExpire, args[0])
}

// handleCacheForwardRPC answers `send bgp <selector> cached <id>`.
//
// The id is the ONLY argument that arrives positionally. The selector is the
// leaf the `bgp` container declares, so matchCommandTokens binds it into
// ctx.Peer and leaves it out of args
// (internal/component/plugin/server/command.go). Reading it from args[0] is
// what this handler did while the command was `request cache forward <id>
// <selector>`, and under the new path it made every forward answer "missing
// selector".
func handleCacheForwardRPC(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) < 1 {
		fault := opererr.New(
			"missing cache entry id",
			"forwarding a cached UPDATE requires its numeric cache id",
			instanceCommand("send bgp <selector> cached <id>", effectiveInstance(ctx)),
		)
		return plugin.OperatorErrorResponse(fault), errMissingID
	}
	return dispatchCacheByID(ctx, actionForward, args[0])
}

// dispatchCacheByID routes a cache action to the right handler after parsing the ID.
func dispatchCacheByID(ctx *plugindispatch.CommandContext, action, idStr string) (*plugin.Response, error) {
	if strings.Contains(idStr, ",") {
		return handleBgpCacheBatch(ctx, idStr, action)
	}

	var tb textbuf.Buffer
	cacheID, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("invalid cache id: ").Str(idStr).String(),
		}, fmt.Errorf("invalid cache id: %w", err)
	}

	switch action {
	case actionRetain:
		return handleBgpCacheRetain(ctx, cacheID)
	case actionRelease:
		return handleBgpCacheRelease(ctx, cacheID)
	case actionExpire:
		return handleBgpCacheExpire(ctx, cacheID)
	case actionForward:
		return handleBgpCacheForward(ctx, cacheID)
	default:
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Reset().Str("unknown cache action: ").Str(action).String(),
		}, fmt.Errorf("unknown action: %s", action)
	}
}

// handleBgpCacheList returns all cached message IDs.
func handleBgpCacheList(ctx *plugindispatch.CommandContext) (*plugin.Response, error) {
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	ids := r.ListUpdates()

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"ids":   ids,
			"count": len(ids),
		},
	}, nil
}

// handleBgpCacheRetain prevents eviction of a cached message.
func handleBgpCacheRetain(ctx *plugindispatch.CommandContext, id uint64) (*plugin.Response, error) {
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	if err := r.RetainUpdate(id); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("retain failed: %v", err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"id":       id,
			"retained": true,
		},
	}, nil
}

// handleBgpCacheRelease acks without forwarding (cache consumer) or undoes retain (non-consumer).
// Cache consumer: removes calling plugin from consumer set (FIFO validated).
// Non-consumer (including non-cache-consumer plugins): decrements API-level retain count.
func handleBgpCacheRelease(ctx *plugindispatch.CommandContext, id uint64) (*plugin.Response, error) {
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	if err := r.ReleaseUpdate(id, cacheConsumerNameFromCtx(ctx)); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("release failed: %v", err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"id":       id,
			"released": true,
		},
	}, nil
}

// handleBgpCacheExpire removes a cached message immediately.
func handleBgpCacheExpire(ctx *plugindispatch.CommandContext, id uint64) (*plugin.Response, error) {
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	if err := r.DeleteUpdate(id); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("expire failed: %v", err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"id":      id,
			"expired": true,
		},
	}, nil
}

// handleBgpCacheForward forwards a cached UPDATE to peers and records plugin ack.
//
// The peers come from ctx, never from an argument: the selector is the leaf
// `container bgp` declares, and the dispatcher binds it before the handler runs.
// selector.Parse rather than ParseDefault, because a selector this command
// cannot read is refused by name instead of becoming a peer name that matches
// nothing (ai/rules/principles.md). The empty case cannot arrive: the command
// registers RequiresSelector, so Dispatch refuses it first, and PeerSelector
// answers "*" only for a caller that got past that guard.
func handleBgpCacheForward(ctx *plugindispatch.CommandContext, id uint64) (*plugin.Response, error) {
	sel, err := selector.Parse(ctx.PeerSelector())
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("invalid selector: %v", err),
		}, err
	}

	r, errResp, bgpErr := requireBGPReactor(ctx)
	if bgpErr != nil {
		return errResp, bgpErr
	}
	// ctx.Sender is the authority and cacheConsumerNameFromCtx is the accounting
	// name; they answer different questions and the second is empty for a process
	// that did not declare cache-consumer. Forwarding puts a whole UPDATE on each
	// matched peer's wire, so the peers that do not attach this process with
	// `send [ update ]` are dropped by the reactor and reported.
	inst := effectiveInstance(ctx)
	if inst == "" {
		err = r.ForwardUpdate(sel, id, cacheConsumerNameFromCtx(ctx), ctx.Sender)
	} else if icf, ok := ctx.Reactor().(instanceCacheForwarder); ok {
		err = icf.ForwardUpdateInInstance(inst, sel, id, cacheConsumerNameFromCtx(ctx), ctx.Sender)
	} else {
		err = r.ForwardUpdate(sel, id, cacheConsumerNameFromCtx(ctx), ctx.Sender)
	}
	if err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("forward failed: %v", err),
		}, err
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"id":       id,
			"selector": sel.String(),
		},
	}, nil
}

// handleBgpCacheBatch processes a comma-separated list of cache IDs.
// Parses each ID and dispatches to the per-ID handler for the given action.
// All valid IDs are processed even if some are invalid — errors are collected
// and returned as a combined error if any ID failed. That error is a count, so
// a daemon that runs no BGP refuses before the walk, with the reason.
func handleBgpCacheBatch(ctx *plugindispatch.CommandContext, idList, action string) (*plugin.Response, error) {
	if _, refusal, err := requireBGPReactor(ctx); err != nil {
		return refusal, err
	}
	var errs []string
	processed := 0

	for part := range strings.SplitSeq(idList, ",") {
		id, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			errs = append(errs, fmt.Sprintf("invalid id %q: %v", part, err))
			continue
		}

		var actionErr error
		switch action {
		case actionRetain:
			_, actionErr = handleBgpCacheRetain(ctx, id)
		case actionRelease:
			_, actionErr = handleBgpCacheRelease(ctx, id)
		case actionExpire:
			_, actionErr = handleBgpCacheExpire(ctx, id)
		case actionForward:
			_, actionErr = handleBgpCacheForward(ctx, id)
		default:
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  "unknown cache action: " + action,
			}, fmt.Errorf("unknown action: %s", action)
		}
		if actionErr != nil {
			errs = append(errs, fmt.Sprintf("id %d: %v", id, actionErr))
			continue
		}
		processed++
	}

	if len(errs) > 0 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "batch " + action + ": " + strconv.Itoa(processed) + " processed, " + strconv.Itoa(len(errs)) + " errors",
		}, fmt.Errorf("batch %s: %d errors", action, len(errs))
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"processed": processed,
		},
	}, nil
}

// cacheConsumerNameFromCtx returns the plugin name if the caller is a cache consumer.
// Returns empty string for non-plugin callers and for plugins that did not
// declare cache-consumer: true during registration. Non-cache-consumer plugins
// are treated the same as external callers for cache operations.
func cacheConsumerNameFromCtx(ctx *plugindispatch.CommandContext) string {
	if ctx.Process != nil && ctx.Process.IsCacheConsumer() {
		return ctx.Process.Name()
	}
	return ""
}
