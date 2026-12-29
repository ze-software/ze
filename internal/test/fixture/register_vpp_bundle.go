// Design: docs/research/vpp-deployment-reference.md -- stub bundle functional fixtures for start, missing, mismatch, damaged, and unpack.

package fixture

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppBundleCodeMissing     = "doctor-vpp-bundle-missing"
	vppBundleCodeMismatch    = "doctor-vpp-bundle-mismatch"
	vppBundleCodeDamaged     = "doctor-vpp-bundle-damaged"
	vppUnitCodeMissing       = "doctor-vpp-unit-missing"
	vppUnitMissingFixCommand = "sudo ze install systemd"

	vppBundleStubEntryRel   = "bin/vpp"
	vppBundleStubPluginRel  = "plugins/acl_plugin.so"
	vppBundleStubPluginBody = "stub-acl-plugin-v1"
	vppBundleMismatchVer    = "25.10"
	vppSystemdModeOff       = "off"
)

func init() {
	Register("vpp/bundle-start", vppBundleStartDriver)
	Register("vpp/bundle-missing", vppBundleMissingDriver)
	Register("vpp/bundle-mismatch", vppBundleMismatchDriver)
	Register("vpp/bundle-damaged", vppBundleDamagedDriver)
	Register("vpp/bundle-unpack", vppBundleUnpackDriver)
	Register("vpp/unit-missing", vppUnitMissingDriver)
}

type vppBundleFixturePaths struct {
	root      string
	confDir   string
	confPath  string
	folder    string
	runDir    string
	embedDir  string
	apiSock   string
	statsSock string
	stubLog   string
}

func newVPPBundleFixturePaths(tPrefix string) (*vppBundleFixturePaths, error) {
	dir, apiSock, stubLog, err := vppWorkPaths(tPrefix)
	if err != nil {
		return nil, err
	}
	confDir := filepath.Join(dir, "conf")
	folder := filepath.Join(dir, "folder")
	runDir := filepath.Join(dir, "run")
	embedDir := filepath.Join(dir, "embed")
	for _, sub := range []string{confDir, folder, runDir, embedDir} {
		if mkErr := os.MkdirAll(sub, 0o750); mkErr != nil {
			_ = os.RemoveAll(dir)
			return nil, mkErr
		}
	}
	return &vppBundleFixturePaths{
		root:      dir,
		confDir:   confDir,
		confPath:  filepath.Join(confDir, vppConfigFileName),
		folder:    folder,
		runDir:    runDir,
		embedDir:  embedDir,
		apiSock:   apiSock,
		statsSock: filepath.Join(dir, "stats.sock"),
		stubLog:   stubLog,
	}, nil
}

func (p *vppBundleFixturePaths) env(withEmbed bool) []string {
	embedVal := ""
	if withEmbed {
		embedVal = p.embedDir
	}
	return miscEnvironment(map[string]string{
		envConfigDir:            p.confDir,
		vppEnvXDGDataHome:       p.confDir,
		vppEnvZeFolder:          p.folder,
		vppEnvTestRunDir:        p.runDir,
		"ZE_TEST_VPP_EMBED_DIR": embedVal,
		vppEnvTestSystemd:       vppSystemdModeOff,
		vppEnvTestExecCaps:      "ok",
		envLogVPP:               logLevelInfo,
		envLogBGP:               logLevelWarn,
	})
}

func vppBundleStubWrapperScript(apiSock, statsSock, stubLog string) ([]byte, error) {
	leExe, err := exec.LookPath("le")
	if err != nil {
		return nil, fmt.Errorf("locate le executable for VPP stub wrapper: %w", err)
	}
	absLE, err := filepath.Abs(leExe)
	if err != nil {
		return nil, err
	}
	var tb textbuf.Buffer
	tb.Str("#!/bin/sh\n").
		Str("rm -f ").Str(shellSingleQuote(apiSock)).Byte(' ').Str(shellSingleQuote(statsSock)).Byte('\n').
		Str("exec ").Str(shellSingleQuote(absLE)).
		Str(" test vpp stub --socket ").Str(shellSingleQuote(apiSock)).
		Str(" --stats-socket ").Str(shellSingleQuote(statsSock)).
		Str(" --log ").Str(shellSingleQuote(stubLog)).
		Str(" --deadline 25 -v\n")
	return []byte(tb.String()), nil
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func buildStubBundleData(p *vppBundleFixturePaths, pin vppcomp.BundlePin) ([]byte, []byte, map[string][]byte, error) {
	wrapper, err := vppBundleStubWrapperScript(p.apiSock, p.statsSock, p.stubLog)
	if err != nil {
		return nil, nil, nil, err
	}
	filesData := map[string][]byte{
		vppBundleStubEntryRel:    wrapper,
		vppBundleStubPluginRel:   []byte(vppBundleStubPluginBody),
		"plugins/dpdk_plugin.so": []byte("stub-dpdk-plugin"),
	}
	manifest := &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          actionVPPTest,
		Version:       pin.Version,
		SourceCommit:  pin.SourceCommit,
		PatchDigest:   pin.PatchDigest,
		Arch:          "amd64",
		Platform:      vppTelPoolDefault,
		Entry:         vppBundleStubEntryRel,
		PluginDir:     sectionPlugins,
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	rels := make([]string, 0, len(filesData))
	for rel := range filesData {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	for _, rel := range rels {
		content := filesData[rel]
		mode := uint32(0o600)
		if rel == vppBundleStubEntryRel {
			mode = 0o700
		}
		sum := sha256.Sum256(content)
		manifest.Files = append(manifest.Files, programbundle.ManifestFile{
			Path:   rel,
			Type:   programbundle.EntryTypeFile,
			Mode:   mode,
			Size:   int64(len(content)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		if err := tw.WriteHeader(&tar.Header{
			Name:     rel,
			Typeflag: tar.TypeReg,
			Mode:     int64(mode),
			Size:     int64(len(content)),
		}); err != nil {
			return nil, nil, nil, err
		}
		if _, err := tw.Write(content); err != nil {
			return nil, nil, nil, err
		}
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, nil, nil, err
	}
	manifestJSON = append(manifestJSON, '\n')
	if err := tw.WriteHeader(&tar.Header{
		Name:     programbundle.ManifestFileName,
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(manifestJSON)),
	}); err != nil {
		return nil, nil, nil, err
	}
	if _, err := tw.Write(manifestJSON); err != nil {
		return nil, nil, nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, nil, nil, err
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		return nil, nil, nil, err
	}
	archive := enc.EncodeAll(buf.Bytes(), nil)
	_ = enc.Close()
	return manifestJSON, archive, filesData, nil
}

func writeStubBundleToDir(dir string, manifestJSON []byte, filesData map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for rel, content := range filesData {
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		parent := filepath.Dir(dst)
		if err := os.MkdirAll(parent, 0o750); err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if rel == vppBundleStubEntryRel {
			mode = 0o700
		}
		if err := os.WriteFile(dst, content, mode); err != nil { //nolint:gosec // G306: stub VPP wrapper script requires execute permission
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, programbundle.ManifestFileName), manifestJSON, 0o600)
}

func vppBundleConfigText(enabled bool, apiSock, statsSock, pollSleep string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n\nvpp {\n")
	if enabled {
		tb.Str(" enabled true;\n").
			Str(" api-socket ").Str(apiSock).Str(";\n").
			Str(" stats { socket-path ").Str(statsSock).Str("; }\n").
			Str(" lcp { enabled false; }\n")
		if pollSleep != "" {
			tb.Str(" cpu { poll-sleep ").Str(pollSleep).Str("; }\n")
		}
	} else {
		tb.Str(" enabled false;\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func startVPPBundleZe(ctx context.Context, confPath, configText string, env []string) (*fixtureProcess, error) {
	if err := os.WriteFile(confPath, []byte(configText), 0o600); err != nil {
		return nil, fmt.Errorf("write VPP bundle fixture config: %w", err)
	}
	return startFixtureProcess(ctx, env, "ze", "start", confPath)
}

func runVPPBundleDoctorConfig(ctx context.Context, confPath string, env []string) ([]doctorConfigClaimsDiagnostic, string, error) {
	_, stdout, stderr, err := runCaptured(ctx, env, "", "ze", "doctor", "config", confPath, "|", renderJSON)
	if err != nil {
		return nil, stdout + stderr, fmt.Errorf("run ze doctor config: %w", err)
	}
	var parsed struct {
		Diagnostics []doctorConfigClaimsDiagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		return nil, stdout + stderr, fmt.Errorf("decode ze doctor config output: %w\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	if parsed.Diagnostics == nil {
		return nil, stdout + stderr, fmt.Errorf("ze doctor config output missing diagnostics array: %s", stdout)
	}
	return parsed.Diagnostics, stdout, nil
}

func findDiagnosticByCode(diags []doctorConfigClaimsDiagnostic, code string) (doctorConfigClaimsDiagnostic, bool) {
	for _, d := range diags {
		if got, ok := d["code"].(string); ok && got == code {
			return d, true
		}
	}
	return nil, false
}

func assertZeStillRunning(ze *fixtureProcess) error {
	select {
	case status := <-ze.done:
		_ = ze.exit(status)
		return fmt.Errorf("ze exited instead of staying running (%w):\n%s", status, ze.output.String())
	default:
		return nil
	}
}

func vppBundleStartDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-start takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-bstart-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	manifestJSON, _, filesData, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
	if err != nil {
		return err
	}
	if err := writeStubBundleToDir(filepath.Join(paths.folder, actionVPPTest), manifestJSON, filesData); err != nil {
		return err
	}

	env := paths.env(false)
	ze, err := startVPPBundleZe(ctx, paths.confPath, vppBundleConfigText(true, paths.apiSock, paths.statsSock, ""), env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if err := vppWaitConnected(ctx, ze, paths.stubLog); err != nil {
		return err
	}
	diags, rawOut, err := runVPPBundleDoctorConfig(ctx, paths.confPath, env)
	if err != nil {
		return err
	}
	for _, code := range []string{vppBundleCodeMissing, vppBundleCodeMismatch, vppBundleCodeDamaged} {
		if _, found := findDiagnosticByCode(diags, code); found {
			return fmt.Errorf("unexpected doctor code %s on valid bundle:\n%s", code, rawOut)
		}
	}
	_, _ = os.Stderr.WriteString("OK: bundle started VPP stub and ze connected\n")
	return nil
}

func vppBundleMissingDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-missing takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-bmiss-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	env := paths.env(false)
	ze, err := startVPPBundleZe(ctx, paths.confPath, vppBundleConfigText(true, paths.apiSock, paths.statsSock, ""), env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		return strings.Contains(ze.output.String(), vppBundleCodeMissing)
	}) {
		return fmt.Errorf("ze log did not contain %s:\n%s", vppBundleCodeMissing, ze.output.String())
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}

	diags, rawOut, err := runVPPBundleDoctorConfig(ctx, paths.confPath, env)
	if err != nil {
		return err
	}
	d, found := findDiagnosticByCode(diags, vppBundleCodeMissing)
	if !found {
		return fmt.Errorf("ze doctor did not report %s:\n%s", vppBundleCodeMissing, rawOut)
	}
	fix, _ := d["fix"].(string)
	if strings.TrimSpace(fix) == "" {
		return fmt.Errorf("%s diagnostic has empty fix:\n%s", vppBundleCodeMissing, rawOut)
	}
	_, _ = os.Stderr.WriteString("OK: missing bundle reported without stopping ze\n")
	return nil
}

func vppBundleMismatchDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-mismatch takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-bmis-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	otherPin := vppcomp.BundlePin{
		Version:      vppBundleMismatchVer,
		SourceCommit: "0000000000000000000000000000000000000000",
		PatchDigest:  strings.Repeat("a", 64),
	}
	manifestJSON, _, filesData, err := buildStubBundleData(paths, otherPin)
	if err != nil {
		return err
	}
	if err := writeStubBundleToDir(filepath.Join(paths.folder, actionVPPTest), manifestJSON, filesData); err != nil {
		return err
	}

	env := paths.env(false)
	ze, err := startVPPBundleZe(ctx, paths.confPath, vppBundleConfigText(true, paths.apiSock, paths.statsSock, ""), env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		return strings.Contains(ze.output.String(), vppBundleCodeMismatch)
	}) {
		return fmt.Errorf("ze log did not contain %s:\n%s", vppBundleCodeMismatch, ze.output.String())
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	if _, statErr := os.Stat(paths.stubLog); !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("mismatched VPP stub must not start (stat err=%w)", statErr)
	}

	diags, rawOut, err := runVPPBundleDoctorConfig(ctx, paths.confPath, env)
	if err != nil {
		return err
	}
	d, found := findDiagnosticByCode(diags, vppBundleCodeMismatch)
	if !found {
		return fmt.Errorf("ze doctor did not report %s:\n%s", vppBundleCodeMismatch, rawOut)
	}
	msg, _ := d["message"].(string)
	if !strings.Contains(msg, vppBundleMismatchVer) {
		return fmt.Errorf("mismatch message %q did not name found version %s", msg, vppBundleMismatchVer)
	}
	if !strings.Contains(msg, vppcomp.PinnedVPPVersion) {
		return fmt.Errorf("mismatch message %q did not name expected version %s", msg, vppcomp.PinnedVPPVersion)
	}
	_, _ = os.Stderr.WriteString("OK: mismatched bundle refused and both identities named\n")
	return nil
}

func vppBundleDamagedDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-damaged takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-bdmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	manifestJSON, _, filesData, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
	if err != nil {
		return err
	}
	bundleDir := filepath.Join(paths.folder, actionVPPTest)
	if err := writeStubBundleToDir(bundleDir, manifestJSON, filesData); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bundleDir, filepath.FromSlash(vppBundleStubPluginRel)), []byte("tampered"), 0o600); err != nil {
		return err
	}

	env := paths.env(false)
	ze, err := startVPPBundleZe(ctx, paths.confPath, vppBundleConfigText(true, paths.apiSock, paths.statsSock, ""), env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		return strings.Contains(ze.output.String(), vppBundleCodeDamaged)
	}) {
		return fmt.Errorf("ze log did not contain %s:\n%s", vppBundleCodeDamaged, ze.output.String())
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	if _, statErr := os.Stat(paths.stubLog); !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("damaged VPP stub must not start (stat err=%w)", statErr)
	}

	diags, rawOut, err := runVPPBundleDoctorConfig(ctx, paths.confPath, env)
	if err != nil {
		return err
	}
	d, found := findDiagnosticByCode(diags, vppBundleCodeDamaged)
	if !found {
		return fmt.Errorf("ze doctor did not report %s:\n%s", vppBundleCodeDamaged, rawOut)
	}
	msg, _ := d["message"].(string)
	if !strings.Contains(msg, vppBundleStubPluginRel) {
		return fmt.Errorf("damaged message %q did not name altered plugin %s", msg, vppBundleStubPluginRel)
	}
	_, _ = os.Stderr.WriteString("OK: damaged bundle refused and altered plugin named\n")
	return nil
}

func vppBundleUnpackDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/bundle-unpack takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-bunp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	manifestJSON, archive, _, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(paths.embedDir, programbundle.ManifestFileName), manifestJSON, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(paths.embedDir, "vpp-bundle.tar.zst"), archive, 0o600); err != nil {
		return err
	}

	env := paths.env(true)
	ze, err := startVPPBundleZe(ctx, paths.confPath, vppBundleConfigText(false, paths.apiSock, paths.statsSock, ""), env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !Poll(ctx, WaitAttempts(20, 50*time.Millisecond, 100), 50*time.Millisecond, func() bool {
		return strings.Contains(ze.output.String(), "Ze running.")
	}) {
		return fmt.Errorf("ze did not start with VPP disabled:\n%s", ze.output.String())
	}
	runtimeDir := filepath.Join(paths.folder, actionVPPTest, programbundle.RuntimeSubdir)
	if _, statErr := os.Stat(runtimeDir); !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("runtime dir %s should not exist while VPP disabled (err=%w)", runtimeDir, statErr)
	}

	// Enable VPP -> unpacks embedded bundle and starts stub (#1).
	if err := vppReloadConfig(ctx, ze, paths.confDir, vppBundleConfigText(true, paths.apiSock, paths.statsSock, "1ms"), false); err != nil {
		return err
	}
	if err := vppWaitConnectedCount(ctx, ze, paths.stubLog, 1); err != nil {
		return err
	}
	if _, statErr := os.Stat(filepath.Join(runtimeDir, programbundle.ManifestFileName)); statErr != nil {
		return fmt.Errorf("unpacked manifest missing after enable: %w", statErr)
	}

	// Corrupt one unpacked plugin file, trigger VPP restart -> repairs once and connects (#2).
	pluginPath := filepath.Clean(filepath.Join(runtimeDir, filepath.FromSlash(vppBundleStubPluginRel)))
	if err := os.WriteFile(pluginPath, []byte("tampered-once"), 0o600); err != nil {
		return err
	}
	_ = os.Remove(paths.stubLog)
	if err := vppReloadConfig(ctx, ze, paths.confDir, vppBundleConfigText(true, paths.apiSock, paths.statsSock, "2ms"), false); err != nil {
		return err
	}
	if err := vppWaitConnectedCount(ctx, ze, paths.stubLog, 2); err != nil {
		return err
	}
	repairedBytes, err := os.ReadFile(pluginPath) //nolint:gosec // G304: test fixture verifies unpacked plugin repair inside temp dir
	if err != nil {
		return err
	}
	if string(repairedBytes) != vppBundleStubPluginBody {
		return fmt.Errorf("repaired plugin contents = %q, want %q", string(repairedBytes), vppBundleStubPluginBody)
	}

	// Disable VPP -> stops stub and removes runtime directory.
	if err := vppReloadConfig(ctx, ze, paths.confDir, vppBundleConfigText(false, paths.apiSock, paths.statsSock, ""), false); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		_, err := os.Stat(runtimeDir)
		return errors.Is(err, os.ErrNotExist)
	}) {
		return fmt.Errorf("runtime dir %s was not removed after disabling VPP", runtimeDir)
	}

	_, _ = os.Stderr.WriteString("OK: embedded bundle unpacked on enable, repaired once, and removed on disable\n")
	return nil
}

func vppWaitConnectedCount(ctx context.Context, ze *fixtureProcess, logPath string, wantConnectEvents int) error {
	if err := vppWaitConnected(ctx, ze, logPath); err != nil {
		return err
	}
	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		return strings.Count(ze.output.String(), "GoVPP connected") >= wantConnectEvents
	}) {
		return fmt.Errorf("ze did not report %d GoVPP connections:\n%s", wantConnectEvents, ze.output.String())
	}
	return nil
}

func vppUnitMissingDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/unit-missing takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-umiss-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	manifestJSON, _, filesData, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
	if err != nil {
		return err
	}
	if err := writeStubBundleToDir(filepath.Join(paths.folder, actionVPPTest), manifestJSON, filesData); err != nil {
		return err
	}
	systemdRoot := filepath.Join(paths.root, "systemd-root")
	if mkErr := os.MkdirAll(systemdRoot, 0o750); mkErr != nil {
		return mkErr
	}

	env := miscEnvironment(map[string]string{
		envConfigDir:               paths.confDir,
		vppEnvXDGDataHome:          paths.confDir,
		vppEnvZeFolder:             paths.folder,
		vppEnvTestRunDir:           paths.runDir,
		vppEnvTestSystemd:          vppSystemdModeOn,
		"ZE_TEST_VPP_SYSTEMD_ROOT": systemdRoot,
		envLogVPP:                  logLevelInfo,
		envLogBGP:                  logLevelWarn,
	})
	ze, err := startVPPBundleZe(ctx, paths.confPath, vppBundleConfigText(true, paths.apiSock, paths.statsSock, ""), env)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !Poll(ctx, WaitAttempts(20, 100*time.Millisecond, 100), 100*time.Millisecond, func() bool {
		out := ze.output.String()
		return strings.Contains(out, "Ze running.") && strings.Contains(out, vppUnitCodeMissing)
	}) {
		return fmt.Errorf("ze did not stay up and report %s:\n%s", vppUnitCodeMissing, ze.output.String())
	}
	if err := assertZeStillRunning(ze); err != nil {
		return err
	}
	if _, statErr := os.Stat(paths.stubLog); !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("VPP stub must not start without ze-vpp@.service (stat err=%w)", statErr)
	}

	diags, rawOut, err := runVPPBundleDoctorConfig(ctx, paths.confPath, env)
	if err != nil {
		return err
	}
	d, found := findDiagnosticByCode(diags, vppUnitCodeMissing)
	if !found {
		return fmt.Errorf("ze doctor did not report %s:\n%s", vppUnitCodeMissing, rawOut)
	}
	fix, _ := d["fix"].(string)
	if !strings.Contains(fix, vppUnitMissingFixCommand) {
		return fmt.Errorf("%s diagnostic fix %q does not contain %q", vppUnitCodeMissing, fix, vppUnitMissingFixCommand)
	}
	_, _ = os.Stderr.WriteString("OK: missing ze-vpp@.service reported with sudo ze install systemd fix while ze stayed up\n")
	return nil
}
