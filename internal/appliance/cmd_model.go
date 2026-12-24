// Design: docs/architecture/appliance/builder.md -- list and show the hardware models
// Related: modelreg.go -- the registry these commands print

package appliance

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	modelActionList = "list"
	modelActionShow = "show"

	modelCommand     = kernelbuilder.HostDriver + " appliance model "
	modelListCommand = modelCommand + modelActionList
	modelShowCommand = modelCommand + modelActionShow + " "
	// modelShowUsage is the show command with its operand left to fill in.
	modelShowUsage = modelShowCommand + "<name>"

	// genericModelDescription and genericModelArch are what the commands print
	// for generic, which has no file to state them.
	genericModelDescription = "No hardware model: the builder's defaults"
	genericModelArch        = "any"

	// modelConsoleDefault stands for the consoles of an appliance whose model
	// states none.
	modelConsoleDefault = "default"

	// modelLabelWidth is the column the values of `model show` start at. It
	// holds the longest label, "kernel-profile:", and a space.
	modelLabelWidth = 16
)

func runModel(args []string) int {
	if len(args) == 0 {
		modelUsage()
		return exitError
	}

	action := args[0]
	if isHelpArg(action) {
		modelUsage()
		return exitOK
	}
	switch action {
	case modelActionList:
		return runModelList(args[1:])
	case modelActionShow:
		return runModelShow(args[1:])
	default:
		return refuseModel(opererr.New(
			"Unknown appliance model action "+strconv.Quote(action),
			"The first token after `appliance model` must be an action keyword (list or show)",
			modelListCommand,
		))
	}
}

func modelUsage() {
	textbuf.New().Str("Usage:\n").
		Str("  ").Str(modelListCommand).Byte('\n').
		Str("  ").Str(modelShowUsage).Byte('\n').
		StdErr() //nolint:errcheck // usage text
}

// refuseModel prints an operator error and answers the exit code of a refusal.
func refuseModel(refusal *opererr.Error) int {
	fmt.Fprintln(os.Stderr, refusal) //nolint:errcheck // CLI diagnostic
	return exitError
}

// warnModel prints an operator error that leaves the command's exit code alone.
func warnModel(refusal *opererr.Error) {
	fmt.Fprintln(os.Stderr, "warning: "+refusal.Error()) //nolint:errcheck // CLI diagnostic
}

// runModelList prints generic and every well-formed model. It fails when a
// model file is malformed, because its list is then not complete.
func runModelList(args []string) int {
	if len(args) != 0 {
		return refuseModel(opererr.New(
			"Appliance model list takes no operand, and got "+strconv.Quote(args[0]),
			"It prints every hardware model; `appliance model show` prints one",
			modelListCommand,
		))
	}

	scan := scanModels()
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	writeModelRow(w, "NAME", "ARCH", "DESCRIPTION")
	writeModelRow(w, genericModelName, genericModelArch, genericModelDescription)
	for i := range scan.models {
		model := &scan.models[i]
		writeModelRow(w, model.name, model.arch, model.description)
	}
	w.Flush() //nolint:errcheck // stdout

	if scan.absent {
		textbuf.New().Str("hardware model directory ").Str(modelDir).
			Str(" not found; run this command from the top of the Ze source tree to list its models\n").
			StdErr() //nolint:errcheck // CLI diagnostic
		return exitOK
	}
	if scan.unreadable != nil {
		return refuseModel(scan.unreadable)
	}
	reportMalformedModels(&scan)
	if len(scan.malformed) > 0 {
		return exitError
	}
	return exitOK
}

// writeModelRow writes one row of the list, its columns split by the tabs the
// table writer aligns.
func writeModelRow(w io.Writer, name, arch, description string) {
	var row textbuf.Buffer
	row.Str(name).Byte('\t').Str(arch).Byte('\t').Str(description).Byte('\n')
	io.WriteString(w, row.String()) //nolint:errcheck // stdout, through the table writer
}

// runModelShow prints every fact of one model. The malformed file of another
// model is reported and does not fail it, and neither does what is said of the
// model's drivers.
func runModelShow(args []string) int {
	if len(args) != 1 {
		return refuseModel(opererr.New(
			"Appliance model show requires exactly one hardware model name, and got "+strconv.Itoa(len(args)),
			"It prints the facts of one model",
			modelShowUsage,
		))
	}

	name := args[0]
	// The rule also refuses a leading dash, so an option never reads as a name.
	if !validKernelProfileRe.MatchString(name) {
		return refuseModel(opererr.New(
			"Invalid hardware model name "+strconv.Quote(name),
			"A model name holds lowercase letters, digits and dashes, and starts with a letter or a digit",
			modelListCommand,
		))
	}
	if name == genericModelName {
		var out textbuf.Buffer
		writeModelFact(&out, "name:", genericModelName)
		writeModelFact(&out, "description:", genericModelDescription)
		writeModelFact(&out, "arch:", genericModelArch)
		writeModelFact(&out, "console:", modelConsoleDefault)
		out.StdOut() //nolint:errcheck // CLI output
		return exitOK
	}

	scan := scanModels()
	if scan.absent {
		// The command reads no base directory and no file operand, so its text
		// is not operatorCommand's.
		refusal, _ := modelRefusal(
			&modelFailure{kind: modelDirAbsent, model: name},
			modelUse{command: modelShowCommand + name},
		)
		return refuseModel(refusal)
	}
	if scan.unreadable != nil {
		return refuseModel(scan.unreadable)
	}
	reportMalformedModels(&scan)
	if model, found := scan.find(name); found {
		printModel(model)
		reportModelDrivers(model)
		return exitOK
	}
	if scan.refused(name) {
		return exitError
	}
	return refuseModel(opererr.New(
		"Unknown hardware model "+name,
		"No file "+modelDir+"/"+name+".model exists. The known models are "+strings.Join(scan.names(), ", "),
		modelListCommand,
	))
}

// reportMalformedModels prints the refusal of each malformed model file.
func reportMalformedModels(scan *modelScan) {
	for i := range scan.malformed {
		refuseModel(scan.malformed[i].refusal)
	}
}

// reportModelDrivers warns of each driver of the model that the runtime
// kernel's fragments do not ask for in the form its kind takes, or that nothing
// could be compared. A model that states no driver reads no fragment.
func reportModelDrivers(model *hardwareModel) {
	if len(model.drivers) == 0 {
		return
	}
	options, err := requestedKernelOptions()
	if err != nil {
		warnModel(driversNotChecked(err, "hardware model "+model.name, modelShowCommand+model.name))
		return
	}
	for _, gap := range driverGaps(model, options) {
		warnModel(gap)
	}
}

// printModel prints one line for each fact the model states. A model that
// states no console gets the default's line; no other absent key gets one.
func printModel(model *hardwareModel) {
	console := model.console.text
	if console == "" {
		console = modelConsoleDefault
	}
	modes := make([]string, 0, len(model.firmware))
	for _, mode := range model.firmware {
		modes = append(modes, mode.String())
	}

	var out textbuf.Buffer
	writeModelFact(&out, "name:", model.name)
	writeModelFact(&out, "description:", model.description)
	writeModelFact(&out, "arch:", model.arch)
	writeModelFact(&out, "kernel-profile:", model.kernelProfile)
	writeModelFact(&out, "console:", console)
	writeModelFact(&out, "firmware:", strings.Join(modes, ", "))
	for _, driver := range model.drivers {
		writeModelFact(&out, "driver:", driver.symbol+" ("+driver.kind.String()+")")
	}
	for _, platform := range model.oniePlatforms {
		writeModelFact(&out, "onie-platform:", platform)
	}
	writeModelFact(&out, "dtb:", model.dtb)
	writeModelFact(&out, "vpp-platform:", model.vppPlatform)
	writeModelFact(&out, "bios-version:", model.biosVersion)
	out.StdOut() //nolint:errcheck // CLI output
}

// writeModelFact writes one aligned line, or nothing for a value the model
// does not state.
func writeModelFact(out *textbuf.Buffer, label, value string) {
	if value == "" {
		return
	}
	out.PadRight(label, modelLabelWidth).Str(value).Byte('\n')
}
