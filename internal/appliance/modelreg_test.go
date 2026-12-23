package appliance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	modelListFix = "fix: ./bin/ze-host appliance model list"

	// modelTestProfile is the one kernel profile of a test's tree.
	modelTestProfile = "testrig"
)

// enterModelTree makes an empty source tree the working directory: a model
// directory with no file, and an installer directory with one kernel profile.
func enterModelTree(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, dir := range []string{modelDir, kernelInstallerConfigDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeKernelProfileFile(t, kernelInstallerConfigDir, modelTestProfile, "CONFIG_EXT4_FS=y\n", "CONFIG_EXT4_FS\n")
}

func writeModelFile(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(modelDir, name+".model"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// modelBody is a well-formed model of arch with more, the text of further keys.
func modelBody(arch, more string) string {
	if more != "" {
		more = ", " + more
	}
	return `{"description": "Box used by this test", "arch": "` + arch + `"` + more + `}`
}

// scanModelBody scans a fresh tree whose one model file, basalt-9, holds body.
func scanModelBody(t *testing.T, body string) modelScan {
	t.Helper()
	enterModelTree(t)
	writeModelFile(t, "basalt-9", body)
	return scanModels()
}

func requireModel(t *testing.T, scan *modelScan, name string) *hardwareModel {
	t.Helper()
	for i := range scan.malformed {
		t.Errorf("%s was refused:\n%v", scan.malformed[i].name, scan.malformed[i].refusal)
	}
	model, found := scan.find(name)
	if !found {
		t.Fatalf("no model %s, the scan found %v", name, scan.names())
	}
	return model
}

// requireRefusal checks that the scan refused the file of name, once and as an
// operator error that names the file, holds each of says, and ends with the fix.
// key is the text that names the key, and is empty for a refusal with none.
func requireRefusal(t *testing.T, scan *modelScan, name, key string, says ...string) {
	t.Helper()
	requireRefusalRepair(t, scan, name, key, "Correct the file", says...)
}

// requireRefusalRepair is requireRefusal for a refusal whose repair is not to
// correct the model file.
func requireRefusalRepair(t *testing.T, scan *modelScan, name, key, repair string, says ...string) {
	t.Helper()
	if len(scan.malformed) != 1 {
		t.Fatalf("%d files were refused, want 1", len(scan.malformed))
	}
	if scan.malformed[0].name != name {
		t.Errorf("the refused model is %q, want %q", scan.malformed[0].name, name)
	}
	if _, found := scan.find(name); found {
		t.Errorf("the refused model %s is listed as well-formed", name)
	}
	text := scan.malformed[0].refusal.Error()
	for _, want := range append(says, `"`+modelDir+"/"+name+`.model"`, "Accepted: ", ". "+repair+", then list the models again") {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal does not hold %q:\n%s", want, text)
		}
	}
	problem, _, _ := strings.Cut(text, "\n")
	if key == "" {
		if strings.Contains(problem, "key ") {
			t.Errorf("the refusal names a key, and the file has none at fault:\n%s", text)
		}
	} else if !strings.HasSuffix(problem, ": key "+key) {
		t.Errorf("the first line does not end with the key %s:\n%s", key, text)
	}
	if !strings.HasSuffix(text, "\n"+modelListFix) {
		t.Errorf("the last line is not %q:\n%s", modelListFix, text)
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-9 -- each rule of the model file
// refuses the file that breaks it, naming the file, the key and the form.
// PREVENTS: a declaration that says two things, or a typo that is dropped with
// no word.
func TestModelFileRejectsUnknownKey(t *testing.T) {
	const (
		igc         = `{"symbol": "IGC", "kind": "nic"}`
		symbolForm  = "a Kconfig symbol without its CONFIG_ prefix"
		kindForm    = `the string "boot-critical" or "nic"`
		platform    = "<arch>-<machine>-r<revision>"
		topKeys     = "each of the keys description, arch, kernel-profile"
		driversForm = "a list of at least one object"
	)
	drivers := func(entries string) string { return modelBody(archAMD64, `"drivers": [`+entries+`]`) }

	tests := []struct {
		name string
		body string
		key  string
		says []string
	}{
		{"unknown key", modelBody(archAMD64, `"paint": "red"`), `"paint"`, []string{"not one of the format", topKeys}},
		{"unknown driver key", drivers(igc + `, {"symbol": "R8169", "kind": "nic", "slot": "1"}`), `"drivers", entry 2, key "slot"`, []string{"each of the keys symbol, kind"}},
		{"key stated twice", modelBody(archAMD64, `"arch": "amd64"`), `"arch"`, []string{"stated twice", `"amd64" or "arm64"`}},
		{"key in another case", modelBody(archAMD64, `"Console": "ttyS0,115200"`), `"Console"`, []string{"letter case", `"console"`, topKeys}},
		{"null", modelBody(archAMD64, `"console": null`), `"console"`, []string{"null", "ttyS0,115200n8"}},
		{"driver key stated twice", drivers(`{"symbol": "IGC", "symbol": "IGB", "kind": "nic"}`), `"drivers", entry 1, key "symbol"`, []string{"stated twice", symbolForm}},
		{"driver key in another case", drivers(igc + `, {"Symbol": "R8169", "kind": "nic"}`), `"drivers", entry 2, key "Symbol"`, []string{"letter case", "each of the keys symbol, kind"}},
		{"null in a driver", drivers(`{"symbol": "IGC", "kind": null}`), `"drivers", entry 1, key "kind"`, []string{"null", kindForm}},
		{"no description", `{"arch": "amd64"}`, `"description"`, []string{"missing", "1 to 120 characters"}},
		{"no arch", `{"description": "Box"}`, `"arch"`, []string{"missing", `"amd64" or "arm64"`}},
		{"driver without kind", drivers(igc + `, {"symbol": "R8169"}`), `"drivers", entry 2, key "kind"`, []string{"missing", kindForm}},
		{"driver without symbol", drivers(`{"kind": "nic"}`), `"drivers", entry 1, key "symbol"`, []string{"missing", symbolForm}},
		{"arch of another spelling", modelBody("x86_64", ""), `"arch"`, []string{`"x86_64"`, `"amd64" or "arm64"`}},
		{"empty arch", modelBody("", ""), `"arch"`, []string{`""`, `"amd64" or "arm64"`}},
		{"control character", `{"description": "Box\u0007", "arch": "amd64"}`, `"description"`, []string{"control character"}},
		{"right-to-left override", `{"description": "Box\u202e", "arch": "amd64"}`, `"description"`, []string{`control character '\u202e'`}},
		{"zero width space", `{"description": "Box\u200b", "arch": "amd64"}`, `"description"`, []string{`control character '\u200b'`}},
		{"line separator", `{"description": "Box\u2028", "arch": "amd64"}`, `"description"`, []string{`control character '\u2028'`}},
		{"paragraph separator", `{"description": "Box\u2029", "arch": "amd64"}`, `"description"`, []string{`control character '\u2029'`}},
		{"half of a surrogate pair", `{"description": "Box\ud83d", "arch": "amd64"}`, `"description"`, []string{"U+FFFD", `broken \u escape`}},
		{"number for a string", `{"description": 3, "arch": "amd64"}`, `"description"`, []string{"wrong JSON type", "a string of 1 to 120"}},
		{"string for a list", modelBody(archAMD64, `"firmware": "bios"`), `"firmware"`, []string{"wrong JSON type", "a list"}},
		{"number in a list", modelBody(archAMD64, `"onie-platforms": [3]`), `"onie-platforms"`, []string{"wrong JSON type", platform}},
		{"number in a driver", drivers(`{"symbol": 3, "kind": "nic"}`), `"drivers", entry 1, key "symbol"`, []string{"wrong JSON type", symbolForm}},
		{"driver that is no object", drivers(igc + `, "R8169"`), `"drivers", entry 2`, []string{"not a JSON object"}},
		{"empty drivers", drivers(""), `"drivers"`, []string{"empty", driversForm}},
		{"empty firmware", modelBody(archAMD64, `"firmware": []`), `"firmware"`, []string{"empty", "a list of at least one"}},
		{"empty platforms", modelBody(archAMD64, `"onie-platforms": []`), `"onie-platforms"`, []string{"empty", platform}},
		{"null in firmware", modelBody(archAMD64, `"firmware": ["bios", null]`), `"firmware"`, []string{"The list holds null, as its entry 2", "a list of at least one"}},
		{"null in platforms", modelBody(archAMD64, `"onie-platforms": [null]`), `"onie-platforms"`, []string{"The list holds null, as its entry 1", platform}},
		{"null in drivers", drivers(igc + `, null`), `"drivers"`, []string{"The list holds null, as its entry 2", driversForm}},
		{"symbol twice", drivers(igc + `, {"symbol": "IGC", "kind": "boot-critical"}`), `"drivers", entry 2, key "symbol"`, []string{"earlier entry", `"IGC"`, symbolForm}},
		{"mode twice", modelBody(archAMD64, `"firmware": ["bios", "bios"]`), `"firmware"`, []string{`"bios" twice`, "none twice"}},
		{"platform twice", modelBody(archAMD64, `"onie-platforms": ["x86_64-acme_b9-r0", "x86_64-acme_b9-r0"]`), `"onie-platforms"`, []string{`"x86_64-acme_b9-r0" twice`, platform}},
		{"symbol with its prefix", drivers(`{"symbol": "CONFIG_IGC", "kind": "nic"}`), `"drivers", entry 1, key "symbol"`, []string{`"CONFIG_IGC"`, symbolForm}},
		{"lowercase symbol", drivers(`{"symbol": "igc", "kind": "nic"}`), `"drivers", entry 1, key "symbol"`, []string{`"igc"`, symbolForm}},
		{"unknown kind", drivers(`{"symbol": "IGC", "kind": "module"}`), `"drivers", entry 1, key "kind"`, []string{`"module"`, kindForm}},
		{"uppercase mode", modelBody(archAMD64, `"firmware": ["UEFI"]`), `"firmware"`, []string{`"UEFI"`, `"bios", "uefi" and "u-boot"`}},
		{"platform without a revision", modelBody(archAMD64, `"onie-platforms": ["x86_64-acme_b9"]`), `"onie-platforms"`, []string{`"x86_64-acme_b9"`, platform}},
		{"platform revision not a number", modelBody(archAMD64, `"onie-platforms": ["x86_64-acme_b9-rA"]`), `"onie-platforms"`, []string{`"x86_64-acme_b9-rA"`, platform}},
		{"platform without a machine", modelBody(archAMD64, `"onie-platforms": ["x86_64-r0"]`), `"onie-platforms"`, []string{`"x86_64-r0"`, platform}},
		{"platform with a space", modelBody(archAMD64, `"onie-platforms": ["x86_64-acme b9-r0"]`), `"onie-platforms"`, []string{`"x86_64-acme b9-r0"`, platform}},
		{"unknown kernel profile", modelBody(archAMD64, `"kernel-profile": "absent"`), `"kernel-profile"`, []string{`"absent"`, "deploy/kernel/installer"}},
		{"vpp platform form", modelBody(archARM64, `"vpp-platform": "Octeon_10"`), `"vpp-platform"`, []string{`"Octeon_10"`, "1 to 32"}},
		{"vpp platform with a space", modelBody(archARM64, `"vpp-platform": "octeon 10"`), `"vpp-platform"`, []string{`"octeon 10"`, "1 to 32"}},
		{"dtb with a path", modelBody(archARM64, `"firmware": ["u-boot"], "dtb": "../foo.dtb"`), `"dtb"`, []string{`"../foo.dtb"`, "<name>.dtb"}},
		{"dtb with another suffix", modelBody(archARM64, `"firmware": ["u-boot"], "dtb": "foo.bin"`), `"dtb"`, []string{`"foo.bin"`, "<name>.dtb"}},
		{"bios version with a space", modelBody(archAMD64, `"bios-version": "3.21 beta"`), `"bios-version"`, []string{`"3.21 beta"`, "1 to 64"}},
		{"text after the object", modelBody(archAMD64, "") + "{}", "", []string{"after its JSON object", "one JSON object"}},
		{"empty file", "", "", []string{"The file is empty", "does not hold a JSON object", "one JSON object"}},
		{"white space alone", " \n", "", []string{"The file is empty", "does not hold a JSON object", "one JSON object"}},
		{"not JSON", "description = Box", "", []string{"does not hold a JSON object", "one JSON object"}},
		{"cut short", `{"description": "Box"`, "", []string{"The file ends too early", "does not hold a JSON object", "one JSON object"}},
		{"cut after the brace", `{`, "", []string{"The file ends too early", "does not hold a JSON object", "one JSON object"}},
		{"cut after a comma", `{"description": "Box",`, "", []string{"The file ends too early", "does not hold a JSON object", "one JSON object"}},
		{"cut inside a value", `{"description": "Bo`, "", []string{"The file ends too early", "does not hold a JSON object", "one JSON object"}},
		{"list", "[" + modelBody(archAMD64, "") + "]", "", []string{"does not hold a JSON object", "one JSON object"}},
		{"not UTF-8", "{\"description\": \"Box\xff\", \"arch\": \"amd64\"}", "", []string{"not UTF-8", "one JSON object"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scan := scanModelBody(t, tt.body)
			requireRefusal(t, &scan, "basalt-9", tt.key, tt.says...)
		})
	}

	t.Run("file size", func(t *testing.T) {
		more := `"firmware": ["u-boot"], "dtb": "board.dtb", "vpp-platform": "octeon10"`
		body := modelBody(archARM64, more)
		atBound := body + strings.Repeat(" ", 16384-len(body))

		scan := scanModelBody(t, atBound)
		model := requireModel(t, &scan, "basalt-9")
		if model.dtb != "board.dtb" {
			t.Errorf("dtb is %q, want board.dtb", model.dtb)
		}
		if model.vppPlatform != "octeon10" {
			t.Errorf("vpp-platform is %q, want octeon10", model.vppPlatform)
		}
		if !slices.Equal(model.firmware, []firmwareMode{firmwareUBoot}) {
			t.Errorf("firmware is %v, want u-boot alone", model.firmware)
		}

		scan = scanModelBody(t, atBound+" ")
		requireRefusal(t, &scan, "basalt-9", "", "too large", "at most 16384 bytes")
	})

	t.Run("no read permission", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads a file of mode 000, so the permission case cannot be played")
		}
		enterModelTree(t)
		writeModelFile(t, "basalt-9", modelBody(archAMD64, ""))
		if err := os.Chmod(modelDir+"/basalt-9.model", 0); err != nil {
			t.Fatal(err)
		}
		scan := scanModels()
		requireRefusal(t, &scan, "basalt-9", "", "cannot be read", "permission denied")
	})

	t.Run("directory", func(t *testing.T) {
		enterModelTree(t)
		if err := os.Mkdir(modelDir+"/x.model", 0o755); err != nil {
			t.Fatal(err)
		}
		scan := scanModels()
		requireRefusal(t, &scan, "x", "", "not a regular file")
	})

	t.Run("symbolic link to a well-formed file", func(t *testing.T) {
		enterModelTree(t)
		if err := os.WriteFile("elsewhere.json", []byte(modelBody(archAMD64, "")), 0o644); err != nil {
			t.Fatal(err)
		}
		target, err := filepath.Abs("elsewhere.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, modelDir+"/y.model"); err != nil {
			t.Fatal(err)
		}
		scan := scanModels()
		requireRefusal(t, &scan, "y", "", "not a regular file", "symbolic link")
	})

	misnamed := []struct{ name, says string }{
		{"Bad_Name", "breaks the model name rule"},
		{genericModelName, "stands for having no hardware model"},
	}
	for _, tt := range misnamed {
		t.Run("file name "+tt.name, func(t *testing.T) {
			enterModelTree(t)
			writeModelFile(t, tt.name, modelBody(archAMD64, ""))
			scan := scanModels()
			requireRefusal(t, &scan, tt.name, "", tt.says)
		})
	}
}

// VALIDATES: spec-onie-1-hardware-model, "The model file" -- a file that breaks
// two rules reports the one of the earlier step.
// PREVENTS: an error that changes with the order of the keys in the file.
func TestModelFileReportsTheEarliestStep(t *testing.T) {
	tests := []struct {
		name string
		body string
		key  string
		says string
	}{
		{"spelling before unknown key", modelBody(archAMD64, `"paint": "red", "arch": "amd64"`), `"arch"`, "stated twice"},
		{"driver spelling before unknown key", modelBody(archAMD64, `"paint": "red", "drivers": [{"Symbol": "IGC", "kind": "nic"}]`), `"drivers", entry 1, key "Symbol"`, "letter case"},
		{"null before text after the object", modelBody(archAMD64, `"console": null`) + "x", `"console"`, "null"},
		{"text after the object before a form", modelBody("mips", "") + "x", "", "after its JSON object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scan := scanModelBody(t, tt.body)
			requireRefusal(t, &scan, "basalt-9", tt.key, tt.says)
		})
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-9 -- a refusal repeats at most the
// first 64 characters of the value it refuses.
// PREVENTS: a mistaken file that fills the terminal.
func TestModelRefusalCutsALongValue(t *testing.T) {
	scan := scanModelBody(t, modelBody(archAMD64, `"console": "`+strings.Repeat("a", 65)+`"`))
	requireRefusal(t, &scan, "basalt-9", `"console"`, `"`+strings.Repeat("a", 64)+`"...`)
}

// VALIDATES: spec-onie-1-hardware-model AC-9, the accepted side of "The model
// file" -- each form is accepted and read as what it states.
// PREVENTS: a rule that refuses a real box.
func TestModelFileAcceptsEachForm(t *testing.T) {
	t.Run("description and arch alone", func(t *testing.T) {
		scan := scanModelBody(t, modelBody(archARM64, ""))
		model := requireModel(t, &scan, "basalt-9")
		if model.description != "Box used by this test" {
			t.Errorf("description is %q", model.description)
		}
		if model.arch != archARM64 {
			t.Errorf("arch is %q, want arm64", model.arch)
		}
		if model.console != (serialConsole{}) {
			t.Errorf("a file with no console states %+v", model.console)
		}
	})

	t.Run("description of spaces alone", func(t *testing.T) {
		scan := scanModelBody(t, `{"description": "   ", "arch": "amd64"}`)
		if model := requireModel(t, &scan, "basalt-9"); model.description != "   " {
			t.Errorf("description is %q, want three spaces", model.description)
		}
	})

	firmware := []struct {
		list string
		want []firmwareMode
	}{
		{`["bios"]`, []firmwareMode{firmwareBIOS}},
		{`["uefi"]`, []firmwareMode{firmwareUEFI}},
		{`["bios", "uefi"]`, []firmwareMode{firmwareBIOS, firmwareUEFI}},
	}
	for _, tt := range firmware {
		t.Run("firmware "+tt.list, func(t *testing.T) {
			scan := scanModelBody(t, modelBody(archAMD64, `"firmware": `+tt.list))
			if model := requireModel(t, &scan, "basalt-9"); !slices.Equal(model.firmware, tt.want) {
				t.Errorf("firmware is %v, want %v", model.firmware, tt.want)
			}
		})
	}

	t.Run("drivers", func(t *testing.T) {
		scan := scanModelBody(t, modelBody(archAMD64,
			`"drivers": [{"symbol": "BLK_DEV_NVME", "kind": "boot-critical"}, {"symbol": "8139TOO", "kind": "nic"}]`))
		want := []modelDriver{{"BLK_DEV_NVME", driverBootCritical}, {"8139TOO", driverNIC}}
		if model := requireModel(t, &scan, "basalt-9"); !slices.Equal(model.drivers, want) {
			t.Errorf("drivers are %v, want %v", model.drivers, want)
		}
	})

	t.Run("platform strings", func(t *testing.T) {
		want := []string{"x86_64-acme_b9_c1-r0", "x86_64-acme-b9-r12"}
		scan := scanModelBody(t, modelBody(archAMD64, `"onie-platforms": ["`+strings.Join(want, `", "`)+`"]`))
		if model := requireModel(t, &scan, "basalt-9"); !slices.Equal(model.oniePlatforms, want) {
			t.Errorf("platform strings are %v, want %v", model.oniePlatforms, want)
		}
	})

	t.Run("registered kernel profile", func(t *testing.T) {
		scan := scanModelBody(t, modelBody(archAMD64, `"kernel-profile": "`+modelTestProfile+`"`))
		if model := requireModel(t, &scan, "basalt-9"); model.kernelProfile != modelTestProfile {
			t.Errorf("kernel profile is %q, want %q", model.kernelProfile, modelTestProfile)
		}
	})

	t.Run("white space after the object", func(t *testing.T) {
		scan := scanModelBody(t, modelBody(archAMD64, "")+" \t\r\n\n")
		requireModel(t, &scan, "basalt-9")
	})

	t.Run("another suffix is ignored", func(t *testing.T) {
		scan := scanModelBody(t, modelBody(archAMD64, ""))
		if err := os.WriteFile(modelDir+"/README.md", []byte("not a model"), 0o644); err != nil {
			t.Fatal(err)
		}
		scan = scanModels()
		requireModel(t, &scan, "basalt-9")
		if len(scan.models) != 1 {
			t.Errorf("the scan found %v, want basalt-9 alone", scan.names())
		}
	})
}

// VALIDATES: spec-onie-1-hardware-model AC-9 -- a model name follows the name
// rule of the kernel profiles.
// PREVENTS: a file name the commands and the builder could not take as a name.
func TestModelNameRule(t *testing.T) {
	for _, name := range []string{"a", "9", "basalt-9", "9-basalt"} {
		t.Run("accepts "+name, func(t *testing.T) {
			enterModelTree(t)
			writeModelFile(t, name, modelBody(archAMD64, ""))
			scan := scanModels()
			requireModel(t, &scan, name)
		})
	}
	for _, name := range []string{"", "-basalt", "Basalt", "basalt_9", "basalt.9", "basalt 9"} {
		t.Run("refuses "+name, func(t *testing.T) {
			enterModelTree(t)
			writeModelFile(t, name, modelBody(archAMD64, ""))
			scan := scanModels()
			requireRefusal(t, &scan, name, "", "model name rule", "lowercase letters, digits and hyphens")
		})
	}
}

// VALIDATES: spec-onie-1-hardware-model -- the scan sorts models by name.
// PREVENTS: the order of the file names, whose suffix puts a-b before a.
func TestModelScanSortsByName(t *testing.T) {
	enterModelTree(t)
	for _, name := range []string{"basalt-9", "basalt", "agate"} {
		writeModelFile(t, name, modelBody(archAMD64, ""))
	}
	for _, name := range []string{"quartz-2", "quartz"} {
		writeModelFile(t, name, "")
	}
	scan := scanModels()
	if want := []string{genericModelName, "agate", "basalt", "basalt-9"}; !slices.Equal(scan.names(), want) {
		t.Errorf("the names are %v, want %v", scan.names(), want)
	}
	refused := make([]string, 0, len(scan.malformed))
	for i := range scan.malformed {
		refused = append(refused, scan.malformed[i].name)
	}
	if want := []string{"quartz", "quartz-2"}; !slices.Equal(refused, want) {
		t.Errorf("the refused names are %v, want %v", refused, want)
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-24 -- a model's console is a serial
// port of its architecture, one comma and the options, in one spelling.
// PREVENTS: a value the kernel or the packer reads as another port, another
// setting or an instruction.
func TestModelConsolePattern(t *testing.T) {
	both := []string{archAMD64, archARM64}
	arm64Only := []string{archARM64}

	accepted := []struct {
		value  string
		arches []string
		device consoleDevice
		port   uint8
		speed  uint32
		parity consoleParity
		bits   uint8
	}{
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-1 positive -- ttyS0,115200, a device, one comma and options, is accepted.
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-2 positive -- ttyS0,115200 is read as serial port 0, and ttyS7,57600 below as serial port 7.
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-4 positive -- ttyS0,115200, which leaves the parity and the bits out, is read as no parity and 8 bits.
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-5 positive -- a speed of 115200 is accepted.
		{"ttyS0,115200", both, consoleTTYS, 0, 115200, consoleParityNone, 8},
		{"ttyS0,115200n8", both, consoleTTYS, 0, 115200, consoleParityNone, 8},
		{"ttyS1,9600", both, consoleTTYS, 1, 9600, consoleParityNone, 8},
		{"ttyS0,19200", both, consoleTTYS, 0, 19200, consoleParityNone, 8},
		{"ttyS7,57600", both, consoleTTYS, 7, 57600, consoleParityNone, 8},
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-3 positive -- 38400e7 is read as speed 38400, even parity and 7 bits, and 19200o8 below as speed 19200, odd parity and 8 bits.
		{"ttyS0,38400e7", both, consoleTTYS, 0, 38400, consoleParityEven, 7},
		{"ttyS0,19200o8", both, consoleTTYS, 0, 19200, consoleParityOdd, 8},
		{"ttyS0,115200n7", both, consoleTTYS, 0, 115200, consoleParityNone, 7},
		{"ttyS0,115200e8", both, consoleTTYS, 0, 115200, consoleParityEven, 8},
		{"ttyS0,115200o7", both, consoleTTYS, 0, 115200, consoleParityOdd, 7},
		{"ttyAMA0,115200", arm64Only, consoleTTYAMA, 0, 115200, consoleParityNone, 8},
		{"ttyAMA0,115200n8", arm64Only, consoleTTYAMA, 0, 115200, consoleParityNone, 8},
		{"ttyAMA0,38400e7", arm64Only, consoleTTYAMA, 0, 38400, consoleParityEven, 7},
		{"ttyAMA13,115200", arm64Only, consoleTTYAMA, 13, 115200, consoleParityNone, 8},
	}
	for _, tt := range accepted {
		for _, arch := range tt.arches {
			t.Run("accepts "+tt.value+" on "+arch, func(t *testing.T) {
				scan := scanModelBody(t, modelBody(arch, `"console": "`+tt.value+`"`))
				want := serialConsole{text: tt.value, device: tt.device, port: tt.port, speed: tt.speed, parity: tt.parity, bits: tt.bits}
				if model := requireModel(t, &scan, "basalt-9"); model.console != want {
					t.Errorf("console is %+v, want %+v", model.console, want)
				}
			})
		}
	}

	amd64Only := []string{archAMD64}
	refused := []struct {
		value  string
		arches []string
	}{
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-1 negative -- ttyS0, a device with no comma and no options, is refused, and so is ttyS0,115200,n8 below, with a second comma.
		{"ttyS0", both},
		{"ttyS0,", both},
		{"ttyS01,115200", both},
		{"ttyS8,115200", both},
		{"ttyS100,115200", both},
		{"ttyS,115200", both},
		{"ttyAMA14,115200", arm64Only},
		{"ttyAMA01,115200", arm64Only},
		{"ttyAMA,115200", arm64Only},
		{"ttyAMA0", arm64Only},
		{"ttyS0,4800", both},
		{"ttyS0,76800", both},
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-5 negative -- a speed of 230400 is refused.
		{"ttyS0,230400", both},
		{"ttyS0,0115200", both},
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-3 negative -- the upper-case parity of ttyS0,115200N8 is refused, and so is that of ttyS0,115200E7 below.
		{"ttyS0,115200N8", both},
		{"ttyS0,115200E7", both},
		{"ttyS0,115200n", both},
		{"ttyS0,115200n6", both},
		{"ttyS0,115200n8r", both},
		{"ttyS0,115200n8x", both},
		{"ttyS0,115200,n8", both},
		{"ttyS0, 115200", both},
		{"ttyAMA0,115200", amd64Only},
		// RFC requirement: LINUX-SERIAL-CONSOLE-x-2 negative -- ttyUSB0,115200, a USB serial device, is refused, and so is tty0,115200 below, a virtual console.
		{"ttyUSB0,115200", both},
		{"tty0,115200", both},
		{"tty0", both},
		{"disabled", both},
		{"off", both},
		{"UART0", both},
		{"", both},
	}
	for _, tt := range refused {
		for _, arch := range tt.arches {
			t.Run("refuses "+tt.value+" on "+arch, func(t *testing.T) {
				scan := scanModelBody(t, modelBody(arch, `"console": "`+tt.value+`"`))
				requireRefusal(t, &scan, "basalt-9", `"console"`, `"`+tt.value+`"`,
					"ttyS0 to ttyS7", "one comma", "9600, 19200, 38400, 57600 or 115200", "n8, n7, e8, e7, o8 and o7")
			})
		}
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-9 -- one malformed file gives one
// error, and the well-formed model beside it still resolves.
// PREVENTS: a bad file that takes every other model with it.
func TestMalformedModelDoesNotHideTheOthers(t *testing.T) {
	good := modelBody(archAMD64, "")
	tests := []struct {
		name string
		body string
		key  string
		says string
	}{
		{"unknown key", modelBody(archAMD64, `"paint": "red"`), `"paint"`, "each of the keys"},
		{"key stated twice", modelBody(archAMD64, `"arch": "amd64"`), `"arch"`, `"amd64" or "arm64"`},
		{"text after the object", good + "x", "", "one JSON object"},
		{"bad console", modelBody(archAMD64, `"console": "ttyS0"`), `"console"`, "one comma"},
		{"unknown kernel profile", modelBody(archAMD64, `"kernel-profile": "absent"`), `"kernel-profile"`, "names an installer kernel profile"},
		{"too large", good + strings.Repeat(" ", 16385-len(good)), "", "at most 16384 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			enterModelTree(t)
			writeModelFile(t, "basalt-9", tt.body)
			writeModelFile(t, "quartz-2", good)
			scan := scanModels()
			requireRefusal(t, &scan, "basalt-9", tt.key, tt.says)
			if _, found := scan.find("quartz-2"); !found {
				t.Error("the well-formed quartz-2 does not resolve")
			}
			if want := []string{genericModelName, "quartz-2"}; !slices.Equal(scan.names(), want) {
				t.Errorf("the names are %v, want %v", scan.names(), want)
			}
		})
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-9 -- each length bound holds at its
// first and its last valid value, and one past each.
// PREVENTS: a bound that is one off, or that counts bytes for characters.
func TestModelFieldLengths(t *testing.T) {
	description := func(value string) string { return `{"description": "` + value + `", "arch": "amd64"}` }
	dtb := func(value string) string {
		return modelBody(archARM64, `"firmware": ["u-boot"], "dtb": "`+value+`"`)
	}
	biosVersion := func(value string) string { return modelBody(archAMD64, `"bios-version": "`+value+`"`) }
	vppPlatform := func(value string) string { return modelBody(archAMD64, `"vpp-platform": "`+value+`"`) }

	tests := []struct {
		name    string
		body    string
		key     string
		refused bool
	}{
		{"description 0", description(""), "description", true},
		{"description 1", description("B"), "description", false},
		{"description 120", description(strings.Repeat("B", 120)), "description", false},
		{"description 120 of two bytes each", description(strings.Repeat("\u00e9", 120)), "description", false},
		{"description 121", description(strings.Repeat("B", 121)), "description", true},
		{"dtb 4", dtb(".dtb"), "dtb", true},
		{"dtb 5", dtb("a.dtb"), "dtb", false},
		{"dtb 128", dtb(strings.Repeat("a", 124) + ".dtb"), "dtb", false},
		{"dtb 129", dtb(strings.Repeat("a", 125) + ".dtb"), "dtb", true},
		{"bios-version 0", biosVersion(""), "bios-version", true},
		{"bios-version 1", biosVersion("3"), "bios-version", false},
		{"bios-version 64", biosVersion(strings.Repeat("3", 64)), "bios-version", false},
		{"bios-version 65", biosVersion(strings.Repeat("3", 65)), "bios-version", true},
		{"vpp-platform 0", vppPlatform(""), "vpp-platform", true},
		{"vpp-platform 1", vppPlatform("o"), "vpp-platform", false},
		{"vpp-platform 32", vppPlatform(strings.Repeat("o", 32)), "vpp-platform", false},
		{"vpp-platform 33", vppPlatform(strings.Repeat("o", 33)), "vpp-platform", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scan := scanModelBody(t, tt.body)
			if tt.refused {
				requireRefusal(t, &scan, "basalt-9", `"`+tt.key+`"`)
				return
			}
			requireModel(t, &scan, "basalt-9")
		})
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-27 -- keys that contradict each other
// are refused, after every form and in the order firmware, dtb, onie-platforms,
// console.
// PREVENTS: a model of a box that cannot exist.
func TestModelKeysAgree(t *testing.T) {
	refused := []struct {
		name string
		body string
		key  string
		says string
	}{
		{"u-boot on amd64", modelBody(archAMD64, `"firmware": ["u-boot"]`), `"firmware"`, "needs arch arm64"},
		{"dtb with uefi alone", modelBody(archARM64, `"firmware": ["uefi"], "dtb": "board.dtb"`), `"dtb"`, "needs u-boot in firmware"},
		{"dtb with no firmware", modelBody(archARM64, `"dtb": "board.dtb"`), `"dtb"`, "needs u-boot in firmware"},
		{"platform string on arm64", modelBody(archARM64, `"onie-platforms": ["x86_64-acme_b9-r0"]`), `"onie-platforms"`, "needs arch amd64"},
		{"arm64 platform string on amd64", modelBody(archAMD64, `"onie-platforms": ["x86_64-acme_b9-r0", "arm64-acme_b9-r0"]`), `"onie-platforms"`, "start with x86_64-"},
		{"PL011 console on amd64", modelBody(archAMD64, `"console": "ttyAMA0,115200"`), `"console"`, "needs arch arm64"},
		{"form before agreement", modelBody(archAMD64, `"firmware": ["u-boot"], "vpp-platform": "Octeon_10"`), `"vpp-platform"`, `"Octeon_10"`},
		{"firmware before dtb", modelBody(archAMD64, `"dtb": "board.dtb", "firmware": ["u-boot"], "onie-platforms": ["arm64-acme_b9-r0"]`), `"firmware"`, "needs arch arm64"},
		{"dtb before onie-platforms", modelBody(archAMD64, `"onie-platforms": ["arm64-acme_b9-r0"], "dtb": "board.dtb"`), `"dtb"`, "needs u-boot in firmware"},
		{"onie-platforms before console", modelBody(archAMD64, `"console": "ttyAMA0,115200", "onie-platforms": ["arm64-acme_b9-r0"]`), `"onie-platforms"`, "start with x86_64-"},
	}
	for _, tt := range refused {
		t.Run("refuses "+tt.name, func(t *testing.T) {
			scan := scanModelBody(t, tt.body)
			requireRefusal(t, &scan, "basalt-9", tt.key, tt.says)
		})
	}

	accepted := []struct {
		name string
		body string
	}{
		{"u-boot with no dtb", modelBody(archARM64, `"firmware": ["u-boot"]`)},
		{"uefi, u-boot and a dtb", modelBody(archARM64, `"firmware": ["uefi", "u-boot"], "dtb": "board.dtb"`)},
		{"platform string on amd64", modelBody(archAMD64, `"onie-platforms": ["x86_64-acme_b9-r0"]`)},
		{"bios on amd64", modelBody(archAMD64, `"firmware": ["bios"]`)},
		{"bios on arm64", modelBody(archARM64, `"firmware": ["bios"]`)},
		{"vpp-platform on amd64", modelBody(archAMD64, `"vpp-platform": "octeon10"`)},
		{"vpp-platform on arm64", modelBody(archARM64, `"vpp-platform": "octeon10"`)},
	}
	for _, tt := range accepted {
		t.Run("accepts "+tt.name, func(t *testing.T) {
			scan := scanModelBody(t, tt.body)
			requireModel(t, &scan, "basalt-9")
		})
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-26 -- a directory that exists and
// cannot be read is an error that names it.
// PREVENTS: an unreadable directory that reads as one with no model.
//
// A regular file stands in the directory's place, because it fails the read for
// root too, where a permission bit does not.
func TestModelDirectoryUnreadable(t *testing.T) {
	t.Run("model directory", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if err := os.MkdirAll(filepath.Dir(modelDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(modelDir, nil, 0o644); err != nil {
			t.Fatal(err)
		}

		code, stdout, stderr := runModelCommand(t, "list")
		if code != exitError {
			t.Errorf("list exits %d, want %d", code, exitError)
		}
		if !strings.Contains(stdout, "\n"+genericModelName+" ") {
			t.Errorf("list prints no generic row:\n%s", stdout)
		}
		requireModelError(t, stderr, modelListFix, modelDir, "not a directory")

		code, stdout, stderr = runModelCommand(t, "show", "basalt-9")
		if code != exitError {
			t.Errorf("show basalt-9 exits %d, want %d", code, exitError)
		}
		if stdout != "" {
			t.Errorf("show basalt-9 prints a fact:\n%s", stdout)
		}
		requireModelError(t, stderr, modelListFix, modelDir, "not a directory")

		code, _, stderr = runModelCommand(t, "show", genericModelName)
		if code != exitOK {
			t.Errorf("show generic exits %d, want %d", code, exitOK)
		}
		if stderr != "" {
			t.Errorf("show generic reports an error:\n%s", stderr)
		}
	})

	t.Run("profile directory", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for _, dir := range []string{modelDir, filepath.Dir(kernelInstallerConfigDir)} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(kernelInstallerConfigDir, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		writeModelFile(t, "basalt-9", modelBody(archAMD64, `"kernel-profile": "`+modelTestProfile+`"`))
		writeModelFile(t, "quartz-2", modelBody(archARM64, ""))

		scan := scanModels()
		requireRefusalRepair(t, &scan, "basalt-9", `"kernel-profile"`,
			"Make "+kernelInstallerConfigDir+" a directory the builder can read",
			"scan kernel profile registry "+kernelInstallerConfigDir)
		if _, found := scan.find("quartz-2"); !found {
			t.Error("quartz-2 names no kernel profile and does not resolve")
		}
	})
}
