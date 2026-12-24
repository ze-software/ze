package appliance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	// The reasons a driver takes one form, as both surfaces give them.
	bootCriticalReason = "Modules load at `ze start`, after the root file system is mounted, so a driver the box needs to boot must be built in"
	nicReason          = "A driver for physical hardware is a module, so that a guest holds only the drivers of the devices it has"

	// controlDrivers are two drivers of a test's model, and controlFragment
	// asks for each in its form, so a report that names one is wrong.
	controlDrivers  = `{"symbol": "IGC", "kind": "nic"}, {"symbol": "BLK_DEV_NVME", "kind": "boot-critical"}`
	controlFragment = "CONFIG_IGC=m\nCONFIG_BLK_DEV_NVME=y\n"
	controlFacts    = "driver:         IGC (nic)\ndriver:         BLK_DEV_NVME (boot-critical)\n"
)

// enterDriverTree makes a source tree the working directory: the fragments of
// writeRuntimeFragmentTree, with nothing in its base profile, and a model
// directory with no file.
func enterDriverTree(t *testing.T, kernel, runtime, shared string) {
	t.Helper()
	t.Chdir(writeRuntimeFragmentTree(t, kernel, "", runtime, shared))
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// writeDriverModel writes a model whose first driver is R8169, of the given
// kind, with the two control drivers after it.
func writeDriverModel(t *testing.T, name, kind string) {
	t.Helper()
	writeModelFile(t, name, modelBody(archAMD64,
		`"drivers": [{"symbol": "R8169", "kind": "`+kind+`"}, `+controlDrivers+`]`))
}

// driverModelFacts is the stdout of `model show basalt-9` for the file
// writeDriverModel writes.
func driverModelFacts(kind string) string {
	return "name:           basalt-9\n" +
		"description:    Box used by this test\n" +
		"arch:           amd64\n" +
		"console:        default\n" +
		"driver:         R8169 (" + kind + ")\n" + controlFacts
}

// requireDriverWarnings checks that `model show basalt-9` prints the facts alone
// on stdout, each of wants as one warning on stderr, and exits 0, and that the
// doctor check answers the same texts. An empty wants is a report with no word.
func requireDriverWarnings(t *testing.T, facts string, wants ...string) {
	t.Helper()
	code, stdout, stderr := runModelCommand(t, "show", "basalt-9")
	if code != exitOK {
		t.Errorf("show exits %d, want %d", code, exitOK)
	}
	if stdout != facts {
		t.Errorf("stdout is:\n%s\nwant:\n%s", stdout, facts)
	}
	var warnings strings.Builder
	for _, want := range wants {
		warnings.WriteString("warning: " + want + "\n")
	}
	if stderr != warnings.String() {
		t.Errorf("stderr is:\n%s\nwant:\n%s", stderr, warnings.String())
	}
	requireDoctorWarnings(t, wants...)
}

// requireDoctorWarnings checks that the registered doctor check answers wants,
// in order, each as a warning under the model code.
func requireDoctorWarnings(t *testing.T, wants ...string) {
	t.Helper()
	diags := runModelDoctorCheck(t)
	if len(diags) != len(wants) {
		t.Fatalf("the doctor check answers %d findings, want %d: %+v", len(diags), len(wants), diags)
	}
	for i, want := range wants {
		if diags[i].Code != "doctor-appliance-model" {
			t.Errorf("code = %q, want doctor-appliance-model", diags[i].Code)
		}
		if diags[i].Severity != diagnostic.SeverityWarning {
			t.Errorf("severity = %q, want warning", diags[i].Severity)
		}
		if text := diags[i].Message + "\nfix: " + diags[i].Fix; text != want {
			t.Errorf("the finding reads:\n%s\nwant:\n%s", text, want)
		}
	}
}

// VALIDATES: spec-onie-1-runtime-fragment-reader AC-6, AC-28 -- a driver no
// fragment asks for in its form is one warning on each surface, with its value
// now, the form, the reason and the file to edit, and changes no fact and no
// exit code.
// PREVENTS: a box with no management port that nothing warned of, a report that
// names a driver in its form, and a fix in a file that a later include overrides.
func TestModelReportsADriverNoFragmentSets(t *testing.T) {
	const (
		nicNeed  = "Hardware model basalt-9 needs the driver CONFIG_R8169 loadable (=m), and "
		bootNeed = "Hardware model basalt-9 needs the driver CONFIG_R8169 built in (=y), and "
		kernel   = "deploy/kernel/runtime/kernel.config"
		runtime  = "deploy/kernel/runtime/runtime.config"
		shared   = "deploy/kernel/builder/common/shared.config"
	)
	tests := []struct {
		name string
		kind string
		// kernel, runtime and shared are the lines of the three fragments, in
		// the order the builder reads them. The control lines are added.
		kernel, runtime, shared string
		// want is the one warning, empty for none.
		want string
	}{
		{
			name: "nic no fragment names", kind: "nic",
			want: nicNeed + "no fragment of the runtime kernel names it\n" + nicReason +
				"\nfix: add CONFIG_R8169=m to " + runtime,
		},
		{
			name: "boot-critical no fragment names", kind: "boot-critical",
			want: bootNeed + "no fragment of the runtime kernel names it\n" + bootCriticalReason +
				"\nfix: add CONFIG_R8169=y to " + runtime,
		},
		{
			name: "nic at n", kind: "nic", runtime: "CONFIG_R8169=n\n",
			want: nicNeed + runtime + ` holds "CONFIG_R8169=n"` + "\n" + nicReason +
				"\nfix: change CONFIG_R8169 to =m in " + runtime,
		},
		{
			name: "boot-critical at n", kind: "boot-critical", runtime: "CONFIG_R8169=n\n",
			want: bootNeed + runtime + ` holds "CONFIG_R8169=n"` + "\n" + bootCriticalReason +
				"\nfix: change CONFIG_R8169 to =y in " + runtime,
		},
		{
			name: "nic unset after m", kind: "nic",
			kernel: "CONFIG_R8169=m\n", runtime: "# CONFIG_R8169 is not set\n",
			want: nicNeed + runtime + ` holds "# CONFIG_R8169 is not set"` + "\n" + nicReason +
				"\nfix: change CONFIG_R8169 to =m in " + runtime,
		},
		{
			name: "boot-critical unset after m", kind: "boot-critical",
			kernel: "CONFIG_R8169=m\n", runtime: "# CONFIG_R8169 is not set\n",
			want: bootNeed + runtime + ` holds "# CONFIG_R8169 is not set"` + "\n" + bootCriticalReason +
				"\nfix: change CONFIG_R8169 to =y in " + runtime,
		},
		{
			name: "nic at a string", kind: "nic", kernel: "CONFIG_R8169=\"on\"\n",
			want: nicNeed + kernel + ` holds "CONFIG_R8169=\"on\""` + "\n" + nicReason +
				"\nfix: change CONFIG_R8169 to =m in " + kernel,
		},
		{
			name: "nic an include sets to y", kind: "nic",
			runtime: "CONFIG_R8169=m\n", shared: "CONFIG_R8169=y\n",
			want: nicNeed + shared + ` holds "CONFIG_R8169=y"` + "\n" + nicReason +
				". Other kernels include " + shared + " too, so the change reaches each of them" +
				"\nfix: change CONFIG_R8169 to =m in " + shared,
		},
		{name: "nic in its form", kind: "nic", runtime: "CONFIG_R8169=m\n"},
		{name: "boot-critical in its form", kind: "boot-critical", runtime: "CONFIG_R8169=y\n"},
		{name: "nic an include puts in its form", kind: "nic", runtime: "CONFIG_R8169=y\n", shared: "CONFIG_R8169=m\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			enterDriverTree(t, tt.kernel, controlFragment+tt.runtime, tt.shared)
			writeDriverModel(t, "basalt-9", tt.kind)
			var wants []string
			if tt.want != "" {
				wants = append(wants, tt.want)
			}
			requireDriverWarnings(t, driverModelFacts(tt.kind), wants...)
		})
	}

	t.Run("two gaps of one model", func(t *testing.T) {
		enterDriverTree(t, "", "CONFIG_BLK_DEV_NVME=y\n", "")
		writeDriverModel(t, "basalt-9", "nic")
		requireDriverWarnings(t, driverModelFacts("nic"),
			nicNeed+"no fragment of the runtime kernel names it\n"+nicReason+"\nfix: add CONFIG_R8169=m to "+runtime,
			"Hardware model basalt-9 needs the driver CONFIG_IGC loadable (=m), and no fragment of the runtime kernel names it\n"+
				nicReason+"\nfix: add CONFIG_IGC=m to "+runtime)
	})

	t.Run("the doctor check reads every model", func(t *testing.T) {
		enterDriverTree(t, "", controlFragment, "")
		writeDriverModel(t, "basalt-9", "nic")
		writeDriverModel(t, "quartz-2", "boot-critical")
		requireDoctorWarnings(t,
			nicNeed+"no fragment of the runtime kernel names it\n"+nicReason+"\nfix: add CONFIG_R8169=m to "+runtime,
			"Hardware model quartz-2 needs the driver CONFIG_R8169 built in (=y), and no fragment of the runtime kernel names it\n"+
				bootCriticalReason+"\nfix: add CONFIG_R8169=y to "+runtime)
	})
}

// VALIDATES: spec-onie-1-runtime-fragment-reader AC-17, AC-28 -- a boot-critical
// driver at =m is reported as the wrong form, with =y as the fix in the
// fragment that set it, and at =y it is clean.
// PREVENTS: a disk driver that loads only after the disk is needed.
func TestModelReportsABootCriticalDriverBuiltAsAModule(t *testing.T) {
	facts := driverModelFacts("boot-critical")

	t.Run("m", func(t *testing.T) {
		enterDriverTree(t, "CONFIG_R8169=m\n", controlFragment, "")
		writeDriverModel(t, "basalt-9", "boot-critical")
		requireDriverWarnings(t, facts,
			`Hardware model basalt-9 needs the driver CONFIG_R8169 built in (=y), and deploy/kernel/runtime/kernel.config holds "CONFIG_R8169=m"`+
				"\n"+bootCriticalReason+"\nfix: change CONFIG_R8169 to =y in deploy/kernel/runtime/kernel.config")
	})

	t.Run("y", func(t *testing.T) {
		enterDriverTree(t, "CONFIG_R8169=y\n", controlFragment, "")
		writeDriverModel(t, "basalt-9", "boot-critical")
		requireDriverWarnings(t, facts)
	})
}

// VALIDATES: spec-onie-1-runtime-fragment-reader AC-19, AC-28 -- a nic driver at
// =y is reported as the wrong form, with =m as the fix in the fragment that set
// it, and at =m it is clean.
// PREVENTS: a driver of physical hardware that every guest then holds.
func TestModelReportsANICDriverBuiltIn(t *testing.T) {
	facts := driverModelFacts("nic")

	t.Run("y", func(t *testing.T) {
		enterDriverTree(t, "CONFIG_R8169=y\n", controlFragment, "")
		writeDriverModel(t, "basalt-9", "nic")
		requireDriverWarnings(t, facts,
			`Hardware model basalt-9 needs the driver CONFIG_R8169 loadable (=m), and deploy/kernel/runtime/kernel.config holds "CONFIG_R8169=y"`+
				"\n"+nicReason+"\nfix: change CONFIG_R8169 to =m in deploy/kernel/runtime/kernel.config")
	})

	t.Run("m", func(t *testing.T) {
		enterDriverTree(t, "CONFIG_R8169=m\n", controlFragment, "")
		writeDriverModel(t, "basalt-9", "nic")
		requireDriverWarnings(t, facts)
	})
}

// VALIDATES: spec-onie-1-runtime-fragment-reader AC-29 -- when the fragments
// cannot be resolved, both surfaces say that the drivers were not checked and
// which file is missing, name no driver as a gap, and keep what they already
// answer: the facts, the exit code and the report of a malformed file.
// PREVENTS: "not checked" that reads as "every driver is missing", or as
// "nothing is wrong".
func TestModelDriversNotChecked(t *testing.T) {
	tests := []struct {
		name string
		// remove is what the tree loses, and missing the file the error names.
		remove, missing string
	}{
		{"no runtime directory", runtimeKernelConfigDir, "deploy/kernel/runtime/kernel.config"},
		{"no runtime.require", filepath.Join(runtimeKernelConfigDir, "runtime.require"), "deploy/kernel/runtime/runtime.require"},
		{"include with no require", filepath.Join(kernelCommonDir, "shared.require"), "deploy/kernel/builder/common/shared.require"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			enterDriverTree(t, "", "", "")
			if err := os.RemoveAll(tt.remove); err != nil {
				t.Fatal(err)
			}
			writeDriverModel(t, "basalt-9", "nic")
			writeDriverModel(t, "quartz-2", "boot-critical")

			code, stdout, stderr := runModelCommand(t, "show", "basalt-9")
			if code != exitOK {
				t.Errorf("show exits %d, want %d", code, exitOK)
			}
			if facts := driverModelFacts("nic"); stdout != facts {
				t.Errorf("stdout is:\n%s\nwant:\n%s", stdout, facts)
			}
			if !strings.HasPrefix(stderr, "warning: The drivers of hardware model basalt-9 were not checked against the runtime kernel's fragments\n") {
				t.Errorf("stderr does not open with the warning:\n%s", stderr)
			}
			if count := strings.Count(stderr, "warning: "); count != 1 {
				t.Errorf("stderr holds %d warnings, want 1:\n%s", count, stderr)
			}
			requireModelError(t, stderr, "fix: ./bin/ze-host appliance model show basalt-9",
				tt.missing, "from the top of that tree", "Ze source tree", "restore the file")
			if strings.Contains(stderr, kernelSymbolPrefix) {
				t.Errorf("stderr names a driver nothing compared:\n%s", stderr)
			}

			writeModelFile(t, "agate-1", modelBody(archAMD64, `"paint": "red"`))
			diags := runModelDoctorCheck(t)
			if len(diags) != 2 {
				t.Fatalf("the doctor check answers %d findings, want the malformed file and one for all the drivers: %+v", len(diags), diags)
			}
			if !strings.Contains(diags[0].Message, "agate-1.model") {
				t.Errorf("the first finding is not the malformed file:\n%s", diags[0].Message)
			}
			unchecked := diags[1]
			if unchecked.Code != "doctor-appliance-model" {
				t.Errorf("code = %q, want doctor-appliance-model", unchecked.Code)
			}
			if unchecked.Severity != diagnostic.SeverityWarning {
				t.Errorf("severity = %q, want warning", unchecked.Severity)
			}
			if unchecked.Fix != "./bin/ze-host doctor" {
				t.Errorf("fix = %q, want ./bin/ze-host doctor", unchecked.Fix)
			}
			for _, want := range []string{"The drivers of the hardware models were not checked", tt.missing, "from the top of that tree"} {
				if !strings.Contains(unchecked.Message, want) {
					t.Errorf("the finding does not hold %q:\n%s", want, unchecked.Message)
				}
			}
			if strings.Contains(unchecked.Message, kernelSymbolPrefix) {
				t.Errorf("the finding names a driver nothing compared:\n%s", unchecked.Message)
			}
		})
	}
}

// VALIDATES: spec-onie-1-runtime-fragment-reader AC-30 -- with no fragment
// directory, generic and a model that states no driver say nothing about
// drivers, on either surface.
// PREVENTS: a warning on a host with nothing to compare.
func TestModelWithoutDriversReadsNoFragment(t *testing.T) {
	enterModelTree(t)
	writeModelFile(t, "quartz-2", modelBody(archARM64, ""))

	for _, name := range []string{genericModelName, "quartz-2"} {
		t.Run("show "+name, func(t *testing.T) {
			code, stdout, stderr := runModelCommand(t, "show", name)
			if code != exitOK {
				t.Errorf("show exits %d, want %d", code, exitOK)
			}
			if !strings.HasPrefix(stdout, "name:           "+name+"\n") {
				t.Errorf("stdout does not open with the name:\n%s", stdout)
			}
			if stderr != "" {
				t.Errorf("stderr is not empty:\n%s", stderr)
			}
		})
	}
	t.Run("doctor", func(t *testing.T) {
		requireDoctorWarnings(t)
	})

	// The silence above is a report with nothing to compare, and not one that
	// never runs: a driver in the same tree brings the warning.
	t.Run("a model with a driver warns", func(t *testing.T) {
		writeDriverModel(t, "basalt-9", "nic")
		if _, _, stderr := runModelCommand(t, "show", "basalt-9"); !strings.Contains(stderr, "were not checked") {
			t.Errorf("stderr does not say that the drivers were not checked:\n%s", stderr)
		}
		if diags := runModelDoctorCheck(t); len(diags) != 1 {
			t.Errorf("the doctor check answers %d findings, want 1: %+v", len(diags), diags)
		}
	})
}
