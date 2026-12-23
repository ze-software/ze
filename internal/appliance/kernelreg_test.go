package appliance

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// shippedKernelProfiles is the exact profile set deploy/kernel/installer/ ships.
// deploy/kernel/installer/PROFILES.md documents the FORM of a profile and names
// n100, which ships no files, so this list is the only manifest of the set.
// kernel.config is the base fragment and registeredKernelProfiles excludes it.
var shippedKernelProfiles = []string{"hardware", "hardware-kms", "qemu"}

func writeKernelProfileFile(t *testing.T, dir, name, config, require string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if require != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".require"), []byte(require), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileNameToken(t *testing.T) {
	// VALIDATES: AC-8 expects profile names "../x", empty, or with illegal chars to be rejected.
	// PREVENTS: path traversal through profile names used as filenames, URLs, environment values, or argv.
	tests := []struct {
		name    string
		profile string
		wantErr bool
	}{
		{name: "qemu", profile: "qemu"},
		{name: "hardware-kms", profile: "hardware-kms"},
		{name: "digit", profile: "7edge"},
		{name: "empty", profile: "", wantErr: true},
		{name: "uppercase", profile: "Hardware", wantErr: true},
		{name: "underscore", profile: "hardware_kms", wantErr: true},
		{name: "dot", profile: "hardware.kms", wantErr: true},
		{name: "slash", profile: "hardware/kms", wantErr: true},
		{name: "traversal", profile: "../x", wantErr: true},
		{name: "leading dash", profile: "-bad", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateKernelProfileName(tt.profile)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("validateKernelProfileName(%q) succeeded, want error", tt.profile)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateKernelProfileName(%q): %v", tt.profile, err)
			}
		})
	}
}

func TestResolveProfileFragments(t *testing.T) {
	// VALIDATES: AC-7 expects # ze-base: hardware to layer hardware before the selected profile.
	// PREVENTS: hardware-kms losing the hardware fragment or accepting nested base chains.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kernel.config"), []byte("CONFIG_BASE=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kernel.require"), []byte("CONFIG_BASE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeKernelProfileFile(t, dir, "hardware", "CONFIG_HW=y\n", "CONFIG_HW\n")
	writeKernelProfileFile(t, dir, "hardware-kms", "# ze-base: hardware\nCONFIG_KMS=y\n", "CONFIG_KMS\n")

	got, err := resolveKernelProfile(".", dir, "hardware-kms")
	if err != nil {
		t.Fatalf("resolveKernelProfile: %v", err)
	}
	wantFragments := []string{
		filepath.Join(dir, "kernel.config"),
		filepath.Join(dir, "hardware.config"),
		filepath.Join(dir, "hardware-kms.config"),
	}
	if !reflect.DeepEqual(got.Fragments, wantFragments) {
		t.Fatalf("fragments = %#v, want %#v", got.Fragments, wantFragments)
	}
	wantManifests := []string{
		filepath.Join(dir, "kernel.require"),
		filepath.Join(dir, "hardware.require"),
		filepath.Join(dir, "hardware-kms.require"),
	}
	if !reflect.DeepEqual(got.Manifests, wantManifests) {
		t.Fatalf("manifests = %#v, want %#v", got.Manifests, wantManifests)
	}

	writeKernelProfileFile(t, dir, "nested-base", "# ze-base: hardware-kms\nCONFIG_NESTED=y\n", "CONFIG_NESTED\n")
	_, err = resolveKernelProfile(".", dir, "nested-base")
	if err == nil || !strings.Contains(err.Error(), "only one level") {
		t.Fatalf("nested base error = %v, want only one level", err)
	}
}

func TestResolveSharedInclude(t *testing.T) {
	// VALIDATES: AC-3/AC-4/AC-5 expect `# ze-include: <name>` to pull a shared fragment
	// from the common dir exactly once, and resolution to FAIL when the shared fragment is
	// missing; a profile without the directive must not get it.
	// PREVENTS: the shared efi-console subset silently dropping out of a kernel.
	dir := t.TempDir()
	t.Chdir(dir)
	// srcDir and kernelCommonDir are both repo-relative in production; keep them
	// relative here so the resolved fragment paths are consistent.
	regAbs := filepath.Join(dir, "reg")
	commonAbs := filepath.Join(dir, kernelCommonDir)
	if err := os.MkdirAll(regAbs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(commonAbs, 0o755); err != nil {
		t.Fatal(err)
	}
	writeKernelProfileFile(t, regAbs, "kernel", "CONFIG_BASE=y\n", "CONFIG_BASE\n")
	writeKernelProfileFile(t, regAbs, "runtime", "# ze-include: efi-console\nCONFIG_RT=y\n", "CONFIG_RT\n")
	writeKernelProfileFile(t, regAbs, "qemu", "CONFIG_Q=y\n", "CONFIG_Q\n")
	writeKernelProfileFile(t, commonAbs, "efi-console", "CONFIG_SHARED=y\n", "# no required symbols\n")

	got, err := resolveKernelProfile(".", "reg", "runtime")
	if err != nil {
		t.Fatalf("resolveKernelProfile(runtime): %v", err)
	}
	incConfig := filepath.Join(kernelCommonDir, "efi-console.config")
	if got.Fragments[len(got.Fragments)-1] != incConfig {
		t.Fatalf("fragments = %#v, want %s appended last", got.Fragments, incConfig)
	}
	incRequire := filepath.Join(kernelCommonDir, "efi-console.require")
	if got.Manifests[len(got.Manifests)-1] != incRequire {
		t.Fatalf("manifests = %#v, want %s appended last", got.Manifests, incRequire)
	}

	// AC-5: a profile without the directive must NOT get the shared fragment.
	qemu, err := resolveKernelProfile(".", "reg", "qemu")
	if err != nil {
		t.Fatalf("resolveKernelProfile(qemu): %v", err)
	}
	for _, f := range qemu.Fragments {
		if strings.Contains(f, "efi-console") {
			t.Fatalf("qemu unexpectedly includes shared fragment: %#v", qemu.Fragments)
		}
	}

	// Deduplication: an include in both base and profile is added once.
	writeKernelProfileFile(t, regAbs, "kernel", "# ze-include: efi-console\nCONFIG_BASE=y\n", "CONFIG_BASE\n")
	dedup, err := resolveKernelProfile(".", "reg", "runtime")
	if err != nil {
		t.Fatalf("resolveKernelProfile(runtime) after dup include: %v", err)
	}
	count := 0
	for _, f := range dedup.Fragments {
		if f == incConfig {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("shared fragment appears %d times, want 1: %#v", count, dedup.Fragments)
	}

	// AC-4: deleting the shared fragment makes resolution FAIL at include-resolution.
	if err := os.Remove(incConfig); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveKernelProfile(".", "reg", "runtime"); err == nil {
		t.Fatal("expected resolution to fail when shared fragment is missing")
	}
}

func TestResolveNestedIncludeRejected(t *testing.T) {
	// VALIDATES: a shared fragment that itself declares # ze-include is rejected
	// loudly (one level only), instead of the nested include being silently ignored.
	dir := t.TempDir()
	t.Chdir(dir)
	regAbs := filepath.Join(dir, "reg")
	commonAbs := filepath.Join(dir, kernelCommonDir)
	if err := os.MkdirAll(regAbs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(commonAbs, 0o755); err != nil {
		t.Fatal(err)
	}
	writeKernelProfileFile(t, regAbs, "kernel", "CONFIG_BASE=y\n", "CONFIG_BASE\n")
	writeKernelProfileFile(t, regAbs, "runtime", "# ze-include: efi-console\nCONFIG_RT=y\n", "CONFIG_RT\n")
	// The shared fragment itself declares a (nested) include.
	writeKernelProfileFile(t, commonAbs, "efi-console", "# ze-include: more\nCONFIG_SHARED=y\n", "# none\n")
	writeKernelProfileFile(t, commonAbs, "more", "CONFIG_MORE=y\n", "# none\n")

	_, err := resolveKernelProfile(".", "reg", "runtime")
	if err == nil || !strings.Contains(err.Error(), "nested includes are not supported") {
		t.Fatalf("nested include error = %v, want 'nested includes are not supported'", err)
	}
}

func TestResolveProfileRequiresManifest(t *testing.T) {
	// VALIDATES: AC-4 expects a .config without matching .require to fail resolution.
	// PREVENTS: unverified custom profiles entering the kernel build path.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kernel.config"), []byte("CONFIG_BASE=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kernel.require"), []byte("CONFIG_BASE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "foo.config"), []byte("CONFIG_FOO=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := resolveKernelProfile(".", dir, "foo")
	if err == nil || !strings.Contains(err.Error(), "no require manifest") {
		t.Fatalf("resolveKernelProfile missing require error = %v, want no require manifest", err)
	}
}

// writeRuntimeFragmentTree writes, under a scratch root, every file the runtime
// kernel's resolution requires: kernel.config, which includes `shared`, and
// runtime.config, which has the base profile `boards`. The builder then reads
// kernel, boards, runtime, shared, in that order.
func writeRuntimeFragmentTree(t *testing.T, kernel, boards, runtime, shared string) string {
	t.Helper()
	root := t.TempDir()
	runtimeDir := filepath.Join(root, runtimeKernelConfigDir)
	commonDir := filepath.Join(root, kernelCommonDir)
	for _, dir := range []string{runtimeDir, commonDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const noSymbols = "# no required symbols\n"
	writeKernelProfileFile(t, runtimeDir, "kernel", "# ze-include: shared\n"+kernel, noSymbols)
	writeKernelProfileFile(t, runtimeDir, "boards", boards, noSymbols)
	writeKernelProfileFile(t, runtimeDir, runtimeKernelProfile, "# ze-base: boards\n"+runtime, noSymbols)
	writeKernelProfileFile(t, commonDir, "shared", shared, noSymbols)
	return root
}

func TestRuntimeKernelOptionsFollowTheBuilder(t *testing.T) {
	// VALIDATES: AC-22 expects one reader of the runtime fragments that answers, for each
	// option, the value of the last line that names it in the builder's order, and the
	// fragment that holds the line.
	// PREVENTS: a reader that disagrees with the build about an override, an unset line or
	// an include, and one that takes a loadable driver for a built-in one.
	root := writeRuntimeFragmentTree(t,
		"CONFIG_KERNEL_ONLY=y\n"+
			"CONFIG_KERNEL_THEN_BASE=y\n"+
			"CONFIG_THEN_UNSET=y\n"+
			"CONFIG_THEN_LOADABLE=y\n"+
			"CONFIG_THEN_NO=y\n"+
			"# CONFIG_THEN_BUILT_IN is not set\n"+
			"CONFIG_KERNEL_THEN_INCLUDE=m\n"+
			"CONFIG_TEXT=\"-ze\"\n"+
			"# CONFIG_PROSE of this board is not set\n"+
			"# CONFIG_COMMENTED=y\n"+
			"CONFIG_RETURN_ENDED=y\r\n"+
			"\t CONFIG_INDENTED=y\n",
		"CONFIG_KERNEL_THEN_BASE=m\n"+
			"CONFIG_BASE_THEN_RUNTIME=y\n"+
			"CONFIG_BASE_THEN_INCLUDE=m\n",
		"CONFIG_BASE_THEN_RUNTIME=m\n"+
			"# CONFIG_THEN_UNSET is not set\n"+
			"CONFIG_THEN_LOADABLE=m\n"+
			"CONFIG_THEN_NO=n\n"+
			"CONFIG_THEN_BUILT_IN=y\n"+
			"CONFIG_TWICE=y\nCONFIG_TWICE=m\n"+
			"# CONFIG_RUNTIME_THEN_INCLUDE is not set\n",
		"CONFIG_KERNEL_THEN_INCLUDE=y\n"+
			"CONFIG_BASE_THEN_INCLUDE=y\n"+
			"CONFIG_RUNTIME_THEN_INCLUDE=y\n")
	kernel := filepath.Join(root, runtimeKernelConfigDir, "kernel.config")
	boards := filepath.Join(root, runtimeKernelConfigDir, "boards.config")
	runtime := filepath.Join(root, runtimeKernelConfigDir, "runtime.config")
	shared := filepath.Join(root, kernelCommonDir, "shared.config")

	fragments, _, err := RuntimeKernelLayers(root)
	if err != nil {
		t.Fatalf("RuntimeKernelLayers: %v", err)
	}
	options, err := RuntimeKernelOptions(fragments)
	if err != nil {
		t.Fatalf("RuntimeKernelOptions: %v", err)
	}

	tests := []struct {
		name   string
		symbol string
		want   KernelOption
	}{
		{"built in", "CONFIG_KERNEL_ONLY", KernelOption{kernelOptionBuiltIn, "y", kernel}},
		{"base profile over kernel.config", "CONFIG_KERNEL_THEN_BASE", KernelOption{kernelOptionLoadable, "m", boards}},
		{"runtime.config over the base profile", "CONFIG_BASE_THEN_RUNTIME", KernelOption{kernelOptionLoadable, "m", runtime}},
		{"include over kernel.config", "CONFIG_KERNEL_THEN_INCLUDE", KernelOption{kernelOptionBuiltIn, "y", shared}},
		{"include over the base profile", "CONFIG_BASE_THEN_INCLUDE", KernelOption{kernelOptionBuiltIn, "y", shared}},
		{"include over an unset line of runtime.config", "CONFIG_RUNTIME_THEN_INCLUDE", KernelOption{kernelOptionBuiltIn, "y", shared}},
		{"later unset line", "CONFIG_THEN_UNSET", KernelOption{kernelOptionUnset, "", runtime}},
		{"later m over y", "CONFIG_THEN_LOADABLE", KernelOption{kernelOptionLoadable, "m", runtime}},
		{"later n over y", "CONFIG_THEN_NO", KernelOption{kernelOptionOther, "n", runtime}},
		{"later y over an unset line", "CONFIG_THEN_BUILT_IN", KernelOption{kernelOptionBuiltIn, "y", runtime}},
		{"second line of one file", "CONFIG_TWICE", KernelOption{kernelOptionLoadable, "m", runtime}},
		{"string", "CONFIG_TEXT", KernelOption{kernelOptionOther, `"-ze"`, kernel}},
		{"line ended by a carriage return", "CONFIG_RETURN_ENDED", KernelOption{kernelOptionBuiltIn, "y", kernel}},
		{"indented line", "CONFIG_INDENTED", KernelOption{kernelOptionBuiltIn, "y", kernel}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, named := options[tt.symbol]
			if !named {
				t.Fatalf("%s is absent from the answer, want %+v", tt.symbol, tt.want)
			}
			if got != tt.want {
				t.Fatalf("%s = %+v, want %+v", tt.symbol, got, tt.want)
			}
			if got.BuiltIn() != (tt.want.value == "y") {
				t.Fatalf("%s BuiltIn() = %v for the value %q", tt.symbol, got.BuiltIn(), tt.want.value)
			}
		})
	}

	t.Run("nothing else is answered", func(t *testing.T) {
		// The option no fragment names, the sentence that ends as an unset line
		// does and the commented-out assignment are each absent.
		if len(options) != len(tests) {
			t.Fatalf("%d options answered, want the %d the fragments name: %+v", len(options), len(tests), options)
		}
	})

	// A tree that lacks a file the build requires has no list to read: the
	// resolution refuses it by the file's name.
	for _, missing := range []string{
		filepath.Join(runtimeKernelConfigDir, "runtime.require"),
		filepath.Join(kernelCommonDir, "shared.require"),
	} {
		t.Run("no "+filepath.Base(missing), func(t *testing.T) {
			incomplete := writeRuntimeFragmentTree(t, "CONFIG_A=y\n", "CONFIG_B=y\n", "CONFIG_C=y\n", "CONFIG_D=y\n")
			path := filepath.Join(incomplete, missing)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			fragments, _, err := RuntimeKernelLayers(incomplete)
			if err == nil {
				t.Fatalf("RuntimeKernelLayers answered %v, want an error naming %s", fragments, path)
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("RuntimeKernelLayers error = %v, want it to name %s", err, path)
			}
		})
	}
}

func TestKernelFragmentReadFailureNamesTheFile(t *testing.T) {
	// VALIDATES: AC-22 expects a fragment that cannot be read to be refused by name, through
	// the read's own *fs.PathError, with no option answered.
	// PREVENTS: the options of the fragments read before it passing for the whole answer.
	dir := t.TempDir()
	present := filepath.Join(dir, "kernel.config")
	if err := os.WriteFile(present, []byte("CONFIG_A=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "runtime.config")

	options, err := RuntimeKernelOptions([]string{present, gone})
	if options != nil {
		t.Errorf("options = %+v, want none", options)
	}
	failed, ok := errors.AsType[*fs.PathError](err)
	if !ok {
		t.Fatalf("error = %v, want one that wraps an *fs.PathError", err)
	}
	if failed.Path != gone {
		t.Errorf("the error names %s, want %s", failed.Path, gone)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error = %v, want the cause of the failed read", err)
	}
}

func TestEnumerateRegistry(t *testing.T) {
	// VALIDATES: AC-10 expects profile discovery to scan .config+.require pairs instead of using old constants.
	// PREVENTS: iso --check and ze doctor missing newly added valid profiles.
	dir := t.TempDir()
	for _, name := range []string{"kernel", "qemu", "hardware", "custom"} {
		if err := os.WriteFile(filepath.Join(dir, name+".config"), []byte("CONFIG_X=y\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".require"), []byte("CONFIG_X\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "draft.config"), []byte("CONFIG_DRAFT=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := registeredKernelProfiles(dir)
	if err != nil {
		t.Fatalf("registeredKernelProfiles: %v", err)
	}
	want := []string{"custom", "hardware", "qemu"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("profiles = %#v, want %#v", got, want)
	}
}

func TestRegisteredKernelProfilesShippedSet(t *testing.T) {
	// VALIDATES: AC-2 and AC-3 expect deploy/kernel/installer/ to register the shipped profiles and nothing else.
	// PREVENTS: a test fixture left in the tracked source directory becoming a buildable kernel profile.
	t.Run("real directory", func(t *testing.T) {
		// A Go test runs with its package directory as the working directory.
		const srcDir = "../../deploy/kernel/installer"

		got, err := registeredKernelProfiles(srcDir)
		if err != nil {
			t.Fatalf("registeredKernelProfiles(%s): %v", srcDir, err)
		}
		shipped := make(map[string]bool, len(shippedKernelProfiles))
		for _, name := range shippedKernelProfiles {
			shipped[name] = true
		}
		registered := make(map[string]bool, len(got))
		for _, name := range got {
			registered[name] = true
			if shipped[name] {
				continue
			}
			t.Errorf("deploy/kernel/installer/ registers profile %q, which this repository does not ship.\n"+
				"Leaked test fixture: delete deploy/kernel/installer/%s.config and deploy/kernel/installer/%s.require, and make the test that wrote them build its profile in a scratch directory.\n"+
				"New shipped profile: add %q to shippedKernelProfiles in this file and document it in deploy/kernel/installer/PROFILES.md",
				name, name, name, name)
		}
		for _, name := range shippedKernelProfiles {
			if registered[name] {
				continue
			}
			t.Errorf("deploy/kernel/installer/ no longer registers the shipped profile %q.\n"+
				"Restore deploy/kernel/installer/%s.config and deploy/kernel/installer/%s.require, or drop %q from shippedKernelProfiles in this file and from deploy/kernel/installer/PROFILES.md",
				name, name, name, name)
		}
	})

	t.Run("stray pair is registered", func(t *testing.T) {
		// The discrimination proof for the case above. registeredKernelProfiles
		// registers every <name>.config plus <name>.require pair it finds, so a
		// fixture pair left in the real directory turns that case red.
		dir := t.TempDir()
		writeKernelProfileFile(t, dir, "kernel", "CONFIG_BASE=y\n", "CONFIG_BASE\n")
		for _, name := range shippedKernelProfiles {
			writeKernelProfileFile(t, dir, name, "CONFIG_X=y\n", "CONFIG_X\n")
		}
		writeKernelProfileFile(t, dir, "fixture", "CONFIG_FIXTURE=y\n", "CONFIG_FIXTURE\n")

		got, err := registeredKernelProfiles(dir)
		if err != nil {
			t.Fatalf("registeredKernelProfiles: %v", err)
		}
		want := append([]string{"fixture"}, shippedKernelProfiles...)
		slices.Sort(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("profiles = %#v, want %#v", got, want)
		}
	})
}
