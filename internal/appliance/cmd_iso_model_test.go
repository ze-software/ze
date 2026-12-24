// Overview: cmd_iso.go -- the ISO reads the model of the appliance it is for

package appliance

import (
	"strings"
	"testing"
)

// VALIDATES: spec-onie-1-model-in-appliance-config AC-16 at iso -- every option
// that is a file path is absolute in the last line, and no other is changed.
// PREVENTS: a repair that names other files where it has to run.
func TestNamedModelWithoutDirectoryIsRefusedAtISO(t *testing.T) {
	requireAbsentDirectoryRefusals(t, []absentDirectoryCase{
		{[]string{"--dir", "apps", "iso", "lab"}, "--dir ROOT/apps iso lab"},
		{[]string{"--dir", "apps", "iso", "--kernel", "k/Image", "--initrd", "i.gz", "--output", "o.iso", "lab"},
			"--dir ROOT/apps iso --initrd ROOT/i.gz --kernel ROOT/k/Image --output ROOT/o.iso lab"},
		{[]string{"--dir", "apps", "iso", "--image", "ze-1.img", "--builder", "grub2-mkstandalone", "lab"},
			"--dir ROOT/apps iso --builder grub2-mkstandalone --image ze-1.img lab"},
		{[]string{"--dir", "apps", "iso", "--builder", "bin/grub", "lab"}, "--dir ROOT/apps iso --builder ROOT/bin/grub lab"},
	})
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-13 at iso -- with no
// --kernel, the ISO gets the kernel of the profile the model file states now.
// PREVENTS: an installer ISO that holds the qemu kernel for a box with another.
func TestISOUsesTheModelKernelProfile(t *testing.T) {
	enterModelBuildTree(t)
	cacheInstallerKernel(t, "qemu")
	hardware, testrig := cacheInstallerKernel(t, "hardware"), cacheInstallerKernel(t, modelTestProfile)
	path := ConfigPath(baseDir, "lab")
	writeConfigJSON(t, path, map[string]any{"model": "basalt-9", "kernel-profile": ""})
	prepareISO(t)

	for _, tt := range []struct{ profile, kernel string }{{"hardware", hardware}, {modelTestProfile, testrig}} {
		writeModelFile(t, "basalt-9", modelBody(archAMD64, `"kernel-profile": "`+tt.profile+`"`))
		if got := resolvedISOKernel(t); got != tt.kernel {
			t.Errorf("with %s in the model file the ISO gets %s, want %s", tt.profile, got, tt.kernel)
		}
	}
	writeConfigJSON(t, path, map[string]any{"model": "basalt-9", "kernel-profile": "hardware"})
	if got := resolvedISOKernel(t); got != hardware {
		t.Errorf("a stated profile puts %s into the ISO, want %s", got, hardware)
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-13 at iso -- with no kernel
// of the model's profile built, the refusal names the command that builds it for
// this appliance, in the base directory of the run.
// PREVENTS: a command that looks for the appliance in another directory.
func TestISONamesTheKernelCommandOfItsAppliance(t *testing.T) {
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(archAMD64, `"kernel-profile": "`+modelTestProfile+`"`))
	writeConfigJSON(t, ConfigPath(baseDir, "lab"), map[string]any{"model": "basalt-9", "kernel-profile": ""})
	prepareISO(t)

	code, _, stderr := runAppliance(t, "iso", "lab")
	if code != exitError {
		t.Errorf("iso = %d, want %d", code, exitError)
	}
	want := `installer kernel for profile "` + modelTestProfile + `" not found; run ./bin/ze-host appliance --dir ` + baseDir + " kernel lab or pass --kernel"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr does not hold %q:\n%s", want, stderr)
	}
}
