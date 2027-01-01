// Design: docs/architecture/vpp-direct-start.md -- where VPP comes from, its request to the memory load, and what each refusal says.
package vpp

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/programbundle"
)

func stubMemoryCheck(t *testing.T, answer error) {
	t.Helper()
	real := checkMemoryStartFn
	checkMemoryStartFn = func() error { return answer }
	t.Cleanup(func() { checkMemoryStartFn = real })
}

// embedTestBundle makes this process a ze that carries VPP, and answers the bytes
// of its manifest.
func embedTestBundle(t *testing.T, withLoader bool) []byte {
	t.Helper()
	manifest, archive, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), withLoader, 0)
	dir := t.TempDir()
	for name, content := range map[string][]byte{programbundle.ManifestFileName: manifest, bundleArchiveFileName: archive} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setupTestEmbedDir(t, dir)
	return manifest
}

// writeTestStartupConf writes the plugins section as GenerateStartupConf does, with
// no path line when pluginDir is empty.
func writeTestStartupConf(t *testing.T, pluginDir string, plugins ...string) string {
	t.Helper()
	text := "plugins {\n"
	if pluginDir != "" {
		text += "  path " + pluginDir + "\n"
	}
	text += "  plugin default {\n    disable\n  }\n"
	for _, plugin := range plugins {
		text += "  plugin " + plugin + " {\n    enable\n  }\n"
	}
	path := filepath.Join(t.TempDir(), "startup.conf")
	if err := os.WriteFile(path, []byte(text+"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func refusalOf(t *testing.T, err error) *bundleRefusalError {
	t.Helper()
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok {
		t.Fatalf("got %v, want a refusal with a doctor code", err)
	}
	return refusal
}

// damageInstalledPlugin changes acl_plugin.so of the bundle in dir and keeps its size, so
// that only its checksum tells. The function that it answers checks that nobody repaired
// the file since.
func damageInstalledPlugin(t *testing.T, dir string) (requireStillDamaged func()) {
	t.Helper()
	plugin := filepath.Join(dir, vppPluginDir, "acl_plugin.so")
	damaged := []byte("ACL-plugin-bytes")
	if err := os.WriteFile(plugin, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		now, err := os.ReadFile(plugin)
		if err != nil || !bytes.Equal(now, damaged) {
			t.Errorf("the damaged plugin holds %q with %v, want it as it was", now, err)
		}
	}
}

// VALIDATES: the three cases of "Where VPP comes from", for the one function that
// the daemon, the start command, the doctor and the version line ask. AC-13: with a
// damaged file in the folder of ZE_FOLDER the daemon refuses at each try, and uses
// neither the VPP inside ze nor a file that it wrote itself.
// PREVENTS: a folder that ZE_FOLDER names and that is silently passed over or filled.
func TestVPPSourceOrder(t *testing.T) {
	folder := t.TempDir()
	setupTestZeFolder(t, folder)
	embedTestBundle(t, false)
	if refusal := refusalOf(t, func() error { _, err := resolveVPPSource(); return err }()); refusal.Code != doctorVPPBundleMissingCode {
		t.Fatalf("an empty ZE_FOLDER gives %s, want %s and never memory", refusal.Code, doctorVPPBundleMissingCode)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Fatalf("the refusal left %v in ZE_FOLDER with %v, want an empty folder", entries, err)
	}

	installed := filepath.Join(folder, componentVPP)
	writeTestVPPBundleDir(t, installed, PinnedBundleIdentity(), false)
	if bundle, err := resolveVPPSource(); err != nil || bundle.dir != installed {
		t.Fatalf("ZE_FOLDER gives %q and %v, want %q", bundle.dir, err, installed)
	}

	// resolveVPPSource does not read the files. resolveVPPBundle, which the daemon calls
	// before a start, does.
	if bundle, err := resolveVPPBundle(); err != nil || bundle.dir != installed {
		t.Fatalf("the whole folder gives %q and %v, want %q", bundle.dir, err, installed)
	}
	requireStillDamaged := damageInstalledPlugin(t, installed)
	var first string
	for try := range 2 {
		bundle, err := resolveVPPBundle()
		refusal := refusalOf(t, err)
		if refusal.Code != doctorVPPBundleDamagedCode || !strings.Contains(refusal.reason(), "acl_plugin.so") {
			t.Errorf("try %d: a damaged file gives %s and %q, want %s that names acl_plugin.so", try, refusal.Code, refusal.reason(), doctorVPPBundleDamagedCode)
		}
		if bundle.manifest != nil {
			t.Errorf("try %d: the refusal comes with the VPP of %q, want none", try, bundle.pluginDir())
		}
		if try == 0 {
			first = refusal.Error()
		}
		if refusal.Error() != first {
			t.Errorf("try %d says %q, and the first one said %q", try, refusal.Error(), first)
		}
		requireStillDamaged()
	}

	setupTestZeFolder(t, "")
	bundle, err := resolveVPPSource()
	if err != nil || !bundle.fromMemory() {
		t.Fatalf("a ze that carries VPP gives %q and %v, want memory", bundle.dir, err)
	}
	if got := bundle.pluginDir(); got != "/ze-memory/lib/vpp_plugins" {
		t.Fatalf("plugin folder %q, want the one of the table", got)
	}

	setupTestEmbedDir(t, "")
	if refusal := refusalOf(t, func() error { _, err := resolveVPPSource(); return err }()); refusal.Code != doctorVPPBundleMissingCode {
		t.Fatalf("neither gives %s, want %s", refusal.Code, doctorVPPBundleMissingCode)
	}
}

// VALIDATES: AC-13: with no ZE_FOLDER in its environment the start command takes the
// folder of the path line, or memory for /ze-memory, and refuses every other path. A
// folder without VPP, or with a damaged file, is a refusal, and never memory.
// PREVENTS: a unit of VPP that starts another VPP than the daemon chose.
func TestStartCommandFollowsTheDaemonsChoice(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	installed := filepath.Join(t.TempDir(), componentVPP)
	writeTestVPPBundleDir(t, installed, PinnedBundleIdentity(), false)
	empty := t.TempDir()

	for name, tc := range map[string]struct {
		pluginDir, typed string
		dir, code        string
	}{
		"memory":                   {pluginDir: "/ze-memory/lib/vpp_plugins"},
		"folder":                   {pluginDir: installed + "/lib/vpp_plugins", dir: installed},
		"folder without VPP":       {pluginDir: empty + "/lib/vpp_plugins", code: doctorVPPBundleMissingCode},
		"other folder":             {pluginDir: "/usr/lib/vpp_plugins/extra", code: doctorVPPBundleMismatchCode},
		"other folder in memory":   {pluginDir: "/ze-memory/lib/other", code: doctorVPPBundleMismatchCode},
		"no line":                  {},
		"typed folder comes first": {pluginDir: "/ze-memory/lib/vpp_plugins", typed: installed, dir: installed},
	} {
		t.Run(name, func(t *testing.T) {
			bundle, err := startCommandBundle(tc.typed, "/run/ze-vpp/startup.conf", startupChoice{pluginDir: tc.pluginDir})
			if tc.code != "" {
				refusal := refusalOf(t, err)
				if refusal.Code != tc.code {
					t.Fatalf("code %s, want %s", refusal.Code, tc.code)
				}
				if folder := strings.TrimSuffix(tc.pluginDir, "/lib/vpp_plugins"); !strings.Contains(refusal.Message, folder) {
					t.Fatalf("the refusal %q does not name %s", refusal.Message, folder)
				}
				return
			}
			if err != nil || bundle.dir != tc.dir {
				t.Fatalf("VPP comes from %q with %v, want %q", bundle.dir, err, tc.dir)
			}
		})
	}

	t.Run("damaged folder", func(t *testing.T) {
		conf := writeTestStartupConf(t, installed+"/lib/vpp_plugins", "acl_plugin.so")
		var ran []string
		prevExec := execProcessFn
		t.Cleanup(func() { execProcessFn = prevExec })
		execProcessFn = func(program string, _, _ []string) error {
			ran = append(ran, program)
			return errors.New("the test keeps its process")
		}
		notFromMemory := func() { t.Error("VPP was loaded into memory") }

		// The whole folder is recorded and started, so the same command can do both.
		whole := vppStartFiles{dir: t.TempDir()}
		runStartCommand(t, conf, whole.path(vppStartRecordFile), notFromMemory)
		if _, err := readStartRecord(whole.path(vppStartRecordFile)); err != nil {
			t.Errorf("the start from a whole folder left no record: %v", err)
		}
		if want := []string{filepath.Join(installed, "bin", "vpp")}; !slices.Equal(ran, want) {
			t.Fatalf("a whole folder starts %q, want %q", ran, want)
		}

		ran = nil
		requireStillDamaged := damageInstalledPlugin(t, installed)
		damaged := vppStartFiles{dir: t.TempDir()}
		refusal := runStartCommand(t, conf, damaged.path(vppStartRecordFile), notFromMemory)
		if refusal.Code != doctorVPPBundleDamagedCode || !strings.Contains(refusal.Why, "acl_plugin.so") {
			t.Errorf("the refusal is %+v, want %s that names acl_plugin.so", refusal, doctorVPPBundleDamagedCode)
		}
		for _, name := range []string{vppStartRecordFile, vppStartModulesFile} {
			if _, err := os.Stat(damaged.path(name)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the refused start left %s: %v", name, err)
			}
		}
		if len(ran) != 0 {
			t.Errorf("the refused start ran %q", ran)
		}
		requireStillDamaged()
	})

	setupTestEmbedDir(t, "")
	_, err := startCommandBundle("", "/run/ze-vpp/startup.conf", startupChoice{pluginDir: "/ze-memory/lib/vpp_plugins"})
	if refusal := refusalOf(t, err); refusal.Code != doctorVPPBundleMissingCode {
		t.Fatalf("a ze without VPP gives %s, want %s", refusal.Code, doctorVPPBundleMissingCode)
	}
}

// VALIDATES: the start command reads back the path, the plugins and the cards that
// the daemon writes, and a file of a person in one line with a comment. A file that
// is cut is refused.
// PREVENTS: a second list of plugins.
func TestStartupChoiceReadsWhatZeWrites(t *testing.T) {
	settings := managedStartupSettings(t, map[string]any{"enabled": "true"})
	settings.PluginDir = "/ze-memory/lib/vpp_plugins"
	written := generateToString(t, settings)
	choice, err := parseStartupChoice(written)
	if err != nil {
		t.Fatal(err)
	}
	if choice.pluginDir != settings.PluginDir || choice.cards || !choice.usesDPDK() {
		t.Fatalf("choice %+v, want the written path, DPDK and no card", choice)
	}
	if want := strings.Count(written, "    enable\n"); want == 0 || len(choice.plugins) != want {
		t.Fatalf("plugins %q, want the %d that the file enables", choice.plugins, want)
	}

	choice, err = parseStartupChoice("dpdk { dev 0000:01:00.0 { name wan } } # one card\nplugins { path /x plugin default { disable } plugin a.so { enable } plugin b.so { disable } }")
	if err != nil {
		t.Fatal(err)
	}
	if !choice.cards || choice.pluginDir != "/x" || !slices.Equal(choice.plugins, []string{"a.so"}) {
		t.Fatalf("choice %+v, want one card, /x and a.so alone", choice)
	}
	if _, err := parseStartupChoice("plugins { path /x plugin a.so { enable }"); err == nil {
		t.Fatal("a file that is cut was read as a whole one")
	}
}

// VALIDATES: `path /ze-memory/lib/vpp_plugins` for VPP from memory.
// PREVENTS: a start command that cannot see the daemon's choice.
func TestStartupConfFromMemoryNamesTheTablePath(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	bundle, err := resolveVPPBundle()
	if err != nil {
		t.Fatal(err)
	}
	settings := managedStartupSettings(t, map[string]any{"enabled": "true"})
	settings.PluginDir = bundle.pluginDir()
	if out := generateToString(t, settings); !strings.Contains(out, "plugins {\n  path /ze-memory/lib/vpp_plugins\n") {
		t.Fatalf("startup.conf does not name the folder of the table:\n%s", out)
	}
}

// VALIDATES: each kind of error of the memory load has the code and the fix of the
// spec's table, and an error without a kind claims no cause.
// PREVENTS: an operator who changes a setting that is not the cause.
func TestMemoryErrorsHaveTheirCodes(t *testing.T) {
	prevMode := forcedVPPSystemdModeFn
	forcedVPPSystemdModeFn = func() string { return "off" }
	t.Cleanup(func() { forcedVPPSystemdModeFn = prevMode })
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	bundle, err := resolveVPPSource()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		err       error
		code, fix string
	}{
		{programbundle.ErrMemoryForbidden, doctorVPPMemoryRefusedCode, "sudo sysctl -w vm.memfd_noexec=1"},
		{programbundle.ErrMemoryPolicy, doctorVPPMemoryRefusedCode, "sudo ausearch -m avc -ts recent"},
		{programbundle.ErrMemoryUnsupported, doctorVPPMemoryRefusedCode, processReportFix},
		{programbundle.ErrMemoryShort, doctorVPPMemoryShortCode, "free -m"},
		{programbundle.ErrBundleAltered, doctorVPPBundleDamagedCode, bundleDoctorFixCommand},
		{programbundle.ErrBundleLacksFile, doctorVPPBundleMismatchCode, bundleMismatchFix},
		{syscall.EMFILE, doctorVPPMemoryRefusedCode, memoryRefusedFix},
	} {
		refusal := memoryStartRefusal(fmt.Errorf("load lib/x.so: %w", tc.err), bundle, startupChoice{})
		if refusal.Code != tc.code || refusal.Fix != tc.fix {
			t.Errorf("%v gives %s and %q, want %s and %q", tc.err, refusal.Code, refusal.Fix, tc.code, tc.fix)
		}
	}
	plain := memoryStartRefusal(syscall.EMFILE, bundle, startupChoice{})
	if plain.Message != "VPP cannot start from memory" || plain.Why != syscall.EMFILE.Error() {
		t.Errorf("an error without a kind says %q and %q", plain.Message, plain.Why)
	}
}

// VALIDATES: AC-7: the text of the spec's example 3, from the commit check too.
// PREVENTS: a refusal that names no setting.
func TestMemoryRefusalNamesSettingAndCommand(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryCheck(t, fmt.Errorf("make a memory file: %w", programbundle.ErrMemoryForbidden))
	settings := managedStartupSettings(t, map[string]any{"enabled": "true"})
	err := checkVPPMemoryStartForCommit(settings)
	want := "VPP cannot start: this host does not let programs run from memory\n" +
		"vm.memfd_noexec is 2, and Ze runs VPP from memory, not from a folder\n" +
		"fix: sudo sysctl -w vm.memfd_noexec=1"
	if err == nil || err.Error() != want {
		t.Fatalf("the commit answers:\n%v\nwant:\n%s", err, want)
	}
	stubMemoryCheck(t, nil)
	if err := checkVPPMemoryStartForCommit(settings); err != nil {
		t.Fatalf("the host that allows it refuses the commit: %v", err)
	}
}

// VALIDATES: AC-8: a refused executable mapping names a security policy and the
// command that shows the denial, and does not claim the setting.
// PREVENTS: a sysctl command that changes nothing.
func TestPolicyRefusalNamesPolicyAndCommand(t *testing.T) {
	refusal := memoryStartRefusal(fmt.Errorf("map a memory file as a program: %w", programbundle.ErrMemoryPolicy), vppBundle{}, startupChoice{})
	if !strings.Contains(refusal.Message, "a security policy of this host") || refusal.Fix != "sudo ausearch -m avc -ts recent" {
		t.Fatalf("refusal %q with the fix %q", refusal.Message, refusal.Fix)
	}
	if strings.Contains(refusal.Message+refusal.Why, "memfd_noexec") {
		t.Fatalf("the refusal claims the setting: %q", refusal.Why)
	}
}

// VALIDATES: AC-18: the text of the spec's example 8, with and without a DPDK card.
// PREVENTS: a figure that nobody computed, and advice that stops a card.
func TestMemoryShortNamesNeedAndFix(t *testing.T) {
	prevMode, prevUnit := forcedVPPSystemdModeFn, forcedVPPUnitNameFn
	forcedVPPSystemdModeFn = func() string { return "on" }
	forcedVPPUnitNameFn = func() string { return "ze-vpp@26.53.41.service" }
	t.Cleanup(func() { forcedVPPSystemdModeFn, forcedVPPUnitNameFn = prevMode, prevUnit })

	sum := strings.Repeat("a", 64)
	bundle := vppBundle{manifest: &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion, Name: componentVPP, Version: PinnedVPPVersion,
		SourceCommit: PinnedVPPSourceCommit, PatchDigest: PinnedVPPPatchDigest, Arch: "amd64", Platform: "default", Entry: "bin/vpp",
		Files: []programbundle.ManifestFile{
			{Path: "bin/vpp", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: 54_300_000, SHA256: sum},
			{Path: vppPluginDir + "/" + pluginDPDK, Type: programbundle.EntryTypeFile, Mode: 0o644, Size: 24_900_000, SHA256: sum},
		},
	}}
	idle := memoryStartRefusal(programbundle.ErrMemoryShort, bundle, startupChoice{plugins: []string{pluginDPDK}})
	if idle.Message != "VPP cannot start: the host has no memory left for VPP's files" {
		t.Errorf("problem %q", idle.Message)
	}
	// The stub has no loader, so its plugins cannot be loaded and are not counted.
	if want := "They need up to 55 MB. Free memory, or stop loading DPDK, which no configured card uses: that saves 25 MB"; idle.Why != want {
		t.Errorf("why %q, want %q", idle.Why, want)
	}
	if idle.Fix != "set vpp plugins dpdk false" {
		t.Errorf("fix %q", idle.Fix)
	}
	used := memoryStartRefusal(programbundle.ErrMemoryShort, bundle, startupChoice{plugins: []string{pluginDPDK}, cards: true})
	if used.Fix != "systemctl show --property=MemoryMax ze-vpp@26.53.41.service" || strings.Contains(used.Why, "DPDK") {
		t.Errorf("with a card: %q and %q", used.Why, used.Fix)
	}
}

// startedFromMemory is a program whose start Linux refuses.
type startedFromMemory struct {
	refusal error
	args    []string
	closed  bool
}

func (p *startedFromMemory) Size() (files int, bytes int64) { return 24, 50_000_000 }
func (p *startedFromMemory) Close() error                   { p.closed = true; return nil }
func (p *startedFromMemory) Become(_ []string, args ...string) error {
	p.args = args
	return p.refusal
}

func stubMemoryLoad(t *testing.T, program memoryProgram, failure error) *programbundle.MemoryRequest {
	t.Helper()
	asked := &programbundle.MemoryRequest{}
	realLoad, realInode := loadMemoryFn, currentPidfdInodeFn
	loadMemoryFn = func(request programbundle.MemoryRequest) (memoryProgram, error) {
		*asked = request
		return program, failure
	}
	currentPidfdInodeFn = func() (uint64, error) { return checkTestInode, nil }
	t.Cleanup(func() { loadMemoryFn, currentPidfdInodeFn = realLoad, realInode })
	return asked
}

// VALIDATES: AC-4, A-8 and the names of the memory files: the start command asks for
// the enabled plugins, every engine and every driver, names the loader's file vpp,
// and stores what it gives VPP before it says who it is. A refused start says why in
// start-refusal and frees the memory.
// PREVENTS: a daemon that finds a VPP and no list to check it against.
func TestMemoryFileNames(t *testing.T) {
	setupTestZeFolder(t, "")
	manifest := embedTestBundle(t, true)
	program := &startedFromMemory{refusal: fmt.Errorf("start vpp from memory: %w", programbundle.ErrMemoryPolicy)}
	asked := stubMemoryLoad(t, program, nil)
	files := vppStartFiles{dir: t.TempDir()}
	conf := writeTestStartupConf(t, "/ze-memory/lib/vpp_plugins", "acl_plugin.so")

	var stdout, stderr bytes.Buffer
	if code := runVPPCommand([]string{"bundle", "exec", "--config", conf, "--start-record", files.path(vppStartRecordFile)}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if asked.LoaderName != "vpp" {
		t.Errorf("the loader's memory file is named %q, want vpp", asked.LoaderName)
	}
	got := slices.Sorted(slices.Values(asked.Modules))
	want := []string{"lib/vpp_crypto_engines/native_crypto_engine.so", "lib/vpp_drivers/ige_driver.so", "lib/vpp_plugins/acl_plugin.so"}
	if !slices.Equal(got, want) {
		t.Errorf("modules %q, want %q", got, want)
	}
	if archive, err := io.ReadAll(asked.Archive); err != nil || len(archive) == 0 {
		t.Errorf("the archive holds %d bytes with %v", len(archive), err)
	}
	if !slices.Equal(program.args, []string{"-c", conf}) || !program.closed {
		t.Errorf("VPP got %q, and closed is %v after the refused start", program.args, program.closed)
	}
	if !strings.Contains(stderr.String(), "vpp: 24 files in memory, 50 MB") {
		t.Errorf("the log lacks the count and the size: %s", stderr.String())
	}

	modules, err := files.readModules(checkTestInode)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(modules.Plugins, []string{"acl_plugin.so"}) || !slices.Equal(modules.CryptoEngines, []string{"native"}) || !slices.Equal(modules.Drivers, []string{"ige"}) {
		t.Errorf("start-modules holds %+v", modules)
	}
	record, err := readStartRecord(files.path(vppStartRecordFile))
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := resolveVPPSource()
	if err != nil {
		t.Fatal(err)
	}
	digest, err := bundle.manifestDigest()
	if err != nil || record.ManifestSHA256 != digest {
		t.Errorf("the record holds the digest %q, and the daemon expects %q (%v)", record.ManifestSHA256, digest, err)
	}
	if own, err := computeBundleManifestDigest(manifest, nil); err != nil || own != digest {
		t.Errorf("the digest %q is not the one of the embedded manifest %q (%v)", digest, own, err)
	}
	if refusal, err := files.readRefusal(); err != nil || refusal.Code != doctorVPPMemoryRefusedCode {
		t.Errorf("start-refusal holds %+v and %v", refusal, err)
	}
}

// VALIDATES: a VPP that started from memory is adopted: the daemon expects the
// digest that the start command wrote.
// PREVENTS: Ze's own VPP taken for a foreign one after every restart of ze.
func TestExpectedDigestIsEmbeddedManifest(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryLoad(t, &startedFromMemory{refusal: errors.New("refused")}, nil)
	files := vppStartFiles{dir: t.TempDir()}
	conf := writeTestStartupConf(t, "/ze-memory/lib/vpp_plugins")
	runVPPCommand([]string{"bundle", "exec", "--config", conf, "--start-record", files.path(vppStartRecordFile)}, io.Discard, &bytes.Buffer{})

	bundle, err := resolveVPPBundle()
	if err != nil {
		t.Fatal(err)
	}
	expected, err := bundle.manifestDigest()
	if err != nil {
		t.Fatal(err)
	}
	peer, _ := newPeerTestWitness(t, checkTestInode)
	found, err := classifyPeerIdentity(peer, files.path(vppStartRecordFile), expected, "")
	if err != nil || found.verdict != peerIdentityInUnit {
		t.Fatalf("the daemon judges its own VPP %d with %v", found.verdict, err)
	}
}

// VALIDATES: AC-5, AC-6: a plugin that the bundle lacks, and an altered archive, are
// refused under their codes before a record is written, from memory and from files.
// PREVENTS: a plugin that VPP leaves out without a word.
func TestStartRefusesPluginOutsideBundle(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	installed := filepath.Join(t.TempDir(), componentVPP)
	writeTestVPPBundleDir(t, installed, PinnedBundleIdentity(), false)
	for name, tc := range map[string]struct {
		pluginDir, plugin, code, names string
		load                           error
	}{
		"memory lacks plugin": {pluginDir: "/ze-memory/lib/vpp_plugins", plugin: "gre_plugin.so", code: doctorVPPBundleMismatchCode, names: "gre_plugin.so"},
		"folder lacks plugin": {pluginDir: installed + "/lib/vpp_plugins", plugin: "gre_plugin.so", code: doctorVPPBundleMismatchCode, names: "gre_plugin.so"},
		"plugin is a path":    {pluginDir: "/ze-memory/lib/vpp_plugins", plugin: "../../bin/vpp", code: doctorVPPBundleMismatchCode, names: "../../bin/vpp"},
		"altered archive": {pluginDir: "/ze-memory/lib/vpp_plugins", plugin: "acl_plugin.so", code: doctorVPPBundleDamagedCode, names: "lib/x.so",
			load: fmt.Errorf("%w: lib/x.so", programbundle.ErrBundleAltered)},
	} {
		t.Run(name, func(t *testing.T) {
			stubMemoryLoad(t, &startedFromMemory{}, tc.load)
			files := vppStartFiles{dir: t.TempDir()}
			conf := writeTestStartupConf(t, tc.pluginDir, tc.plugin)
			var stderr bytes.Buffer
			if code := runVPPCommand([]string{"bundle", "exec", "--config", conf, "--start-record", files.path(vppStartRecordFile)}, io.Discard, &stderr); code != 1 {
				t.Fatalf("exit %d", code)
			}
			refusal, err := files.readRefusal()
			if err != nil || refusal.Code != tc.code || !strings.Contains(refusal.Why, tc.names) {
				t.Fatalf("start-refusal holds %+v and %v, want %s that names %s", refusal, err, tc.code, tc.names)
			}
			if !strings.Contains(stderr.String(), tc.names) || !strings.Contains(stderr.String(), "\nfix: ") {
				t.Errorf("the command says %q", stderr.String())
			}
			for _, name := range []string{vppStartRecordFile, vppStartModulesFile} {
				if _, err := os.Stat(files.path(name)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s was written: %v", name, err)
				}
			}
		})
	}
}

// VALIDATES: the daemon answers a failed start with the refusal that the start
// command stored during it, and not with one of an earlier start.
// PREVENTS: a daemon that says only "could not connect", and a cause that is over.
func TestStartRefusalReachesReport(t *testing.T) {
	t.Cleanup(clearStartRefusalReports)
	files := vppStartFiles{dir: t.TempDir()}
	manager := &VPPManager{startFiles: &files}
	failed := errors.New("vpp: connect")
	older := &bundleRefusalError{Code: doctorVPPMemoryRefusedCode, Message: "an older start", Fix: "older"}
	if err := files.writeRefusal(older); err != nil {
		t.Fatal(err)
	}
	before := files.refusalMark()
	if err := manager.refusalBehind(failed, before); !errors.Is(err, failed) || err.Error() != failed.Error() {
		t.Fatalf("the refusal of an earlier start explains this one: %v", err)
	}

	stored := &bundleRefusalError{Code: doctorVPPMemoryShortCode, Message: "no memory", Why: "79 MB", Fix: "free -m"}
	if err := files.writeRefusal(stored); err != nil {
		t.Fatal(err)
	}
	err := manager.refusalBehind(failed, before)
	refusal := refusalOf(t, err)
	if refusal.Code != stored.Code || refusal.Message != stored.Message || refusal.Why != stored.Why || refusal.Fix != stored.Fix {
		t.Fatalf("the daemon answers %+v, want %+v", refusal, stored)
	}
	if !errors.Is(err, failed) {
		t.Fatal("the error of the start is lost, and it can hold a failed cleanup")
	}
	manager.reportStartFailure(err)
	if !hasWarningWithCode(doctorVPPMemoryShortCode) {
		t.Fatal("the report bus does not carry the refusal")
	}
}

const (
	failedBecomeHelper = "ZE_TEST_VPP_FAILED_BECOME"
	failedBecomeEmbed  = "ZE_TEST_VPP_FAILED_BECOME_EMBED"
)

// VALIDATES: after a start that Linux refused, the message reaches the real standard
// error, which is the journal in the unit, although crashlog had put a pipe behind
// os.Stderr. For the start from memory and from files.
// PREVENTS: a refusal that is written to a closed pipe.
func TestFailedBecomeReachesJournal(t *testing.T) {
	if source := os.Getenv(failedBecomeHelper); source != "" {
		crashlog.Init()
		setupTestEmbedDir(t, os.Getenv(failedBecomeEmbed))
		conf := writeTestStartupConf(t, source, "acl_plugin.so")
		record := filepath.Join(t.TempDir(), vppStartRecordFile)
		loadMemoryFn = func(programbundle.MemoryRequest) (memoryProgram, error) { return refusedExec{}, nil }
		execProcessFn = func(_ string, argv, environ []string) error {
			return crashlog.Exec("/ze-no-such-program", argv, environ)
		}
		currentPidfdInodeFn = func() (uint64, error) { return checkTestInode, nil }
		runVPPCommand([]string{"bundle", "exec", "--config", conf, "--start-record", record}, os.Stdout, os.Stderr)
		return
	}
	setupTestZeFolder(t, "")
	embedTestBundle(t, true)
	installed := filepath.Join(t.TempDir(), componentVPP)
	writeTestVPPBundleDir(t, installed, PinnedBundleIdentity(), true)
	for source, want := range map[string]string{
		"/ze-memory/lib/vpp_plugins":   "VPP cannot start: a security policy of this host",
		installed + "/lib/vpp_plugins": "VPP cannot start: Linux did not run",
	} {
		command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestFailedBecomeReachesJournal$") //nolint:gosec // This test binary.
		command.Env = append(os.Environ(), failedBecomeHelper+"="+source, failedBecomeEmbed+"="+forcedVPPEmbedDirFn(), "ZE_CRASH_DIR="+t.TempDir())
		var journal bytes.Buffer
		command.Stderr = &journal
		if err := command.Run(); err != nil {
			t.Fatalf("%s: %v\n%s", source, err, journal.String())
		}
		if !strings.Contains(journal.String(), want) || !strings.Contains(journal.String(), "fix: ") {
			t.Errorf("%s: standard error holds %q, want %q and its fix", source, journal.String(), want)
		}
	}
	env.ResetCache()
}

// refusedExec goes through crashlog.Exec, as the real start does, and is refused.
type refusedExec struct{}

func (refusedExec) Size() (files int, bytes int64) { return 1, 1 }
func (refusedExec) Close() error                   { return nil }
func (refusedExec) Become([]string, ...string) error {
	err := crashlog.Exec("/ze-no-such-program", []string{"vpp"}, nil)
	return fmt.Errorf("start vpp from memory: %w: %w", programbundle.ErrMemoryPolicy, err)
}

// runStartCommand runs `ze vpp bundle exec` with conf on a host that refuses the start
// itself, and answers the refusal that it stored for the daemon. during runs while VPP
// is loaded.
func runStartCommand(t *testing.T, conf, record string, during func()) startRefusal {
	t.Helper()
	load := loadMemoryFn
	t.Cleanup(func() { loadMemoryFn = load })
	loadMemoryFn = func(programbundle.MemoryRequest) (memoryProgram, error) {
		if during != nil {
			during()
		}
		return &startedFromMemory{refusal: programbundle.ErrMemoryPolicy}, nil
	}
	inode := currentPidfdInodeFn
	t.Cleanup(func() { currentPidfdInodeFn = inode })
	currentPidfdInodeFn = func() (uint64, error) { return checkTestInode, nil }
	var output bytes.Buffer
	if code := runVPPCommand([]string{"bundle", "exec", "--config", conf, "--start-record", record}, &output, &output); code != 1 {
		t.Fatalf("the start command answers %d:\n%s", code, output.String())
	}
	refusal, err := vppStartFiles{dir: filepath.Dir(record)}.readRefusal()
	if err != nil {
		t.Fatalf("the start command stored no refusal: %v\n%s", err, output.String())
	}
	return refusal
}

// VALIDATES: a startup.conf that changes while VPP is loaded ends the start before a
// record names it, and the same start with an unchanged file writes its records.
// PREVENTS: a VPP that reads other plugins and sockets than Ze loaded and recorded.
func TestChangedStartupConfEndsTheStart(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, true)
	conf := writeTestStartupConf(t, "/ze-memory/lib/vpp_plugins", "acl_plugin.so")
	record := filepath.Join(t.TempDir(), vppStartRecordFile)
	other := writeTestStartupConf(t, "/ze-memory/lib/vpp_plugins")
	refusal := runStartCommand(t, conf, record, func() {
		if err := os.Rename(other, conf); err != nil {
			t.Fatal(err)
		}
	})
	if refusal.Code != codeDoctorVPPProcess || !strings.Contains(refusal.Problem, conf+" changed") {
		t.Errorf("the refusal is %+v, want the changed file by name", refusal)
	}
	for _, name := range []string{vppStartRecordFile, vppStartModulesFile} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(record), name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the refused start left %s: %v", name, err)
		}
	}

	runStartCommand(t, conf, record, nil)
	if _, err := readStartRecord(record); err != nil {
		t.Errorf("a start with an unchanged file left no record: %v", err)
	}
}

// VALIDATES: without a path line, the startup.conf of the run folder is refused,
// because Ze writes it with one. The same text in another place is a file of a
// person, and is started.
// PREVENTS: a unit of VPP that chooses VPP by itself when it finds a broken file.
func TestOwnStartupConfNeedsItsPathLine(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, true)
	conf := writeTestStartupConf(t, "", "acl_plugin.so")
	record := filepath.Join(t.TempDir(), vppStartRecordFile)

	setupTestRunDir(t, filepath.Dir(conf))
	refusal := runStartCommand(t, conf, record, func() { t.Error("VPP was loaded") })
	if refusal.Code != codeDoctorVPPProcess || !strings.Contains(refusal.Problem, conf) {
		t.Errorf("the refusal is %+v, want the file by name", refusal)
	}
	if _, err := os.Stat(record); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused start left a record: %v", err)
	}

	setupTestRunDir(t, t.TempDir())
	runStartCommand(t, conf, record, nil)
	if _, err := readStartRecord(record); err != nil {
		t.Errorf("the file of a person was not started: %v", err)
	}
}

// VALIDATES: startup.conf is published by a rename: a reader that opened the file
// before still reads the whole file of before.
// PREVENTS: a start command that reads a part of the file.
func TestStartupConfIsPublishedWhole(t *testing.T) {
	cpuRoot := t.TempDir()
	for name, content := range map[string]string{"online": "0-3\n", "isolated": ""} {
		if err := os.WriteFile(filepath.Join(cpuRoot, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(cpuRootEnv, cpuRoot)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	path := filepath.Join(t.TempDir(), "run", vppStartupConfFile)
	manager := &VPPManager{settings: managedStartupSettings(t, map[string]any{"enabled": "true"})}
	if err := manager.writeStartupConf(path); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close() //nolint:errcheck // Read-only.
	manager.settings = managedStartupSettings(t, map[string]any{"enabled": "true", "plugins": map[string]any{"dpdk": "false"}})
	if err := manager.writeStartupConf(path); err != nil {
		t.Fatal(err)
	}
	seen, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(seen, before) {
		t.Errorf("a reader of the earlier file sees %d bytes of %d", len(seen), len(before))
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(after, before) {
		t.Error("the second file is the first one")
	}
}
