// Design: docs/research/vpp-deployment-reference.md -- stub bundle functional fixtures for start, missing, mismatch and damaged.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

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

	vppBundleStubEntryRel  = "bin/vpp"
	vppBundleStubPluginRel = vppStubPluginDir + "/acl_plugin.so"
	vppBundleMismatchVer   = "25.10"
	vppSystemdModeOff      = "off"
)

func init() {
	Register("vpp/bundle-start", vppBundleStartDriver)
	Register("vpp/bundle-missing", vppBundleMissingDriver)
	Register("vpp/bundle-mismatch", vppBundleMismatchDriver)
	Register("vpp/bundle-damaged", vppBundleDamagedDriver)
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
		Str(" --deadline 25 -v").Str(vppStubModuleArgs([]string{vppStubEngine}, []string{vppStubDriver})).Byte('\n')
	return []byte(tb.String()), nil
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// buildStubBundleData answers the manifest and the files of a stub bundle that
// claims to be the VPP of pin.
func buildStubBundleData(p *vppBundleFixturePaths, pin vppcomp.BundlePin) ([]byte, map[string][]byte, error) {
	wrapper, err := vppBundleStubWrapperScript(p.apiSock, p.statsSock, p.stubLog)
	if err != nil {
		return nil, nil, err
	}
	filesData := vppStubBundleFiles(wrapper, []string{vppStubEngine}, []string{vppStubDriver})
	manifestJSON, err := buildVPPStubBundleManifest(pin, filesData)
	if err != nil {
		return nil, nil, err
	}
	return manifestJSON, filesData, nil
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

	manifestJSON, filesData, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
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
	manifestJSON, filesData, err := buildStubBundleData(paths, otherPin)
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

	manifestJSON, filesData, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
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

func vppUnitMissingDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/unit-missing takes no arguments")
	}
	paths, err := newVPPBundleFixturePaths("vpp-umiss-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(paths.root) //nolint:errcheck // fixture cleanup

	manifestJSON, filesData, err := buildStubBundleData(paths, vppcomp.PinnedBundleIdentity())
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
