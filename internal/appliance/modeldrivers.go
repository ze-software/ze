// Design: docs/architecture/appliance/kernel-profiles.md -- a model's drivers against the runtime kernel's fragments
// Overview: modelreg.go -- the registry whose models state the drivers

package appliance

import (
	"path/filepath"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// driverForm is how the runtime kernel has to hold a driver of one kind.
type driverForm struct {
	state kernelOptionState
	// value is what a fragment writes after the `=` for the state.
	value string
	// words name the state to an operator.
	words string
	// reason says why the kind takes this form and no other, as a sentence
	// without its full stop.
	reason string
}

// form answers the one form the kind takes. The rule is "Built in or loadable"
// in kernel-profiles.md.
func (k driverKind) form() driverForm {
	switch k {
	case driverBootCritical:
		return driverForm{
			state:  kernelOptionBuiltIn,
			value:  "y",
			words:  "built in",
			reason: "Modules load at `ze start`, after the root file system is mounted, so a driver the box needs to boot must be built in",
		}
	case driverNIC:
		return driverForm{
			state:  kernelOptionLoadable,
			value:  "m",
			words:  "loadable",
			reason: "A driver for physical hardware is a module, so that a guest holds only the drivers of the devices it has",
		}
	case driverKindUnspecified:
		panic("BUG: a hardware model driver has no kind")
	default:
		panic("BUG: unknown hardware model driver kind")
	}
}

// requestedKernelOptions answers what the runtime kernel's fragments under the
// working directory ask of each option they name.
func requestedKernelOptions() (map[string]KernelOption, error) {
	fragments, _, err := RuntimeKernelLayers(".")
	if err != nil {
		return nil, err
	}
	return RuntimeKernelOptions(fragments)
}

// driverGaps answers one operator error for each driver of the model that
// options, the answer of requestedKernelOptions, do not hold in the form its
// kind takes. It says what the fragments ask for, never what a built kernel
// holds: defconfig can supply a driver no fragment names.
func driverGaps(model *hardwareModel, options map[string]KernelOption) []*opererr.Error {
	var gaps []*opererr.Error
	for _, driver := range model.drivers {
		symbol := kernelSymbolPrefix + driver.symbol
		form := driver.kind.form()
		option, named := options[symbol]
		if !named {
			gaps = append(gaps, driverGap(model.name, symbol, form,
				"no fragment of the runtime kernel names it", form.reason,
				"add "+symbol+"="+form.value+" to "+filepath.Join(runtimeKernelConfigDir, runtimeKernelProfile+".config")))
			continue
		}
		if option.state == form.state {
			continue
		}

		// The fix is in the file that holds the last line. A line added to
		// runtime.config would lose to an include, which is read after it.
		reason := form.reason
		if filepath.Dir(option.fragment) == kernelCommonDir {
			reason += ". Other kernels include " + option.fragment + " too, so the change reaches each of them"
		}
		gaps = append(gaps, driverGap(model.name, symbol, form,
			option.fragment+" holds "+option.statement(symbol), reason,
			"change "+symbol+" to ="+form.value+" in "+option.fragment))
	}
	return gaps
}

// driverGap words one gap. now says what the fragments hold for the symbol.
func driverGap(model, symbol string, form driverForm, now, reason, fix string) *opererr.Error {
	problem := textbuf.New().Str("Hardware model ").Str(model).Str(" needs the driver ").Str(symbol).
		Byte(' ').Str(form.words).Str(" (=").Str(form.value).Str("), and ").Str(now)
	return opererr.New(problem.String(), reason, fix)
}

// statement quotes the fragment line that gave the option called symbol its
// state.
func (o KernelOption) statement(symbol string) string {
	line := symbol + "=" + o.value
	if o.state == kernelOptionUnset {
		line = "# " + symbol + kernelUnsetSuffix
	}
	return textbuf.New().Quoted(line).String()
}

// driversNotChecked is the answer for drivers nothing could compare, because
// the fragments cannot be resolved or read. whose names the models, and fix is
// the command that compares again.
func driversNotChecked(cause error, whose, fix string) *opererr.Error {
	return opererr.Wrap(cause,
		"The drivers of "+whose+" were not checked against the runtime kernel's fragments",
		"The fragments are files of the Ze source tree, read relative to the working directory. "+
			"Run the command from the top of that tree, or restore the file the error names. The error",
		fix,
	)
}
