// Design: docs/guide/graceful-restart.md -- received validation cleanup.
// Related: gr.go -- original source commands and final-writer completion.
// Related: owed_removals.go -- asks again for a cleanup that a plugin refused.
// Related: retention_ended.go -- the cleanup of a retention the engine ended.
package gr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	cmdRIBSourceReleaseRoutes       = "request bgp rib source release-routes"
	cmdRIBSourcePurgeStale          = "request bgp rib source purge-stale"
	cmdRIBSourceDeleteWithCommunity = "request bgp rib source delete-with-community"
	// ifHeldWord ends a purge that accepts a connection bgp-rib no longer holds.
	ifHeldWord = "if-held"
	// noLLGRCommunityHex is NO_LLGR, 0xFFFF0007.
	noLLGRCommunityHex = "ffff0007"
	// ribSourceNotHeld is how bgp-rib refuses a removal for a connection of which it
	// holds nothing (errSourceNotHeld there). A refusal reaches a plugin as text alone.
	ribSourceNotHeld = "The original received connection has no current or pending lifetime"
)

var (
	errGRSourceCommandRefused = errors.New("GR source command was refused")
	// errCleanupInvalid marks a cleanup that no plugin was asked for, because its
	// scope cannot be sent. Asking again cannot succeed.
	errCleanupInvalid = errors.New("the GR cleanup has no valid scope")
)

func sourceCommandSubject(command string, args []string) string {
	return command + " " + strings.Join(args, " ")
}

// cleanupFailure tells the operator about a refused cleanup. It holds for each caller:
// the worker repeats an owed removal (owed_removals.go), and the next settlement
// repeats the cleanup of a retention that the engine ended (retention_ended.go).
func cleanupFailure(cause error) *opererr.Error {
	return opererr.Wrap(cause, "GR received-validation cleanup was not completed",
		"A plugin still keeps routes of a lost session, or still sends output that it admitted before. Ze keeps the cleanup and asks again",
		"ze request quiesce")
}

// removalUndone reports whether the removal that bgp-rib answered with err is still to
// be done. An answer that bgp-rib does not hold the connection ends it: there is nothing
// left to remove, and asking again gets the same answer. Every other refusal can pass:
// bgp-rib did not handle its queued events in time, it is stopped or starts again, the
// answer was lost, or output of the removed routes is not finished.
func removalUndone(err error) bool {
	if err == nil {
		return false
	}
	return !strings.Contains(err.Error(), ribSourceNotHeld)
}

// removalFailure tells the operator that bgp-rib refused a repeated removal.
func removalFailure(cause error) *opererr.Error {
	return opererr.Wrap(cause, "bgp-rib did not finish the removal of the routes of a lost session",
		"Neighbors can still hold those routes. Ze keeps the removal and asks again", fixShowDoctor)
}

// Failure enters the existing bounded recent-event report.
func (gp *grPlugin) reportValidationCleanupFailure(subject string, cause error) {
	failure := cleanupFailure(cause)
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)
	boundedMsg := fitReportText(failure.Error(), rpc.ReportMessageMax)
	reportErr := gp.issues.RaiseError(codeDoctorBGPGRRIBCommandFailed, boundedSubject, boundedMsg, fixShowDoctor, func(cbErr error) {
		logger().Warn("gr: failed to report validation cleanup failure to daemon",
			"code", codeDoctorBGPGRRIBCommandFailed,
			"fix", fixShowDoctor,
			"command", subject,
			"error", cbErr)
	})
	logger().LogAttrs(context.Background(), slog.LevelWarn, failure.Problem(),
		failure.LogAttrs(slog.String("code", codeDoctorBGPGRRIBCommandFailed), slog.String("command", subject), issuequeue.Outcome(reportErr))...)
}

// cleanupScopeOf answers what a source command removes. removes is false for a command
// that removes nothing: retain, stale marking and decoration do not remove validation
// inputs. The error is errCleanupInvalid for a removal whose arguments name no scope,
// such as a family that is not registered.
func cleanupScopeOf(source grSource, command string, args []string) (scope grCleanupScope, removes bool, err error) {
	scope.source = source
	switch command {
	case cmdRIBSourceReleaseRoutes:
		return scope, true, nil
	case cmdRIBSourcePurgeStale:
		if last := len(args) - 1; last >= 0 && args[last] == ifHeldWord {
			args = args[:last]
		}
		if len(args) == 0 {
			return scope, true, nil
		}
		if len(args) != 2 {
			return scope, true, errCleanupInvalid
		}
	case cmdRIBSourceDeleteWithCommunity:
		if len(args) != 4 {
			return scope, true, errCleanupInvalid
		}
		if args[2] != "community" {
			return scope, true, errCleanupInvalid
		}
		if args[3] != noLLGRCommunityHex {
			return scope, true, errCleanupInvalid
		}
		scope.noLLGR = true
	// refuse-by-default: guards prepareValidationCleanup -- retain, mark-stale, attach-community and readvertise remove nothing, so they owe no cleanup
	default:
		return scope, false, nil
	}
	if args[0] != "family" {
		return scope, true, errCleanupInvalid
	}
	fam, known := family.LookupFamily(args[1])
	if !known {
		return scope, true, errCleanupInvalid
	}
	scope.families = []family.Family{fam}
	return scope, true, nil
}

// prepareValidationCleanup closes metadata/replay admission and joins the output
// that was admitted before, BEFORE final source purge and its output barrier. It
// joins no running replay: a page read before the cleanup sends no removed route
// after it. A source receipt is session-wide: a retained sibling still holding it
// cannot authorize a removed path captured by an earlier replay. No final success
// precedes this join and the following existing source command.
//
// It answers the scope of the command and whether it removes anything, as
// cleanupScopeOf does. An error means that the cleanup is not complete, and the
// caller MUST NOT send the command then. A refusal was reported here.
func (gp *grPlugin) prepareValidationCleanup(source grSource, command string, args []string) (grCleanupScope, bool, error) {
	scope, removes, err := cleanupScopeOf(source, command, args)
	if err != nil {
		return scope, removes, err
	}
	if !removes {
		return scope, false, nil
	}
	return scope, true, gp.emitCleanup(context.Background(), source, scope.families, scope.noLLGR, sourceCommandSubject(command, args))
}

// emitCleanup sends the validation-cleanup event of source's connection and
// returns once every subscriber applied it and settled the output it owed. It
// reports a failure under subject before it returns it. A nil families set
// covers every family.
func (gp *grPlugin) emitCleanup(ctx context.Context, source grSource, families []family.Family, noLLGR bool, subject string) error {
	err := gp.sendCleanup(ctx, grCleanupScope{source: source, families: families, noLLGR: noLLGR})
	if err == nil {
		return nil
	}
	if errors.Is(err, errCleanupInvalid) {
		gp.reportInternalDefect(subject, "a received-validation cleanup could not be sent", err)
		return err
	}
	gp.reportValidationCleanupFailure(subject, err)
	return err
}

// sendCleanup is emitCleanup without the report. The caller MUST report the error, or
// log it when it was reported before.
func (gp *grPlugin) sendCleanup(ctx context.Context, scope grCleanupScope) error {
	source := scope.source
	payload, err := retention.EncodeCleanup(source.owner, source.connectionID, source.peer(), scope.families, scope.noLLGR)
	if err != nil {
		return fmt.Errorf("%w: %w", errCleanupInvalid, err)
	}
	if gp.cleanupHook != nil {
		gp.cleanupHook(payload)
		return nil
	}
	if gp.sdk == nil {
		return nil // A source-only unit without a lifecycle observer.
	}
	_, err = gp.sdk.EmitEventAppliedInInstance(ctx, source.networkInstance, retention.Namespace, retention.CleanupEventType, "", "", payload)
	return err
}
