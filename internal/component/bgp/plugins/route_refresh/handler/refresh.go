// Design: docs/architecture/api/commands.md — BGP route refresh handlers
// Overview: ../register.go — bgp-route-refresh SDK plugin registration
// Related: clear_soft.go — BGP soft clear handler

package handler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/rpc"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// leafFamily is the leaf ze-refresh-cmd.yang declares on refresh, borr and
// eorr: the address family the message is sent for.
const leafFamily = "family"

func init() {
	command.RegisterInstanceCommand(
		"request peer refresh",
		"request peer borr",
		"request peer eorr",
	)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-refresh", Handler: handleRefresh, RequiresSelector: true, AcceptsDestinationSession: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-borr", Handler: handleBoRR, RequiresSelector: true, AcceptsDestinationSession: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-eorr", Handler: handleEoRR, RequiresSelector: true, AcceptsDestinationSession: true},
	)
}

type refreshInInstanceReactor interface {
	SendRefreshInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error
	SendBoRRInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error
	SendEoRRInInstance(networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error
}

type boundRefreshInInstanceReactor interface {
	SendBoundRefreshInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, afi uint16, safi uint8, action rpc.SelectedRefreshAction, sender plugin.Sender) (lastUpdate uint64, err error)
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

func unsupportedInstanceRefreshError(cmd, instance string) *opererr.Error {
	return opererr.New(
		"The BGP reactor cannot send "+cmd+" in network instance "+instance,
		"This BGP reactor does not implement per-network-instance route refresh delivery.",
		"ze request restart",
	)
}

// handleRefresh sends a normal ROUTE-REFRESH message.
// RFC 2918 Section 4: "A BGP speaker may send a ROUTE-REFRESH message to its peer only if it
// has received the Route Refresh Capability from its peer.".
func handleRefresh(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	familyName, _ := validated.Value(leafFamily)
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)
	owner, _ := ctx.Sender.Destination()
	if owner != 0 {
		if inst != "" {
			boundInst, ok := r.(plugin.ReactorInstanceBoundForwardCoordinator)
			if !ok {
				refusal := unsupportedInstanceRefreshError("refresh", inst)
				return plugin.OperatorErrorResponse(refusal), refusal
			}
			return handleRefreshMarker(ctx, familyName, "refresh", func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
				return boundInst.SendRefreshBoundInInstance(ctx.OriginContext(), inst, sel, afi, safi, sender)
			})
		}
		bound, ok := r.(plugin.ReactorBoundForwardCoordinator)
		if !ok {
			return nil, opererr.New("The route refresh cannot use its original destination session",
				"This BGP reactor does not provide captured destination completion, so the request cannot safely send a refresh.",
				"ze request restart")
		}
		return handleRefreshMarker(ctx, familyName, "refresh", func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
			return bound.SendRefreshBound(ctx.OriginContext(), sel, afi, safi, sender)
		})
	}
	if inst != "" {
		instReactor, ok := r.(refreshInInstanceReactor)
		if !ok {
			refusal := unsupportedInstanceRefreshError("refresh", inst)
			return plugin.OperatorErrorResponse(refusal), refusal
		}
		return handleRefreshMarker(ctx, familyName, "refresh", func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
			return instReactor.SendRefreshInInstance(inst, sel, afi, safi, sender)
		})
	}
	return handleRefreshMarker(ctx, familyName, "refresh", r.SendRefresh)
}

// handleBoRR sends a Beginning of Route Refresh marker.
// RFC 7313 Section 4: "Before the speaker starts a route refresh...
// the speaker MUST send a BoRR message.".
func handleBoRR(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	familyName, _ := validated.Value(leafFamily)
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)
	if inst != "" {
		if owner, _ := ctx.Sender.Destination(); owner == 0 {
			instReactor, ok := r.(refreshInInstanceReactor)
			if !ok {
				refusal := unsupportedInstanceRefreshError("borr", inst)
				return plugin.OperatorErrorResponse(refusal), refusal
			}
			return handleRefreshMarker(ctx, familyName, "borr", func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
				return instReactor.SendBoRRInInstance(inst, sel, afi, safi, sender)
			})
		}
	}
	return handleRefreshMarker(ctx, familyName, "borr", r.SendBoRR)
}

// handleEoRR sends an End of Route Refresh marker.
// RFC 7313 Section 4: "After the speaker completes the re-advertisement
// of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message.".
func handleEoRR(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	familyName, _ := validated.Value(leafFamily)
	r, errResp, err := requireBGPReactor(ctx)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)
	if inst != "" {
		if owner, _ := ctx.Sender.Destination(); owner == 0 {
			instReactor, ok := r.(refreshInInstanceReactor)
			if !ok {
				refusal := unsupportedInstanceRefreshError("eorr", inst)
				return plugin.OperatorErrorResponse(refusal), refusal
			}
			return handleRefreshMarker(ctx, familyName, "eorr", func(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
				return instReactor.SendEoRRInInstance(inst, sel, afi, safi, sender)
			})
		}
	}
	return handleRefreshMarker(ctx, familyName, "eorr", r.SendEoRR)
}

// handleRefreshMarker implements the shared logic of refresh, borr and eorr.
// Usage: request peer <selector> {refresh|borr|eorr} <family>. familyName is
// the value the dispatcher bound to the family leaf, typed bare or after its
// keyword; empty means the route that called skipped the leaf's mandatory
// check, and the call is refused.
func handleRefreshMarker(
	ctx *plugindispatch.CommandContext,
	familyName string,
	cmd string,
	send func(*selector.Selector, uint16, uint8, plugin.Sender) error,
) (*plugin.Response, error) {
	inst := effectiveInstance(ctx)
	if familyName == "" {
		refusal := familyRefusal(ctx.PeerSelector(), cmd, "the "+cmd+" command names no address family", inst)
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	// Parse family (e.g., "ipv4/unicast")
	fam, ok := family.LookupFamily(familyName)
	if !ok {
		refusal := familyRefusal(ctx.PeerSelector(), cmd, `"`+familyName+`" is not an address family this router knows`, inst)
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	sel := selector.ParseDefault(ctx.PeerSelector())

	var sendErr error
	var lastUpdate uint64 // rpc.UpdateRouteOutput.LastUpdateID of a bound BoRR.
	owner, _ := ctx.Sender.Destination()
	if owner != 0 && cmd != "refresh" {
		action := rpc.SelectedRefreshUnspecified
		if cmd == "borr" {
			action = rpc.SelectedRefreshBegin
		}
		if cmd == "eorr" {
			action = rpc.SelectedRefreshEnd
		}
		if inst == "" {
			bounded, ok := ctx.Reactor().(interface {
				SendBoundRefresh(context.Context, *selector.Selector, uint16, uint8, rpc.SelectedRefreshAction, plugin.Sender) (uint64, error)
			})
			if !ok {
				return nil, errors.New("BGP reactor cannot complete the original replay marker; rebuild the BGP engine with its bound marker implementation")
			}
			lastUpdate, sendErr = bounded.SendBoundRefresh(ctx.OriginContext(), sel, uint16(fam.AFI), uint8(fam.SAFI), action, ctx.Sender)
		} else {
			boundedInst, ok := ctx.Reactor().(boundRefreshInInstanceReactor)
			if !ok {
				refusal := unsupportedInstanceRefreshError(cmd, inst)
				return plugin.OperatorErrorResponse(refusal), refusal
			}
			lastUpdate, sendErr = boundedInst.SendBoundRefreshInInstance(ctx.OriginContext(), inst, sel, uint16(fam.AFI), uint8(fam.SAFI), action, ctx.Sender)
		}
	} else {
		sendErr = send(sel, uint16(fam.AFI), uint8(fam.SAFI), ctx.Sender)
	}
	if err := sendErr; err != nil {
		// The reactor's own refusal already says what, why and the fix.
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), err
		}
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("%s failed: %v", cmd, err),
		}, err
	}

	answer := plugin.Map{
		"selector": sel.String(),
		"family":   fam.String(),
	}
	if lastUpdate != 0 {
		answer[plugin.MarkerLastUpdateKey] = lastUpdate
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: answer}, nil
}

// familyRefusal is the refusal of refresh, borr or eorr whose family is
// missing or is not one the family registry holds; problem says which.
// peerSelector and verb are the selector and the command the operator typed,
// so the fix is that command again with the family family.SuggestedFamilyName
// offers, typed after its keyword.
func familyRefusal(peerSelector, verb, problem, instance string) *opererr.Error {
	// RFC 2918 Section 3: "Message Format: One <AFI, SAFI> encoded as". BoRR
	// and EoRR are ROUTE-REFRESH messages with a subtype (RFC 7313), so each
	// carries one family too.
	const whyOne = "a ROUTE-REFRESH, BoRR and EoRR included, carries exactly one AFI/SAFI"
	families := family.RegisteredFamilyNames()
	suggested, ok := family.SuggestedFamilyName(families)
	if !ok {
		return opererr.New(problem,
			whyOne+", and this build registers no address family, so it has no BGP session to refresh",
			"install a Ze build that includes BGP")
	}
	slices.Sort(families)
	var fix textbuf.Buffer
	fix.Str("request ")
	if instance != "" {
		fix.Str("network instance ").Str(instance).Byte(' ')
	}
	fix.Str("peer ")
	command.WriteInvocationValue(&fix, peerSelector)
	fix.Byte(' ').Str(verb).Str(" family ").Str(suggested)
	return opererr.New(problem,
		whyOne+", so the family names one address family this router knows: "+strings.Join(families, ", "),
		fix.String())
}
