package vendorpatch

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

const (
	gokrazyRuntimeRebootPatch           = "third_party/gokrazy/patches/reboot-ack.patch"
	gokrazyRuntimeSignedUpdatePatch     = "third_party/gokrazy/patches/signed-update.patch"
	gokrazyRuntimeRelativeUpdatePatch   = "third_party/gokrazy/patches/relative-partitions-update.patch"
	gokrazyInternalRelativeRootdevPatch = "third_party/gokrazy/patches/relative-partitions-rootdev.patch"
	gokrazyRuntimeModule                = "github.com/gokrazy/gokrazy"
	gokrazyInternalModule               = "github.com/gokrazy/internal"
)

func TestRuntimeSourceComparisonChecksTheWholeFileSet(t *testing.T) {
	for _, tc := range []struct {
		name          string
		local         map[string]string
		upstreamExtra map[string]string
		wantError     string
	}{
		{name: "same", local: map[string]string{"first.go": "first", "second.go": "second"}},
		{name: "dropped upstream file", local: map[string]string{"first.go": "first"}, wantError: "upstream file second.go is missing locally"},
		{name: "unexpected local file", local: map[string]string{"first.go": "first", "second.go": "second", "extra.go": "extra"}, wantError: "local file extra.go is absent upstream"},
		{name: "changed contents", local: map[string]string{"first.go": "changed", "second.go": "second"}, wantError: "file first.go differs from upstream"},
		{name: "omitted documentation trees", local: map[string]string{"first.go": "first", "second.go": "second"}, upstreamExtra: map[string]string{"docs/guide.html": "documentation", "website/config.toml": "website"}},
		{name: "dropped docs named source", local: map[string]string{"first.go": "first", "second.go": "second"}, upstreamExtra: map[string]string{"docs.go": "package gokrazy"}, wantError: "upstream file docs.go is missing locally"},
		{name: "dropped nested docs asset", local: map[string]string{"first.go": "first", "second.go": "second"}, upstreamExtra: map[string]string{"internal/assets/docs/asset.txt": "embedded asset"}, wantError: "upstream file internal/assets/docs/asset.txt is missing locally"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := t.TempDir()
			local := t.TempDir()
			for name, content := range map[string]string{"first.go": "first", "second.go": "second"} {
				if err := os.WriteFile(filepath.Join(upstream, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for name, content := range tc.upstreamExtra {
				path := filepath.Join(upstream, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for name, content := range tc.local {
				if err := os.WriteFile(filepath.Join(local, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := compareRuntimeSources(local, upstream)
			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("equal sources failed comparison: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("source comparison accepted %s", tc.name)
			}
			if err.Error() != tc.wantError {
				t.Fatalf("source comparison error = %v, want %s", err, tc.wantError)
			}
		})
	}
}

func TestGokrazyRuntimeRebootPatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, gokrazyRuntimeRebootPatch, "reapply third_party/gokrazy/patches/reboot-ack.patch to the pinned tracked runtime")
}

// assertRuntimePatchAppliedAfter verifies patchPath is applied beneath
// laterPaths in the tracked gokrazy runtime patch stack, reading every patch
// file with os.ReadFile so go test's cache tracks them.
func assertRuntimePatchAppliedAfter(t *testing.T, patchPath string, laterPaths []string, recovery string) {
	t.Helper()
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(patchPath)))
	if err != nil {
		t.Fatalf("cannot read the patch at %s: %v\nRecovery: %s", patchPath, err, recovery)
	}
	targets := patchTargets(string(body))
	if len(targets) == 0 {
		t.Fatalf("%s names no target file\nRecovery: %s", patchPath, recovery)
	}
	later := make([]stackedPatch, 0, len(laterPaths))
	for _, lp := range laterPaths {
		lbody, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(lp)))
		if err != nil {
			t.Fatalf("cannot read later patch %s: %v\nRecovery: %s", lp, err, recovery)
		}
		later = append(later, stackedPatch{path: lp, targets: patchTargets(string(lbody))})
	}
	assertPatchAppliedInStack(t, root, patchPath, gokrazyRuntimeModule, targets, later, recovery)
}

// VALIDATES: third_party/gokrazy/patches/signed-update.patch is applied to the pinned
// tracked gokrazy runtime source beneath relative-partitions-update.patch.
// PREVENTS: building appliance images without device-side signature
// verification and /divert refusal.
func TestSignedUpdatePatchApplies(t *testing.T) {
	assertRuntimePatchAppliedAfter(t, gokrazyRuntimeSignedUpdatePatch, []string{gokrazyRuntimeRelativeUpdatePatch}, "reapply third_party/gokrazy/patches/signed-update.patch to the pinned tracked runtime")
}

// updateHandlers reads the HTTP handlers one Go source file registers. verified
// holds the /update/ paths a method of the signed update verifier serves.
// problems names each registration that can write firmware without it: another
// handler on an /update/ path, or a path built at run time, which this cannot
// read. /update/features only answers a feature list, so it is in neither.
func updateHandlers(filename string, src []byte) (verified, problems []string, err error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, nil, err
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		register, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if register.Sel.Name != "Handle" && register.Sel.Name != "HandleFunc" {
			return true
		}
		if len(call.Args) != 2 {
			return true
		}
		at := fset.Position(call.Pos()).String()
		literal, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			problems = append(problems, at+": the path is built at run time")
			return true
		}
		route, unquoteErr := strconv.Unquote(literal.Value)
		if unquoteErr != nil {
			problems = append(problems, at+": the path "+literal.Value+" is not a string")
			return true
		}
		if !strings.Contains(route, "/update/") || route == "/update/features" {
			return true
		}
		handler := call.Args[1]
		if built, isCall := handler.(*ast.CallExpr); isCall {
			handler = built.Fun
		}
		if method, isMethod := handler.(*ast.SelectorExpr); isMethod {
			if owner, isName := method.X.(*ast.Ident); isName && owner.Name == "verifier" {
				verified = append(verified, route)
				return true
			}
		}
		problems = append(problems, at+": "+route+" is not served by the signed update verifier")
		return true
	})
	return verified, problems, nil
}

// VALIDATES: every /update/ handler the pinned runtime registers, the read-only
// /update/features aside, is a method of the signed update verifier.
// PREVENTS: a firmware write no signature covers, such as the upstream
// /update/device-specific/<name> handlers, which wrote the raw disk of a Rock64,
// Odroid HC1 or NanoPi Neo, or a handler a newer gokrazy adds.
func TestGokrazyRuntimeUpdateHandlersAreVerified(t *testing.T) {
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(gokrazyRuntimeSignedUpdatePatch)))
	if err != nil {
		t.Fatal(err)
	}
	module, version, err := Stamp(body)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := filepath.Glob(filepath.Join(root, "third_party", "gokrazy", "modcache", filepath.FromSlash(module)+"@"+version, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var verified []string
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}
		src, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		found, problems, err := updateHandlers(filepath.Base(source), src)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range problems {
			t.Errorf("unsigned firmware write: %s", problem)
		}
		verified = append(verified, found...)
	}
	slices.Sort(verified)
	want := []string{
		"/update/boot", "/update/bootonly", "/update/mbr", "/update/root",
		"/update/switch", "/update/testboot", "/update/ze-statement",
	}
	if !slices.Equal(verified, want) {
		t.Errorf("verified update handlers = %q, want %q", verified, want)
	}

	// The reader must see the two shapes an unsigned handler takes upstream.
	for name, registration := range map[string]string{
		"path built in a loop": `http.HandleFunc(fmt.Sprintf("/update/device-specific/%s", extra.name), nonConcurrentLimitedUpdateHandler(extra.device, extra.offset, extra.maxLength))`,
		"unverified handler":   `http.HandleFunc("/update/root", nonConcurrentUpdateHandler(dest))`,
	} {
		t.Run(name, func(t *testing.T) {
			_, problems, err := updateHandlers("unsigned.go", []byte("package gokrazy\n\nfunc register() {\n\t"+registration+"\n}\n"))
			if err != nil {
				t.Fatal(err)
			}
			if len(problems) != 1 {
				t.Fatalf("problems = %q, want exactly one", problems)
			}
		})
	}
}

// VALIDATES: third_party/gokrazy/patches/relative-partitions-update.patch is applied
// to the pinned tracked gokrazy runtime source.
// PREVENTS: building appliance images without BIOS MBR sector re-targeting on
// relocated shared-disk devices.
func TestGokrazyRuntimeRelativeUpdatePatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, gokrazyRuntimeRelativeUpdatePatch, "reapply third_party/gokrazy/patches/relative-partitions-update.patch to the pinned tracked runtime")
}

// VALIDATES: third_party/gokrazy/patches/relative-partitions-rootdev.patch is applied
// to the pinned tracked github.com/gokrazy/internal module source.
// PREVENTS: building appliance images whose rootdev reads only GPT entry 1.
func TestGokrazyInternalRelativeRootdevPatchApplied(t *testing.T) {
	assertVendorPatchApplied(t, gokrazyInternalRelativeRootdevPatch, "reapply third_party/gokrazy/patches/relative-partitions-rootdev.patch to the pinned tracked github.com/gokrazy/internal")
}

// TestPinnedGokrazyRuntimeMatchesUpstream extends the existing normalization
// proof to the pinned runtime source and github.com/gokrazy/internal tracked
// outside root vendor/. It reverses their canonical patch series and compares
// the maintained source and assets with upstream, excluding only the untracked
// top-level documentation trees.
func TestPinnedGokrazyRuntimeMatchesUpstream(t *testing.T) {
	root := repoRoot(t)
	runtimePatches := []string{
		gokrazyRuntimeRebootPatch,
		gokrazyRuntimeSignedUpdatePatch,
		gokrazyRuntimeRelativeUpdatePatch,
	}
	var version string
	for _, patchPath := range runtimePatches {
		body, err := os.ReadFile(filepath.Join(root, patchPath))
		if err != nil {
			t.Fatal(err)
		}
		module, patchVersion, err := Stamp(body)
		if err != nil {
			t.Fatalf("%s: %v", patchPath, err)
		}
		if module != gokrazyRuntimeModule {
			t.Fatalf("%s module = %q, want %s", patchPath, module, gokrazyRuntimeModule)
		}
		if version == "" {
			version = patchVersion
		}
		if patchVersion != version {
			t.Fatalf("%s was reviewed against %s, but %s was reviewed against %s", patchPath, patchVersion, runtimePatches[0], version)
		}
	}
	manifests, err := filepath.Glob(filepath.Join(root, "deploy", "appliance", "*", "builddir", "github.com", "gokrazy", "gokrazy", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifests) == 0 {
		t.Fatal("no appliance runtime pin was checked")
	}
	for _, path := range manifests {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := modfile.Parse(path, data, nil)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, requirement := range manifest.Require {
			if requirement.Mod.Path == gokrazyRuntimeModule {
				found = true
				if requirement.Mod.Version != version {
					t.Fatalf("%s pins %s, but runtime patch was reviewed against %s", path, requirement.Mod.Version, version)
				}
			}
		}
		if !found {
			t.Fatalf("%s has no runtime module requirement", path)
		}
	}
	relative := "third_party/gokrazy/modcache/" + gokrazyRuntimeModule + "@" + version
	for _, patchPath := range runtimePatches {
		body, err := os.ReadFile(filepath.Join(root, patchPath))
		if err != nil {
			t.Fatal(err)
		}
		targets := patchTargets(string(body))
		if len(targets) == 0 {
			t.Fatalf("runtime patch %s has no source target", patchPath)
		}
		for _, target := range targets {
			if !strings.HasPrefix(target, relative+"/") {
				t.Fatalf("runtime patch %s changes %s outside the selected pin %s", patchPath, target, relative)
			}
		}
	}
	upstream := upstreamDir(t, root, gokrazyRuntimeModule, version)
	work := t.TempDir()
	copied := copyModuleTree(t, filepath.Join(root, filepath.FromSlash(relative)), filepath.Join(work, filepath.FromSlash(relative)), gokrazyRuntimeModule, nil)
	// Reverse in inverse application order: relative-partitions-update.patch, signed-update.patch, reboot-ack.patch.
	gitApplyReverse(t, work, filepath.Join(root, gokrazyRuntimeRelativeUpdatePatch), gokrazyRuntimeRelativeUpdatePatch)
	gitApplyReverse(t, work, filepath.Join(root, gokrazyRuntimeSignedUpdatePatch), gokrazyRuntimeSignedUpdatePatch)
	gitApplyReverse(t, work, filepath.Join(root, gokrazyRuntimeRebootPatch), gokrazyRuntimeRebootPatch)
	for _, path := range copied {
		_, err := os.Stat(filepath.Join(work, filepath.FromSlash(relative), path))
		if os.IsNotExist(err) {
			switch path {
			case "reboot_ack_test.go", "testboot_cmdline_test.go", "signed_update.go", "signed_update_test.go", "update_test.go", "testdata/retarget-vectors.txt":
			default:
				t.Fatalf("reversing the runtime patches removed unexpected source %s", path)
			}
			if _, err := os.Stat(filepath.Join(upstream, path)); !os.IsNotExist(err) {
				t.Fatalf("removed runtime file %s is not a patch-only addition: %v", path, err)
			}
			continue // Only the canonical patches' added files disappear.
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := compareRuntimeSources(filepath.Join(work, filepath.FromSlash(relative)), upstream); err != nil {
		t.Fatalf("runtime differs from %s@%s plus its canonical patches: %v", gokrazyRuntimeModule, version, err)
	}

	verifyPinnedGokrazyInternal(t, root, filepath.Join(root, filepath.FromSlash(relative), "go.mod"))
}

func verifyPinnedGokrazyInternal(t *testing.T, root, runtimeGoModPath string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, gokrazyInternalRelativeRootdevPatch))
	if err != nil {
		t.Fatal(err)
	}
	module, version, err := Stamp(body)
	if err != nil {
		t.Fatalf("%s: %v", gokrazyInternalRelativeRootdevPatch, err)
	}
	if module != gokrazyInternalModule {
		t.Fatalf("%s module = %q, want %s", gokrazyInternalRelativeRootdevPatch, module, gokrazyInternalModule)
	}
	rtData, err := os.ReadFile(runtimeGoModPath)
	if err != nil {
		t.Fatal(err)
	}
	rtMod, err := modfile.Parse(runtimeGoModPath, rtData, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, req := range rtMod.Require {
		if req.Mod.Path == gokrazyInternalModule {
			found = true
			if req.Mod.Version != version {
				t.Fatalf("%s requires %s@%s, but %s was reviewed against %s", runtimeGoModPath, gokrazyInternalModule, req.Mod.Version, gokrazyInternalRelativeRootdevPatch, version)
			}
		}
	}
	if !found {
		t.Fatalf("%s has no %s requirement", runtimeGoModPath, gokrazyInternalModule)
	}
	relative := "third_party/gokrazy/modcache/" + gokrazyInternalModule + "@" + version
	targets := patchTargets(string(body))
	if len(targets) == 0 {
		t.Fatalf("patch %s has no source target", gokrazyInternalRelativeRootdevPatch)
	}
	for _, target := range targets {
		if !strings.HasPrefix(target, relative+"/") {
			t.Fatalf("patch %s changes %s outside the selected pin %s", gokrazyInternalRelativeRootdevPatch, target, relative)
		}
	}
	upstream := upstreamDir(t, root, gokrazyInternalModule, version)
	revWork := t.TempDir()
	copyModuleTree(t, filepath.Join(root, filepath.FromSlash(relative)), filepath.Join(revWork, filepath.FromSlash(relative)), gokrazyInternalModule, nil)
	gitApplyReverse(t, revWork, filepath.Join(root, gokrazyInternalRelativeRootdevPatch), gokrazyInternalRelativeRootdevPatch)
	if err := compareRuntimeSources(filepath.Join(revWork, filepath.FromSlash(relative)), upstream); err != nil {
		t.Fatalf("%s differs from %s@%s plus %s: %v", relative, gokrazyInternalModule, version, gokrazyInternalRelativeRootdevPatch, err)
	}
	fwdWork := t.TempDir()
	copyModuleTree(t, upstream, filepath.Join(fwdWork, filepath.FromSlash(relative)), gokrazyInternalModule, nil)
	gitApplyForward(t, fwdWork, filepath.Join(root, gokrazyInternalRelativeRootdevPatch), gokrazyInternalRelativeRootdevPatch, gokrazyInternalModule, version)
}

func parseIntConstWithComment(src []byte, filename, name string) (int64, string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return 0, "", err
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, ident := range vs.Names {
				if ident.Name != name {
					continue
				}
				if i >= len(vs.Values) {
					return 0, "", fmt.Errorf("%s: constant %s has no explicit literal value", filename, name)
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.INT {
					return 0, "", fmt.Errorf("%s: constant %s is not an integer literal", filename, name)
				}
				v, err := strconv.ParseInt(lit.Value, 0, 64)
				if err != nil {
					return 0, "", fmt.Errorf("%s: parse %s=%s: %w", filename, name, lit.Value, err)
				}
				var comment strings.Builder
				if gen.Doc != nil {
					comment.WriteString(gen.Doc.Text())
				}
				if vs.Doc != nil {
					comment.WriteString(vs.Doc.Text())
				}
				return v, comment.String(), nil
			}
		}
	}
	return 0, "", fmt.Errorf("%s: constant %s not found", filename, name)
}

func checkGPTLimitsMatch(gptSrc, gptdiskSrc []byte) error {
	wantBytes, _, err := parseIntConstWithComment(gptdiskSrc, "gptdisk.go", "entryBytes")
	if err != nil {
		return err
	}
	wantCount, _, err := parseIntConstWithComment(gptdiskSrc, "gptdisk.go", "entryCountMax")
	if err != nil {
		return err
	}
	for _, pair := range []struct {
		gotName  string
		wantName string
		wantVal  int64
	}{
		{gotName: "gptEntryBytes", wantName: "entryBytes", wantVal: wantBytes},
		{gotName: "gptEntryCountMax", wantName: "entryCountMax", wantVal: wantCount},
	} {
		gotVal, comment, err := parseIntConstWithComment(gptSrc, "gpt.go", pair.gotName)
		if err != nil {
			return err
		}
		if gotVal != pair.wantVal {
			return fmt.Errorf("gpt.go %s = %d, want gptdisk.go %s = %d", pair.gotName, gotVal, pair.wantName, pair.wantVal)
		}
		if !strings.Contains(comment, "internal/core/gptdisk/gptdisk.go") || !strings.Contains(comment, pair.wantName) {
			return fmt.Errorf("gpt.go %s comment %q must name internal/core/gptdisk/gptdisk.go and %s", pair.gotName, strings.TrimSpace(comment), pair.wantName)
		}
	}
	return nil
}

// VALIDATES: AC-34 and R-11 of spec-onie-6-relative-runtime: the patched
// gokrazy/internal GPT reader declares entryBytes and entryCountMax matching
// internal/core/gptdisk/gptdisk.go and names that source in its comment.
// PREVENTS: drift between the runtime GPT bounds and gptdisk.Parse.
func TestGokrazyInternalGPTLimitsMatchGptdisk(t *testing.T) {
	root := repoRoot(t)
	gptPath := filepath.Join(root, filepath.FromSlash("third_party/gokrazy/modcache/github.com/gokrazy/internal@v0.0.0-20260625065634-6994f9152c44/gpt/gpt.go"))
	gptdiskPath := filepath.Join(root, filepath.FromSlash("internal/core/gptdisk/gptdisk.go"))
	gptSrc, err := os.ReadFile(gptPath)
	if err != nil {
		t.Fatal(err)
	}
	gptdiskSrc, err := os.ReadFile(gptdiskPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkGPTLimitsMatch(gptSrc, gptdiskSrc); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "differing value",
			src:  strings.Replace(string(gptSrc), "gptEntryCountMax = 128", "gptEntryCountMax = 64", 1),
			want: "64",
		},
		{
			name: "missing constant",
			src:  strings.Replace(string(gptSrc), "gptEntryCountMax = 128", "otherLimit = 128", 1),
			want: "gptEntryCountMax",
		},
		{
			name: "comment names no source",
			src:  strings.Replace(string(gptSrc), "internal/core/gptdisk/gptdisk.go (entryBytes, entryCountMax)", "some limit", 1),
			want: "comment",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkGPTLimitsMatch([]byte(tc.src), gptdiskSrc); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func checkBootcodePackerSectorMatches(bootcodeSrc, deviceconfigSrc []byte) error {
	want, _, err := parseIntConstWithComment(deviceconfigSrc, "deviceconfig/config.go", "DefaultBootPartitionStartLBA")
	if err != nil {
		return err
	}
	got, comment, err := parseIntConstWithComment(bootcodeSrc, "bootcode.go", "PackerBootStartLBA")
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("bootcode.go PackerBootStartLBA = %d, want deviceconfig.DefaultBootPartitionStartLBA = %d", got, want)
	}
	if !strings.Contains(comment, "vendor/github.com/gokrazy/internal/deviceconfig/config.go") || !strings.Contains(comment, "DefaultBootPartitionStartLBA") {
		return fmt.Errorf("bootcode.go PackerBootStartLBA comment %q must name vendor/github.com/gokrazy/internal/deviceconfig/config.go and DefaultBootPartitionStartLBA", strings.TrimSpace(comment))
	}
	return nil
}

// VALIDATES: AC-35 of spec-onie-6-relative-runtime: internal/core/bootcode's
// PackerBootStartLBA matches vendor/github.com/gokrazy/internal/deviceconfig/config.go
// DefaultBootPartitionStartLBA and names that source in its comment.
// PREVENTS: silent shift mismatch between Ze's bootcode leaf and the packer.
func TestBootcodePackerSectorMatchesDeviceconfig(t *testing.T) {
	root := repoRoot(t)
	bootcodePath := filepath.Join(root, filepath.FromSlash("internal/core/bootcode/bootcode.go"))
	dcPath := filepath.Join(root, filepath.FromSlash("vendor/github.com/gokrazy/internal/deviceconfig/config.go"))
	bootcodeSrc, err := os.ReadFile(bootcodePath)
	if err != nil {
		t.Fatal(err)
	}
	dcSrc, err := os.ReadFile(dcPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkBootcodePackerSectorMatches(bootcodeSrc, dcSrc); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		bcSrc []byte
		dcSrc []byte
		want  string
	}{
		{
			name:  "differing deviceconfig value",
			bcSrc: bootcodeSrc,
			dcSrc: []byte(strings.Replace(string(dcSrc), "DefaultBootPartitionStartLBA int64 = 8192", "DefaultBootPartitionStartLBA int64 = 4096", 1)),
			want:  "4096",
		},
		{
			name:  "missing deviceconfig declaration",
			bcSrc: bootcodeSrc,
			dcSrc: []byte(strings.Replace(string(dcSrc), "DefaultBootPartitionStartLBA", "OtherStartLBA", 1)),
			want:  "DefaultBootPartitionStartLBA",
		},
		{
			name:  "bootcode comment names no source",
			bcSrc: []byte(strings.Replace(string(bootcodeSrc), "vendor/github.com/gokrazy/internal/deviceconfig/config.go", "somewhere", 1)),
			dcSrc: dcSrc,
			want:  "comment",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkBootcodePackerSectorMatches(tc.bcSrc, tc.dcSrc); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want error containing %q", err, tc.want)
			}
		})
	}
}

// compareRuntimeSources compares both complete maintained regular-file sets.
// Walking only the local copy would miss an upstream file dropped from it.
func compareRuntimeSources(local, upstream string) error {
	got, err := runtimeRegularFiles(local)
	if err != nil {
		return err
	}
	want, err := runtimeRegularFiles(upstream)
	if err != nil {
		return err
	}
	for path, content := range want {
		localContent, found := got[path]
		if !found {
			return fmt.Errorf("upstream file %s is missing locally", path)
		}
		if !bytes.Equal(localContent, content) {
			return fmt.Errorf("file %s differs from upstream", path)
		}
	}
	for path := range got {
		if _, found := want[path]; !found {
			return fmt.Errorf("local file %s is absent upstream", path)
		}
	}
	return nil
}

func runtimeRegularFiles(root string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			// These exact top-level non-source trees are intentionally omitted
			// by third_party/gokrazy/modcache/.gitignore; nested assets stay in the proof.
			if path == filepath.Join(root, "docs") {
				return filepath.SkipDir
			}
			if path == filepath.Join(root, "website") {
				return filepath.SkipDir
			}
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = content
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}
