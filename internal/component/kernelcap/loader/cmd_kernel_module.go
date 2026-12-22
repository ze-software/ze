// Design: docs/architecture/doctor-and-health-checks.md -- ze kernel module load local command
// Overview: register_cmd.go -- root registration and offline flag declaration
// Related: loader.go -- Load entry point executed by this command
//
// Implements `ze kernel module load [--config <path>]`. It reads the same
// configuration tree `runYANGConfig` uses (active stored config by default, or
// an explicit file via --config), executes loader.Load(tree), and prints
// structured output (human-readable one row per module by default, or rendered
// through the pipe layer via `| json`, `| yaml`, `| table`, or ze.cli.format).
// Exits 0 whether or not any module failed to load (the daemon's start gate is
// the refusal); exits non-zero only on usage errors or config-read/parse errors.

package loader

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	kernelModuleSub             = "module"
	kernelModuleLoadSub         = "load"
	kernelModuleLoadPath        = "kernel module load"
	cmdZeKernelModuleLoad       = "ze kernel module load"
	usageKernelModuleLoad       = "ze kernel module load [--config <path>]"
	exampleSudoKernelModuleLoad = "sudo ze kernel module load"
	exampleConfigLoad           = "sudo ze kernel module load --config /etc/ze/ze.conf"
	kernelPipeWord              = "|"
	envKeyCLIFormat             = "ze.cli.format"
)

// KernelModuleRow is one module entry in the structured answer of
// `ze kernel module load`.
type KernelModuleRow struct {
	Module     string   `json:"module"`
	Status     string   `json:"status"`
	Subsystems []string `json:"subsystems"`
	ConfigLeaf string   `json:"config-leaf,omitempty"`
	Stderr     string   `json:"stderr,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// KernelModuleLoadAnswer is the structured ResponseData payload returned by
// `ze kernel module load`. Every field carries a lowercase kebab-case JSON tag.
type KernelModuleLoadAnswer struct {
	plugin.DataMarker
	KernelRelease      string            `json:"kernel-release"`
	KernelIdentity     string            `json:"kernel-identity"`
	VendorFamily       string            `json:"vendor-family,omitempty"`
	VendorID           string            `json:"vendor-id,omitempty"`
	ModprobePath       string            `json:"modprobe-path,omitempty"`
	Precondition       string            `json:"precondition"`
	PreconditionReason string            `json:"precondition-reason,omitempty"`
	Modules            []KernelModuleRow `json:"modules"`
}

var _ plugin.ResponseData = KernelModuleLoadAnswer{}

type moduleLoadFunc func(*config.Tree) *kernelcap.LoadRecord
type kernelSubHandler func(args []string, stdout, stderr io.Writer, runLoad moduleLoadFunc) int

var kernelSubcommands = map[string]kernelSubHandler{
	kernelModuleSub: runKernelModule,
}

var kernelModuleActions = map[string]kernelSubHandler{
	kernelModuleLoadSub: runKernelModuleLoad,
}

func runKernel(args []string, stdout, stderr io.Writer, runLoad moduleLoadFunc) int {
	if len(args) == 0 {
		writeKernelUsage(stderr)
		return 1
	}
	sub := args[0]
	if isKernelHelpArg(sub) {
		writeKernelUsage(stdout)
		return 0
	}
	handler, ok := kernelSubcommands[sub]
	if !ok {
		writeOperErr(stderr, opererr.New(
			"unknown kernel subcommand "+strconv.Quote(sub),
			"only 'module' is supported under 'ze kernel'",
			cmdZeKernelModuleLoad,
		))
		writeKernelUsage(stderr)
		return 1
	}
	return handler(args[1:], stdout, stderr, runLoad)
}

func runKernelModule(args []string, stdout, stderr io.Writer, runLoad moduleLoadFunc) int {
	if len(args) == 0 {
		writeKernelModuleUsage(stderr)
		return 1
	}
	action := args[0]
	if isKernelHelpArg(action) {
		writeKernelModuleUsage(stdout)
		return 0
	}
	handler, ok := kernelModuleActions[action]
	if !ok {
		writeOperErr(stderr, opererr.New(
			"unknown kernel module action "+strconv.Quote(action),
			"only 'load' is supported under 'ze kernel module'",
			cmdZeKernelModuleLoad,
		))
		writeKernelModuleUsage(stderr)
		return 1
	}
	return handler(args[1:], stdout, stderr, runLoad)
}

func runKernelModuleLoad(args []string, stdout, stderr io.Writer, runLoad moduleLoadFunc) int {
	toolArgs, pipeStr := splitKernelPipeArgs(args)

	if len(toolArgs) == 1 && isKernelHelpArg(toolArgs[0]) {
		writeKernelModuleLoadUsage(stdout)
		return 0
	}

	fs := flag.NewFlagSet("ze kernel module load", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { writeKernelModuleLoadUsage(stderr) }
	configPath := fs.String("config", "", "path to configuration file (default: active stored config)")

	if err := fs.Parse(toolArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() > 0 {
		writeOperErr(stderr, opererr.New(
			"unexpected argument "+strconv.Quote(fs.Arg(0)),
			"ze kernel module load accepts only --config <path> and pipe operators",
			"ze kernel module load --config <path>",
		))
		return 1
	}

	pipeInput := kernelModuleLoadPath
	if pipeStr != "" {
		var tb textbuf.Buffer
		pipeInput = tb.Str(kernelModuleLoadPath).Str(" | ").Str(pipeStr).String()
	}
	line, pipeErr := command.ReadLocalLine(pipeInput, "")
	if pipeErr != "" {
		writeOperErr(stderr, opererr.New(
			"invalid pipe chain: "+pipeErr,
			"ze kernel module load renders structured output through the pipe layer",
			"ze kernel module load '|' json",
		))
		return 1
	}

	tree, loadErr := loadKernelModuleConfigTree(*configPath)
	if loadErr != nil {
		writeOperErr(stderr, loadErr)
		return 1
	}

	rec := runLoad(tree)
	answer := buildKernelModuleLoadAnswer(rec)

	if pipeStr != "" {
		return renderKernelModuleLoadPiped(answer, &line, stdout, stderr)
	}
	if env.Get(envKeyCLIFormat) != "" {
		return renderKernelModuleLoadPiped(answer, &line, stdout, stderr)
	}
	return renderKernelModuleLoadText(answer, stdout, stderr)
}

func buildKernelModuleLoadAnswer(rec *kernelcap.LoadRecord) KernelModuleLoadAnswer {
	answer := KernelModuleLoadAnswer{
		Modules: []KernelModuleRow{},
	}
	if rec == nil {
		return answer
	}
	answer.KernelRelease = rec.KernelRelease
	answer.KernelIdentity = rec.KernelIdentity.String()
	answer.VendorFamily = rec.VendorFamily
	answer.VendorID = rec.VendorID
	answer.ModprobePath = rec.ModprobePath
	answer.Precondition = rec.Precondition.String()
	answer.PreconditionReason = rec.PreconditionReason
	if len(rec.Outcomes) > 0 {
		rows := make([]KernelModuleRow, 0, len(rec.Outcomes))
		for i := range rec.Outcomes {
			out := &rec.Outcomes[i]
			subs := append([]string(nil), out.Subsystems...)
			if subs == nil {
				subs = []string{}
			}
			rows = append(rows, KernelModuleRow{
				Module:     out.Module,
				Status:     out.Status.String(),
				Subsystems: subs,
				ConfigLeaf: out.ConfigLeaf,
				Stderr:     out.Stderr,
				Error:      out.Err,
			})
		}
		answer.Modules = rows
	}
	return answer
}

func renderKernelModuleLoadPiped(answer KernelModuleLoadAnswer, line *command.LocalLine, stdout, stderr io.Writer) int {
	encoded, err := json.Marshal(answer)
	if err != nil {
		writeOperErr(stderr, opererr.Wrap(err,
			"cannot encode kernel module load result",
			"structured output serialization failed unexpectedly",
			cmdZeKernelModuleLoad,
		))
		return 1
	}
	rendered := line.Render(string(encoded))
	if command.IsSaveWriteFailure(rendered) {
		writeLine(stderr, rendered)
		return 3
	}
	if command.IsPipeError(rendered) {
		writeLine(stderr, rendered)
		return 2
	}
	writeLine(stdout, rendered)
	return 0
}

func renderKernelModuleLoadText(answer KernelModuleLoadAnswer, stdout, stderr io.Writer) int {
	var tb textbuf.Buffer
	tb.Str("kernel: release=").Str(nonEmptyOrDash(answer.KernelRelease)).
		Str(" identity=").Str(nonEmptyOrDash(answer.KernelIdentity))
	if answer.VendorFamily != "" {
		tb.Str(" vendor-family=").Str(answer.VendorFamily)
	}
	if answer.ModprobePath != "" {
		tb.Str(" modprobe=").Str(answer.ModprobePath)
	}
	tb.Str(" precondition=").Str(nonEmptyOrDash(answer.Precondition))
	if answer.PreconditionReason != "" {
		tb.Str(" (").Str(answer.PreconditionReason).Byte(')')
	}
	tb.Byte('\n')

	if len(answer.Modules) == 0 {
		tb.Str("no kernel modules required\n")
	} else {
		for i := range answer.Modules {
			row := &answer.Modules[i]
			tb.Str(row.Module).Str("\t").Str(row.Status)
			if len(row.Subsystems) > 0 {
				tb.Str("\tsubsystems=").Join(row.Subsystems, ",")
			}
			if row.ConfigLeaf != "" {
				tb.Str("\tconfig=").Str(row.ConfigLeaf)
			}
			if row.Stderr != "" {
				tb.Str("\tstderr=").Str(row.Stderr)
			}
			if row.Error != "" && row.Error != row.Stderr {
				tb.Str("\terror=").Str(row.Error)
			}
			tb.Byte('\n')
		}
	}

	if _, err := io.WriteString(stdout, tb.String()); err != nil {
		writeOperErr(stderr, opererr.Wrap(err,
			"cannot write kernel module load output",
			"stdout closed before output completed",
			cmdZeKernelModuleLoad,
		))
		return 1
	}
	return 0
}

func loadKernelModuleConfigTree(configPath string) (*config.Tree, error) {
	if configPath != "" {
		data, err := cliio.ReadFile(configPath)
		if err != nil {
			return nil, opererr.Wrap(err,
				"cannot read configuration file "+configPath,
				"ze kernel module load needs the configuration to determine which kernel modules to load",
				"ze kernel module load --config <path>",
			)
		}
		return parseKernelModuleConfig(data, configPath)
	}

	storeDir := resolve.StoreDir("")
	data, configName, err := readStoredActiveConfig(storeDir)
	if err != nil {
		return nil, err
	}
	return parseKernelModuleConfig(data, configName)
}

func readStoredActiveConfigDirect(storeDir string) ([]byte, string, error) {
	store, err := storage.OpenReadOnly(storeDir, storeDir)
	if err != nil {
		return nil, "", opererr.Wrap(err,
			"cannot open configuration store at "+storeDir,
			"ze kernel module load reads the stored active configuration when --config is omitted",
			"ze init",
		)
	}
	defer func() {
		if closeErr := store.Close(); closeErr != nil {
			loaderLog().Warn("close read-only config store failed",
				"code", diagnostic.CodeDoctorStorageUnavailable,
				"error", closeErr,
			)
		}
	}()

	configName, err := resolve.DefaultConfig(store)
	if err != nil {
		return nil, "", opererr.Wrap(err,
			"cannot resolve default configuration name",
			"ze kernel module load needs the active configuration in the store",
			"ze init",
		)
	}

	activeKey := zefs.KeyFileActive.Key(configName)
	data, err := store.ReadFile(activeKey)
	if err != nil {
		data, err = store.ReadFile(configName)
	}
	if err != nil {
		return nil, "", opererr.Wrap(err,
			"cannot read stored configuration "+configName,
			"ze kernel module load needs the active configuration to determine required kernel modules",
			"ze config edit",
		)
	}
	return data, configName, nil
}

func parseKernelModuleConfig(data []byte, configName string) (*config.Tree, error) {
	if _, err := config.PublishDeclaredSchemasForInspection(context.Background(), config.ConfigSource{
		Text: string(data),
		Path: configName,
	}); err != nil {
		return nil, opererr.Wrap(err,
			"cannot read declared plugin schemas for "+configName,
			"fix the plugin declaration before loading kernel modules",
			"ze config validate "+configName,
		)
	}

	// ReadConfigForStart mirrors runYANGConfig so ze kernel module load evaluates
	// the exact same configuration tree the daemon start gate judges (R-1).
	result, err := config.ReadConfigForStart(string(data), configName, nil)
	if err != nil {
		return nil, opererr.Wrap(err,
			"cannot parse configuration "+configName,
			"fix the configuration error before loading kernel modules",
			"ze config validate "+configName,
		)
	}
	return result.Tree, nil
}

func splitKernelPipeArgs(args []string) (toolArgs []string, pipeStr string) {
	for i, arg := range args {
		if arg != kernelPipeWord {
			continue
		}
		var tb textbuf.Buffer
		return args[:i:i], tb.Join(args[i+1:], " ").String()
	}
	return args, ""
}

func isKernelHelpArg(arg string) bool {
	switch arg {
	case "help", "-h", "--help":
		return true
	default:
		return false
	}
}

func nonEmptyOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func writeOperErr(w io.Writer, err error) {
	var tb textbuf.Buffer
	io.WriteString(w, tb.Str("error: ").Err(err).Byte('\n').String()) //nolint:errcheck // CLI stderr diagnostic
}

func writeLine(w io.Writer, text string) {
	if text == "" {
		return
	}
	io.WriteString(w, text) //nolint:errcheck // CLI output
	if !strings.HasSuffix(text, "\n") {
		io.WriteString(w, "\n") //nolint:errcheck // CLI output
	}
}

func writeKernelUsage(w io.Writer) {
	p := helpfmt.Page{
		Command:   "ze kernel",
		ShortHelp: "Inspect and load required Linux kernel modules",
		Usage:     []string{usageKernelModuleLoad},
		Sections: []helpfmt.HelpSection{
			{Title: "Commands", Entries: []helpfmt.HelpEntry{
				{Name: "module load", Desc: "Load Linux kernel modules declared by in-use features on vendor kernels"},
			}},
		},
		Examples: []string{
			exampleSudoKernelModuleLoad,
			exampleConfigLoad,
		},
	}
	p.WriteTo(w, false)
}

func writeKernelModuleUsage(w io.Writer) {
	p := helpfmt.Page{
		Command:   "ze kernel module",
		ShortHelp: "Manage Linux kernel modules required by Ze configuration",
		Usage:     []string{usageKernelModuleLoad},
		Sections: []helpfmt.HelpSection{
			{Title: "Actions", Entries: []helpfmt.HelpEntry{
				{Name: "load", Desc: "Load missing kernel modules declared by in-use features on vendor kernels"},
			}},
		},
		Examples: []string{
			exampleSudoKernelModuleLoad,
			exampleConfigLoad,
		},
	}
	p.WriteTo(w, false)
}

func writeKernelModuleLoadUsage(w io.Writer) {
	p := helpfmt.Page{
		Command:   cmdZeKernelModuleLoad,
		ShortHelp: "Load Linux kernel modules required by the configuration on vendor kernels",
		Usage:     []string{usageKernelModuleLoad},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "--config <path>", Desc: "Read configuration from path (or - for stdin) instead of the active stored config"},
			}},
			{Title: "Exit codes", Entries: []helpfmt.HelpEntry{
				{Name: "0", Desc: "Loader completed (even if a module failed to load; the daemon start gate refuses missing features)"},
				{Name: "1", Desc: "Usage error or configuration read/parse error"},
			}},
		},
		Examples: []string{
			exampleSudoKernelModuleLoad,
			exampleConfigLoad,
			"sudo ze kernel module load '|' json",
		},
	}
	p.WriteTo(w, false)
}
