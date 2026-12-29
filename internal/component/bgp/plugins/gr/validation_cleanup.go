// Design: docs/guide/graceful-restart.md -- received validation cleanup.
// Related: gr.go -- original source commands and final-writer completion.
// Related: retention_ended.go -- the cleanup of a retention the engine ended.
package gr

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errGRSourceCommandRefused = errors.New("GR source command was refused")

func sourceCommandSubject(command string, args []string) string {
	return command + " " + strings.Join(args, " ")
}

// Failure enters the existing bounded recent-event report. It creates no
// retry queue or completed-source registry.
func (gp *grPlugin) reportValidationCleanupFailure(subject string, cause error) {
	failure := opererr.Wrap(cause, "GR received-validation cleanup was not completed",
		"Original metadata cleanup, replay settlement or final source output is incomplete", "Resolve the reported subscriber failure, then request reload")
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

// prepareValidationCleanup closes metadata/replay admission and joins the
// captured consumers BEFORE final source purge and its output barrier. A source
// receipt is session-wide: a retained sibling still holding it cannot authorize
// a removed path captured by an earlier replay. No final success precedes this
// join and the following existing source command.
func (gp *grPlugin) prepareValidationCleanup(source grSource, command string, args []string) bool {
	var families []family.Family
	noLLGR := false
	switch command {
	case "request bgp rib source release-routes":
	case "request bgp rib source purge-stale":
		if last := len(args) - 1; last >= 0 && args[last] == "if-held" {
			args = args[:last]
		}
		if len(args) != 0 {
			if len(args) != 2 {
				return false
			}
			if args[0] != "family" {
				return false
			}
			fam, known := family.LookupFamily(args[1])
			if !known {
				return false
			}
			families = []family.Family{fam}
		}
	case "request bgp rib source delete-with-community":
		if len(args) != 4 {
			return false
		}
		if args[0] != "family" {
			return false
		}
		if args[2] != "community" {
			return false
		}
		if args[3] != "ffff0007" {
			return false
		}
		fam, known := family.LookupFamily(args[1])
		if !known {
			return false
		}
		families = []family.Family{fam}
		noLLGR = true
	default:
		// Retain, stale marking and decoration do not remove validation inputs.
		return true
	}
	return gp.emitCleanup(context.Background(), source, families, noLLGR, sourceCommandSubject(command, args)) == nil
}

// emitCleanup sends the validation-cleanup event of source's connection and
// returns once every subscriber applied it and settled the output it owed. It
// reports a failure under subject before it returns it. A nil families set
// covers every family.
func (gp *grPlugin) emitCleanup(ctx context.Context, source grSource, families []family.Family, noLLGR bool, subject string) error {
	payload, err := retention.EncodeCleanup(source.owner, source.connectionID, source.peer(), families, noLLGR)
	if err != nil {
		gp.reportValidationCleanupFailure(subject, err)
		return err
	}
	if gp.cleanupHook != nil {
		gp.cleanupHook(payload)
		return nil
	}
	if gp.sdk == nil {
		return nil // A source-only unit without a lifecycle observer.
	}
	if _, err := gp.sdk.EmitEventAppliedInInstance(ctx, source.networkInstance, retention.Namespace, retention.CleanupEventType, "", "", payload); err != nil {
		gp.reportValidationCleanupFailure(subject, err)
		return err
	}
	return nil
}
