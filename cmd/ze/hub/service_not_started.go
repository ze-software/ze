// Design: docs/architecture/core-design.md -- Plugin failure decisions
//
// Always on. The start path (main.go, runYANGConfig) records each service or
// definition it leaves out because its configuration cannot be served:
// one error line on the log under codeDoctorServiceNotStarted, the same text
// on the terminal, and one finding of the runtime doctor check
// register_services_not_started.go registers, which `ze doctor` reads from the
// running daemon.
//
// The check is a runtime check because what it reports is a decision this
// daemon took at start, from its own environment and command line as well as
// its config: the local `ze doctor` process holds none of that.
//
// Related: register_services_not_started.go -- the doctor check that reads the record
// Related: register_l2tp.go -- registerBNGSubsystems, which returns per-subsystem serviceNotStarted records
// Related: service_tls.go -- reportWebNotStarted, the certificate form of the same report
// Related: lg_transport.go -- reportLGNotStarted and reportLGServerDown, the looking-glass forms
// Related: doctor_codes.go -- the explanation of codeDoctorServiceNotStarted

package hub

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/managed"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The names a report gives the services the start path can leave down.
const (
	serviceNameWeb   = "web server"
	serviceNameMCP   = "MCP server"
	serviceNameREST  = "REST API"
	serviceNameGRPC  = "gRPC API"
	serviceNameL2TP  = "L2TP subsystem"
	serviceNamePPPoE = "PPPoE subsystem"
)

// keepsRunning ends every effect: the operator reads that ze itself is up.
const keepsRunning = "; ze and its other services keep running"

// serviceNotStarted records one service, part of a service or named definition
// that this start left out because its configuration cannot be served.
type serviceNotStarted struct {
	// code is the doctor diagnostic code logged and reported for this record.
	// Empty defaults to codeDoctorServiceNotStarted.
	code string
	// service names what is down, as the operator knows it.
	service string
	// effect is what the start did about it, as one clause.
	effect string
	// problem is what is wrong, why, and the fix.
	problem *opererr.Error
	// clearedByReload reports whether an accepted strict reload resolves this
	// record, as for a kept/closed block that stays in the tree until corrected.
	clearedByReload bool
}

func (d serviceNotStarted) doctorCode() string {
	if d.code != "" {
		return d.code
	}
	return codeDoctorServiceNotStarted
}

// notStarted answers the record of a service the start does not start.
// problem MUST NOT be nil.
func notStarted(service string, problem *opererr.Error) serviceNotStarted {
	return serviceNotStarted{
		service: service,
		effect:  "the " + service + " is not started" + keepsRunning,
		problem: problem,
	}
}

// dataPlaneExcluded answers the record of one data-plane-mismatched feature
// that LoadConfigForStart left off in memory so the daemon starts on its active
// data plane and reports the mismatch under doctor-dataplane-mismatch.
func dataPlaneExcluded(e zeconfig.ExcludedDataPlane) serviceNotStarted {
	return serviceNotStarted{
		code:    zeconfig.CodeDoctorDataPlaneMismatch,
		service: "data-plane feature",
		effect:  "that feature is left off" + keepsRunning,
		problem: opererr.New(e.Problem, e.Why, e.Fix),
	}
}

// servicesNotStarted holds what this daemon's start left down. The start path
// appends, and the runtime doctor check reads. Safe for concurrent use through
// its mutex.
var servicesNotStarted struct {
	sync.Mutex
	list []serviceNotStarted
}

// resetServicesNotStarted empties the record, and with it the marks that send a
// `show` command to it. The start path MUST call it before it decides any
// service, so that a second start in one process (an in-place restart, a test)
// reports only its own decisions.
func resetServicesNotStarted() {
	plugindispatch.ResetSubsystemStartRefused()
	resetListenVariableIgnored()
	servicesNotStarted.Lock()
	defer servicesNotStarted.Unlock()
	servicesNotStarted.list = nil
}

// servicesNotStartedSnapshot answers a copy of the record.
func servicesNotStartedSnapshot() []serviceNotStarted {
	servicesNotStarted.Lock()
	defer servicesNotStarted.Unlock()
	return append([]serviceNotStarted(nil), servicesNotStarted.list...)
}

// reportServiceNotStarted tells the operator that this start runs without one
// service: an error line on log under the doctor code the runtime check
// reports the same service with, the same text on console, and the record that
// check reads.
func reportServiceNotStarted(log *slog.Logger, console io.Writer, down serviceNotStarted) {
	servicesNotStarted.Lock()
	servicesNotStarted.list = append(servicesNotStarted.list, down)
	servicesNotStarted.Unlock()
	announceServiceNotStarted(log, console, down)
}

// announceServiceNotStarted writes the log line and the console line of
// reportServiceNotStarted. The caller MUST have recorded down first.
func announceServiceNotStarted(log *slog.Logger, console io.Writer, down serviceNotStarted) {
	if down.code == zeconfig.CodeDoctorDataPlaneMismatch {
		log.LogAttrs(context.Background(), slog.LevelError, down.problem.Problem(),
			down.problem.LogAttrs(slog.String("code", zeconfig.CodeDoctorDataPlaneMismatch),
				slog.String("service", down.service), slog.String("effect", down.effect))...)
	} else {
		log.LogAttrs(context.Background(), slog.LevelError, down.problem.Problem(),
			down.problem.LogAttrs(slog.String("code", codeDoctorServiceNotStarted),
				slog.String("service", down.service), slog.String("effect", down.effect))...)
	}
	var line textbuf.Buffer
	line.Str("error: ").Str(down.effect).Str(": ").Str(down.problem.Error()).Byte('\n')
	if _, err := console.Write(line.Bytes()); err != nil {
		log.Warn("the report of a service that is not started could not be written to the terminal",
			"code", codeDoctorServiceNotStarted, "service", down.service, "error", err)
	}
}

// checkServicesNotStarted returns one finding for each exclusion and each
// ignored listen variable recorded by the running daemon's start/reload.
// The post-config listeners check skips res.Ignored when DaemonConfig is true,
// so offline `ze doctor` and live `show doctor` each report it once.
func checkServicesNotStarted(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	down := servicesNotStartedSnapshot()
	ignored := listenVariableIgnoredDiagnostics()
	if len(down) == 0 && len(ignored) == 0 {
		return nil
	}
	diags := make([]diagnostic.Diagnostic, 0, len(down)+len(ignored))
	for _, service := range down {
		diags = append(diags, serviceNotStartedDiagnostic(service))
	}
	diags = append(diags, ignored...)
	return diags
}

// serviceNotStartedDiagnostic lowers one record to a doctor finding: the
// problem, why and what the start did as the message, the fix on its own line,
// and the cause, when there is one, as what was found.
func serviceNotStartedDiagnostic(down serviceNotStarted) diagnostic.Diagnostic {
	var message textbuf.Buffer
	diag := diagnostic.Diagnostic{
		Code:     down.doctorCode(),
		Severity: diagnostic.SeverityError,
		Message:  message.Str(down.problem.Problem()).Byte(' ').Str(down.problem.Why()).Str("; ").Str(down.effect).String(),
		Fix:      down.problem.Fix(),
	}
	if cause := down.problem.Unwrap(); cause != nil {
		diag.Actual = cause.Error()
	}
	return diag
}

// listenUnreadable answers the operator error of a service whose address list
// comes from an environment variable that does not parse.
func listenUnreadable(service, key, value, example string, cause error) *opererr.Error {
	return zeconfig.ListenVariableUnreadable(service, key, value, example, cause)
}

// configBlockDisplay formats a config tree path such as "environment/web" or
// "bus/hub/server[main]" in the space-separated syntax an operator writes in
// configuration and commands ("environment web", "bus hub server main").
func configBlockDisplay(path string) string {
	var tb textbuf.Buffer
	needSpace := false
	for i := range len(path) {
		switch ch := path[i]; ch {
		case '/', '[', ']':
			if tb.Len() > 0 {
				needSpace = true
			}
		default:
			if needSpace {
				tb.Byte(' ')
				needSpace = false
			}
			tb.Byte(ch)
		}
	}
	return tb.String()
}

// A service can be valid as written yet depend on a rejected definition.
// Both reports must direct the operator to the definition's repair. When a
// block also carries independent sibling failures, keep both the left-out
// definition explanation and every sibling cause.
//
// A block the start kept is in force, so its report says what it does instead
// (zeconfig.RegisterClosedBlock). follows says where its correction is committed.
func excludedBlockReport(block zeconfig.ExcludedBlock, configPath string, follows hubFollowed) serviceNotStarted {
	if block.KeptEffect != "" {
		return serviceNotStarted{
			service:         block.Service,
			effect:          block.KeptEffect + keepsRunning,
			problem:         keptBlockRefusal(block, configPath, follows),
			clearedByReload: true,
		}
	}
	if block.Definition {
		return serviceNotStarted{
			service: block.Service,
			effect:  "the " + block.Service + " is left out" + keepsRunning,
			problem: definitionRefusal(block, configPath),
		}
	}
	path := configBlockDisplay(block.Path)
	if definition := block.LeftOut; definition != nil {
		if pureLeftOutCauses(splitExclusionCauses(block.Cause), definition) {
			refusal := definitionRefusal(*definition, configPath)
			kind := strings.TrimSuffix(definition.Service, " "+definition.Key)
			var tb textbuf.Buffer
			problem := tb.Str("The ").Str(block.Service).Str(" cannot start: `").Str(path).
				Str("` names @").Str(definition.Key).Str(", the ").Str(kind).Str(" this start left out.").String()
			return notStarted(block.Service, opererr.New(problem, refusal.Why(), refusal.Fix()))
		}
	}
	if listenerFollowsReload(block) {
		down := notStarted(block.Service, listenerEntryRefusal(block, path, configPath, follows))
		down.clearedByReload = true
		return down
	}
	return notStarted(block.Service, serviceBlockRefusal(block, path, configPath, "restart ze"))
}

// hubFollowed says whether this start follows a fleet hub. The hub then owns the
// configuration and the device refuses a commit, so a correction is made on the
// hub. The zero value is a start that follows no hub.
type hubFollowed struct {
	managed bool
	client  string // the first hub client block, which names the hub's copy of the configuration
}

// keptBlockRefusal answers the operator error of a block the start kept although
// validation refuses it. The fix names a commit and no restart: the block is in
// force, so nothing has to be started.
func keptBlockRefusal(block zeconfig.ExcludedBlock, configPath string, follows hubFollowed) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](block.Cause); ok {
		if follows.managed {
			return opererr.New(refusal.Problem(), refusal.Why(), managed.KeptBlockFix(follows.client, refusal.Fix()))
		}
		return opererr.New(refusal.Problem(), refusal.Why(), refusal.Fix()+", then commit")
	}
	problem := "The " + block.Service + " cannot be used as written."
	asReported := "`" + configBlockDisplay(block.Path) + "` as `ze config validate " + configPath + "` reports"
	if follows.managed {
		return opererr.New(problem, block.Cause.Error(),
			managed.KeptBlockFix(follows.client, "correct "+asReported+" on this device"))
	}
	return opererr.New(problem, block.Cause.Error(), "Correct "+asReported+", then commit.")
}

// clearKeptServicesNotStarted drops every startup record of a kept/closed block,
// and of a listener entry the reload opens (listenerFollowsReload), once a strict
// reload is accepted, because the accepted configuration satisfied the entry
// checks that held those blocks at start.
func clearKeptServicesNotStarted(log *slog.Logger) {
	servicesNotStarted.Lock()
	keep := 0
	for _, down := range servicesNotStarted.list {
		if down.clearedByReload {
			continue
		}
		servicesNotStarted.list[keep] = down
		keep++
	}
	cleared := len(servicesNotStarted.list) - keep
	clear(servicesNotStarted.list[keep:])
	servicesNotStarted.list = servicesNotStarted.list[:keep]
	servicesNotStarted.Unlock()
	if cleared == 0 {
		return
	}
	log.Info("configuration blocks refused at start now follow the committed configuration", "cleared", cleared)
}

// clearServiceNotStarted drops the records of a service that a later commit
// applied, so `ze doctor` stops reporting it. service is the name its report
// carries. It logs nothing when there is no such record.
func clearServiceNotStarted(log *slog.Logger, service string) {
	servicesNotStarted.Lock()
	recorded := len(servicesNotStarted.list)
	servicesNotStarted.list = slices.DeleteFunc(servicesNotStarted.list, func(down serviceNotStarted) bool {
		return down.service == service
	})
	cleared := len(servicesNotStarted.list) < recorded
	servicesNotStarted.Unlock()
	if !cleared {
		return
	}
	log.Info("a service that did not start with ze now follows the committed configuration", "service", service)
}

func splitExclusionCauses(cause error) []error {
	if cause == nil {
		return nil
	}
	if joined, ok := cause.(interface{ Unwrap() []error }); ok { //nolint:errorlint // Split only the loader's join, never evidence inside a validator's refusal.
		return joined.Unwrap()
	}
	return []error{cause}
}

func pureLeftOutCauses(causes []error, definition *zeconfig.ExcludedBlock) bool {
	if len(causes) <= 1 {
		return true
	}
	for _, cause := range causes {
		def, ok := zeconfig.LeftOutBlock(cause)
		if !ok {
			return false
		}
		if def.Path != definition.Path {
			return false
		}
		if def.Key != definition.Key {
			return false
		}
	}
	return true
}

func leftOutCauseParts(def zeconfig.ExcludedBlock, path, configPath string) (problem, why, fix string) {
	kind := strings.TrimSuffix(def.Service, " "+def.Key)
	var tb textbuf.Buffer
	problem = tb.Byte('`').Str(path).Str("` names @").Str(def.Key).
		Str(", the ").Str(kind).Str(" this start left out").String()
	if refusal, ok := errors.AsType[*opererr.Error](def.Cause); ok {
		return problem, refusal.Why(), refusal.Fix()
	}
	return problem, def.Cause.Error(),
		"Correct `" + configBlockDisplay(def.Path) + "` as `ze config validate " + configPath + "` reports"
}

func endsWithSentencePunctuation(b []byte) bool {
	trimmed := bytes.TrimRight(b, " \t")
	if len(trimmed) == 0 {
		return true
	}
	switch trimmed[len(trimmed)-1] {
	case '.', '!', '?':
		return true
	default:
		return false
	}
}

// The text report shows only the message and fix. Keep each validator's
// public fields there, without exposing errors wrapped by the validator.
//
// lastStep is what the operator does with the corrected config, such as
// "restart ze".
func serviceBlockRefusal(block zeconfig.ExcludedBlock, path, configPath, lastStep string) *opererr.Error {
	causes := splitExclusionCauses(block.Cause)
	var evidence []error
	var problem, why, fix textbuf.Buffer
	appendParts := func(p, w, f string) {
		if problem.Len() > 0 {
			problem.Str("; ")
			if !endsWithSentencePunctuation(why.Bytes()) {
				why.Byte('.')
			}
			why.Byte(' ')
			fix.Byte('\n')
		}
		problem.Str(p)
		why.Str(w)
		fix.Str(f)
	}
	seenLeftOut := make(map[string]bool)
	for _, cause := range causes {
		if def, ok := zeconfig.LeftOutBlock(cause); ok {
			if seenLeftOut[def.Path] {
				continue
			}
			seenLeftOut[def.Path] = true
			p, w, f := leftOutCauseParts(*def, path, configPath)
			appendParts(p, w, f)
			continue
		}
		refusal, ok := errors.AsType[*opererr.Error](cause)
		if !ok {
			// The loader has already redacted these plain messages.
			evidence = append(evidence, cause)
			continue
		}
		appendParts(refusal.Problem(), refusal.Why(), refusal.Fix())
	}
	if block.LeftOut != nil {
		if !seenLeftOut[block.LeftOut.Path] {
			p, w, f := leftOutCauseParts(*block.LeftOut, path, configPath)
			appendParts(p, w, f)
		}
	}
	if problem.Len() == 0 {
		return blockUnservable(block.Service, path, configPath, block.Cause)
	}
	if !endsWithSentencePunctuation(why.Bytes()) {
		why.Byte('.')
	}
	why.Str(" ze never starts a service on an approximation of its configuration. ").
		Str("After the correction, run `ze config validate ").Str(configPath).Str("`, then ").Str(lastStep)
	return opererr.Wrap(errors.Join(evidence...), problem.String(), why.String(), fix.String())
}

func definitionRefusal(block zeconfig.ExcludedBlock, configPath string) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](block.Cause); ok {
		return opererr.New(refusal.Problem(), refusal.Why(), refusal.Fix()+", then restart ze")
	}
	// An ordinary schema failure, including a redacted value, may carry
	// only a message. Validation identifies the definition to correct.
	return opererr.New("The "+block.Service+" cannot be used.", block.Cause.Error(),
		"Correct `"+configBlockDisplay(block.Path)+"` as `ze config validate "+configPath+"` reports, then restart ze.")
}

// blockUnservable answers the operator error of a service whose config block
// is inconsistent, as cause says. block is the block as the operator writes
// it, and configPath the file `ze config validate` reads the same refusal from.
func blockUnservable(service, block, configPath string, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"The "+service+" cannot start: `"+block+"` cannot be served as written.",
		"ze never starts a service on an approximation of its configuration",
		"Correct `"+block+"` as `ze config validate "+configPath+"` reports, then restart ze.")
}

// buildFailed answers the operator error of a service whose listener could not
// be built at start, as cause says.
func buildFailed(service, block string, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"The "+service+" could not be started.",
		"its listener could not be built from `"+block+"` and the environment variables that override it",
		"Correct what the cause names in `"+block+"`, then restart ze.")
}

// lgRangesUnused answers the record of a looking glass that serves without the
// names of its next-hop ranges because the list cannot be used as written.
// The names label next hops the looking glass shows anyway, so the list is the
// narrowest part that cannot be served: the looking glass itself serves
// everything a restart could serve from the same config.
func lgRangesUnused(cause error) serviceNotStarted {
	fix := "Correct `environment looking-glass next-hop-range`, then restart ze."
	// Every refusal of the list is an operator error whose fix names the entry
	// to delete (zeconfig.ExtractLGNextHopRanges). Keep that fix, which is
	// narrower than the one above.
	if refusal, isOperatorError := errors.AsType[*opererr.Error](cause); isOperatorError {
		fix = refusal.Fix() + ", then restart ze."
	}
	return serviceNotStarted{
		service: "looking glass next-hop range names",
		effect:  "the looking glass serves without next-hop range names" + keepsRunning,
		problem: opererr.Wrap(cause,
			"The looking glass cannot use its next-hop range names.",
			"`environment looking-glass next-hop-range` cannot be used as written, and ze never shows names from part of a list",
			fix),
	}
}
