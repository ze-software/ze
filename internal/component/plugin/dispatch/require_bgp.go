// Design: docs/architecture/cli/error-surface.md -- the refusal a BGP command gives on a daemon that runs no BGP
// Related: command.go -- CommandContext and ResolveSinglePeer, which refuses through RequireBGP

package dispatch

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// RequireBGP answers the attached BGP reactor, or the refusal its caller owes
// when this daemon runs no BGP (plugin.BGPNotRunning). A command that acts on
// BGP MUST take its reactor from here or from RequireBGPAs: a daemon with no
// bgp block answers ctx.Reactor() with its bare Coordinator, whose empty
// answers read as peers that are gone.
//
// consequence says what the command cannot do, in the form BGPNotRunning
// documents. ctx may be nil.
func RequireBGP(ctx *CommandContext, consequence string) (plugin.ReactorLifecycle, *plugin.Response, error) {
	if ctx == nil {
		return refuseBGPNotRunning(consequence)
	}
	reactor := ctx.Reactor()
	if reactor == nil {
		return refuseBGPNotRunning(consequence)
	}
	if _, bare := reactor.(*plugin.Coordinator); bare {
		return refuseBGPNotRunning(consequence)
	}
	return reactor, nil, nil
}

func refuseBGPNotRunning(consequence string) (plugin.ReactorLifecycle, *plugin.Response, error) {
	fault := plugin.BGPNotRunning(consequence)
	return nil, plugin.OperatorErrorResponse(fault), fault
}

// RequireBGPAs answers the attached BGP reactor as T, the interface the command
// needs beyond ReactorLifecycle, or the refusal RequireBGP gives. A reactor
// that is attached and does not implement T is a Ze defect, and its refusal
// says so rather than claiming that BGP is not running.
func RequireBGPAs[T any](ctx *CommandContext, consequence string) (T, *plugin.Response, error) {
	var none T
	reactor, refusal, err := RequireBGP(ctx, consequence)
	if err != nil {
		return none, refusal, err
	}
	capable, ok := reactor.(T)
	if !ok {
		fault := opererr.New(
			"this command cannot use the running BGP engine",
			"The BGP engine in this build does not provide the operation the command needs, which is a defect in Ze",
			"Contact your Ze maintainer for a corrected build.",
		)
		return none, plugin.OperatorErrorResponse(fault), fault
	}
	return capable, nil, nil
}
