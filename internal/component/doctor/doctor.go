// Design: docs/features/ai-first.md — system readiness checks for agent tooling
// Overview: register.go — command registration
// Related: registry.go — the phase dispatch over internal/core/diagnostic
// Related: doctor_checks.go — the checks this component owns and registers
// Related: checks_platform.go, checks_storage.go — check implementations
// Related: checks_listener.go, checks_reach.go — check implementations
// Related: checks_helpers.go — shared config-tree navigation helpers

// Runner and output contract: config loading, the phase calls, and the
// text/JSON drawing of the local route (answer.go reads the arguments). Check implementations live in the
// checks_*.go siblings, grouped by concern. Every check, this component's own
// included, arrives through runDoctorChecks: runChecks writes no check out by
// name, so a check `ze doctor` runs is one some package registered
// (`./le arch enumeration report` refuses the next hand-written call).

package doctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const doctorConfigParse = "doctor-config-parse"

// Run answers `ze doctor` the way its local route does, drawn by
// renderDoctor: the running daemon's show doctor answer when a daemon answers
// the SSH ask, otherwise the local checks of the caller's own host plus the
// doctor-runtime-not-checked row (local_route.go). It prints, so it is the
// route, never the handler: the registered handler is answerLocal.
func Run(validated command.ValidatedArgs) int {
	return command.PrintLocalAnswerWith(doctorPath, command.AnswerLocal(answerLocal, validated), renderDoctor)
}

type daemonStoreState struct {
	store    storage.Storage
	hasStore bool
}

var daemonStoreOverride atomic.Pointer[daemonStoreState]

// SetDaemonStore publishes the running daemon's borrowed lifetime store for
// `show doctor` (daemon route). Doctor reads active config from the borrowed
// store (including storage.CreateMemory()) without closing it, and passes the
// daemon's target self-signed storage capability separately from any explicit
// file read handle. Returns a restore function for shutdown and tests.
func SetDaemonStore(store storage.Storage) func() {
	prev := daemonStoreOverride.Swap(&daemonStoreState{
		store:    store,
		hasStore: store != nil,
	})
	return func() {
		daemonStoreOverride.Store(prev)
	}
}

// runChecks runs the config phases over the configuration at configPath and
// answers their findings, with the tree the post-config phase judged. The tree
// is nil when that phase did not run: the configuration is missing, does not
// parse, or the loader refused it, and a finding above says which.
func runChecks(configPath string) (diags []diagnostic.Diagnostic, judged *config.Tree) {
	return runChecksWithDaemon(configPath, false)
}

func runChecksWithDaemon(configPath string, useDaemonStore bool) (diags []diagnostic.Diagnostic, judged *config.Tree) {
	var (
		store       storage.Storage
		closeStore  bool
		storeDiags  []diagnostic.Diagnostic
		targetStore diagnostic.TargetStoreCapability
		targetErr   error
	)

	daemonState := daemonStoreOverride.Load()
	if useDaemonStore && daemonState != nil {
		if daemonState.hasStore {
			targetStore = diagnostic.TargetStorePresent
		} else {
			targetStore = diagnostic.TargetStoreAbsent
		}
		if configPath == "" {
			// Daemon's own active config: read from the borrowed store without
			// closing it (supports both disk and memory stores).
			store = daemonState.store
			closeStore = false
			if store == nil {
				storeDiags = []diagnostic.Diagnostic{{
					Code:     diagnostic.CodeDoctorStorageUnavailable,
					Severity: diagnostic.SeverityWarning,
					Message:  storage.ErrNoStore.Error(),
					Path:     resolve.StoreDir(""),
					Fix:      "ze init",
				}}
			}
		} else {
			// Explicit confined file on daemon route: retain the confined file
			// read and disk inspection handle while preserving the daemon's own
			// target capability separately.
			store, storeDiags, _ = resolveStorageWithDiagErr(configPath)
			closeStore = store != nil
		}
	} else {
		var openErr error
		store, storeDiags, openErr = resolveStorageWithDiagErr(configPath)
		closeStore = store != nil
		switch {
		case configPath != "" && !cliio.IsStdin(configPath):
			// Local explicit file models `ze start <file>`, where
			// openExplicitStore opens or creates a store.
			targetStore = diagnostic.TargetStorePresent
		case store != nil:
			targetStore = diagnostic.TargetStorePresent
		case errors.Is(openErr, storage.ErrNoStore):
			targetStore = diagnostic.TargetStoreAbsent
		default:
			targetStore = diagnostic.TargetStoreInspectError
			targetErr = openErr
		}
	}

	diags = append(diags, storeDiags...)
	defer func() {
		if !closeStore {
			return
		}
		if store == nil {
			return
		}
		if err := store.Close(); err != nil {
			var tb textbuf.Buffer
			diags = append(diags, diagnostic.Diagnostic{
				Code:     diagnostic.CodeDoctorStorageUnavailable,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.Str("close storage: ").Err(err).String(),
			})
		}
	}()

	platform, platformDiags := resolveDoctorPlatform()
	diags = append(diags, platformDiags...)
	baseCtx := doctorCheckContext{
		Store:                 store,
		TargetStore:           targetStore,
		TargetStoreInspectErr: targetErr,
		ConfigDir:             resolve.StoreDir(configPath),
		Platform:              platform,
	}
	diags = append(diags, runDoctorChecks(doctorCheckPhasePreConfig, baseCtx)...)

	configData, configName, err := loadDoctorConfig(store, configPath)
	if err != nil {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeDoctorConfigMissing,
			Fix:      "ze init",
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
		})
		diags = append(diags, runDoctorChecks(doctorCheckPhaseMissingConfig, baseCtx)...)
		return diags, nil
	}

	// Before any parse: the step that reads which external plugins the config
	// declares and starts no program (config.PublishDeclaredSchemas). Served
	// by a daemon, the set the daemon joined at start answers; with no daemon
	// the compiled-in set does, and a section of an external plugin is
	// refused below with the command that reaches a running ze.
	declared, declaredErr := config.PublishDeclaredSchemasForInspection(config.ConfigSource{Text: string(configData), Path: configName})
	if declaredErr != nil {
		message, fix := configRefusalParts(declaredErr, configName)
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorConfigParse,
			Severity: diagnostic.SeverityError,
			Message:  message,
			Fix:      fix,
		})
		return diags, nil
	}

	// Parsed-tree checks MUST accept invalid semantics and apply nothing. Run
	// them before ReadConfig, whose refusal must not hide their diagnostics.
	parsed, parseErr := config.ParseTreeForValidation(string(configData))
	if parseErr != nil {
		message, fix := configRefusalParts(parseErr, configName)
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorConfigParse,
			Severity: diagnostic.SeverityError,
			Message:  message,
			Fix:      fix,
		})
		// A section only an external plugin's schema defines is an unknown
		// name when ze holds no schema of that plugin, and the parser cannot
		// name the plugin. One more finding says which external plugins the
		// config declares and why ze holds no schema of them here, with its
		// own fix, and only beside the refusal of an unknown name: no plugin's
		// missing schema explains any other refusal (DeclaredSchemas.Explain).
		if config.RefusesUnknownNode(parseErr) {
			if unchecked := declared.Unchecked(configName); unchecked != nil {
				message, fix = configRefusalParts(unchecked, configName)
				diags = append(diags, diagnostic.Diagnostic{
					Code:     doctorConfigParse,
					Severity: diagnostic.SeverityError,
					Message:  message,
					Fix:      fix,
				})
			}
		}
		return diags, nil
	}
	baseCtx.Tree = parsed
	diags = append(diags, runDoctorChecks(diagnostic.DoctorPhaseParsedConfig, baseCtx)...)

	result, loadErr := config.ReadConfig(string(configData), configName, nil)
	if loadErr != nil {
		message, fix := configRefusalParts(loadErr, configName)
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorConfigParse,
			Severity: diagnostic.SeverityError,
			Message:  message,
			Fix:      fix,
		})
		return diags, nil
	}

	tree := result.Tree
	checkCtx := doctorCheckContext{
		Tree:                  tree,
		ConfigDir:             result.ConfigDir,
		Plugins:               result.Plugins,
		Store:                 store,
		TargetStore:           targetStore,
		TargetStoreInspectErr: targetErr,
		Platform:              platform,
		DaemonConfig:          useDaemonStore && configPath == "" && daemonState != nil && daemonState.hasStore,
	}

	diags = append(diags, runDoctorChecks(doctorCheckPhasePostConfig, checkCtx)...)

	return diags, tree
}

// configRefusalParts splits refusal, a refusal of the config named configName,
// into the message and the fix of its doctor finding, so the report states the
// fix once, on its fix line. A refusal that holds an operator error and whose
// text ends with that error's fix line gives the text before the line and the
// fix alone. Any other refusal holds no fix of its own: the message is its
// whole text, and the fix is the command that lists every problem of the
// config with its line.
func configRefusalParts(refusal error, configName string) (message, fix string) {
	message = refusal.Error()
	held, ok := errors.AsType[*opererr.Error](refusal)
	if !ok {
		return message, "ze config validate " + configName
	}
	trimmed, ends := strings.CutSuffix(message, "\n"+doctorFixLabel+held.Fix())
	if !ends {
		return message, "ze config validate " + configName
	}
	return trimmed, held.Fix()
}

func resolveStorageWithDiag(configPath string) (storage.Storage, []diagnostic.Diagnostic) {
	s, diags, _ := resolveStorageWithDiagErr(configPath)
	return s, diags
}

func resolveStorageWithDiagErr(configPath string) (storage.Storage, []diagnostic.Diagnostic, error) {
	s, err := storage.OpenReadOnly(resolve.StoreDir(configPath), resolve.StoreDir(configPath))
	if err == nil {
		return s, nil, nil
	}
	code := diagnostic.CodeDoctorStorageUnavailable
	severity := diagnostic.SeverityError
	if errors.Is(err, storage.ErrNoStore) {
		severity = diagnostic.SeverityWarning
	}
	if errors.Is(err, storage.ErrPermissions) {
		code = codeDoctorStorePermissions
	}
	return nil, []diagnostic.Diagnostic{{
		Code: code, Severity: severity, Message: err.Error(),
		Path: resolve.StoreDir(configPath),
	}}, err
}

// loadDoctorConfig returns the config bytes for the doctor check: from configPath
// (or stdin when "-") if given, otherwise from the store's active config. Renamed
// from loadConfigData to end the name collision with the (now-removed) helper in
// internal/component/config/cli (AC-18).
func loadDoctorConfig(store storage.Storage, configPath string) ([]byte, string, error) {
	if configPath != "" {
		data, err := cliio.ReadFile(configPath) // "-" reads stdin
		if err != nil {
			return nil, "", fmt.Errorf("config file: %w", err)
		}
		return data, configPath, nil
	}
	if store == nil {
		return nil, "", errors.New("config storage unavailable; run ze init or name a config file")
	}

	configName, err := resolve.DefaultConfig(store)
	if err != nil {
		return nil, "", err
	}
	activeKey := zefs.KeyFileActive.Key(configName)
	data, err := store.ReadFile(activeKey)
	if err != nil {
		data, err = store.ReadFile(configName)
	}
	if err != nil {
		return nil, "", fmt.Errorf("no config found (tried %s): %w", configName, err)
	}
	return data, configName, nil
}

// outputJSON draws the readiness result as indented JSON on stdout, and
// answers exit 1 when the box is not ready.
func outputJSON(result diagnostic.DoctorResult) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		var msg textbuf.Buffer
		msg.Str("error: ").Err(err).Byte('\n')
		os.Stderr.WriteString(msg.String()) //nolint:errcheck // the exit code carries the failure; a stderr write error has no other channel
		return 1
	}
	if !result.Ready {
		return 1
	}
	return 0
}

// doctorFixIndent aligns a fix line under the message after the six-column
// severity tag ("ERROR ", "WARN  ", "INFO  ").
const doctorFixIndent = "      "

// doctorFixLabel opens a fix line, the same label an operator error draws
// before its fix (internal/core/opererr), so one word means "run this"
// everywhere.
const doctorFixLabel = "fix: "

// fixRerunDoctor is the fix of a finding whose check could not run: once the
// cause the message names is gone, running the readiness checks again gets
// the answer. It is not fixAskActiveConfig, which tells a caller to drop a
// config file the daemon would not read, though both spell the same command.
const fixRerunDoctor = "ze doctor"

// outputText draws the readiness result as the text report on stdout, and
// answers exit 1 when the box is not ready.
func outputText(result diagnostic.DoctorResult) int {
	diags := result.Diagnostics
	ready := result.Ready
	b := textbuf.Get()
	defer b.Release()

	if len(diags) == 0 {
		b.Str("all checks passed\n")
		if err := b.StdOut(); err != nil {
			return 1
		}
		return 0
	}

	errCount := 0
	warnCount := 0
	for i := range diags {
		switch diags[i].Severity {
		case diagnostic.SeverityError:
			errCount++
			b.Str("ERROR ")
		case diagnostic.SeverityWarning:
			warnCount++
			b.Str("WARN  ")
		case diagnostic.SeverityInfo:
			// A fact, not a problem: never counted, never fails readiness.
			b.Str("INFO  ")
		default:
			// A severity outside the declared three is drawn and counted as a
			// warning, as normalizeSeverity (doctor/cmd) maps a plugin's, so an
			// unrecognized finding is never shown as less than a problem.
			warnCount++
			b.Str("WARN  ")
		}
		b.Str("[").Str(diags[i].Code).Str("] ").Str(diags[i].Message).Byte('\n')
		// The command that fixes the finding sits on a line of its own, under
		// the message it answers, so an operator who scans for what to run
		// finds it (ai/rules/user-facing-errors.md). A finding with no fix
		// draws no line.
		if diags[i].Fix != "" {
			b.Str(doctorFixIndent).Str(doctorFixLabel).Str(diags[i].Fix).Byte('\n')
		}
	}

	b.Byte('\n')
	if ready {
		b.Str("ready")
	} else {
		b.Str("not ready")
	}
	b.Str(" (").Str(strconv.Itoa(errCount)).Str(" errors, ").Str(strconv.Itoa(warnCount)).Str(" warnings)\n")

	if err := b.StdOut(); err != nil {
		return 1
	}
	if !ready {
		return 1
	}
	return 0
}

// configKeyword introduces the config file the readiness checks read. Without
// it the checks read the active config from the store.
const configKeyword = "config"

// doctorHelpPage is the usage page of ze doctor.
func doctorHelpPage() helpfmt.Page {
	return helpfmt.Page{
		Command:   fixAskActiveConfig,
		ShortHelp: "Check system readiness for running Ze",
		Usage: []string{
			"ze doctor [--json] [config <file>]",
			"ze doctor [--json] kernel-capabilities",
		},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "--json", Desc: "Output structured JSON diagnostics"},
				{Name: "config <file>", Desc: "Check this config file instead of the active config in the store; - reads stdin"},
				{Name: "kernel-capabilities", Desc: "Probe every kernel feature Ze enrolls, whatever the configuration uses; exit 0 only when all are present"},
			}},
		},
		Examples: []string{
			fixAskActiveConfig,
			"ze doctor --json",
			"ze doctor --json config /etc/ze/ze.conf",
			"ze doctor --json kernel-capabilities",
		},
	}
}
