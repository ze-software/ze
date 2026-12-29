// Design: docs/research/vpp-deployment-reference.md -- VPP start-method detection and removed external leaf refusal fixture
// Related: register_vpp_mpls_forwarding_show.go -- SSH CLI login config and credentials
// Related: ui_fixture_external_yang_save.go -- sessionLogin and commit line helpers
// Related: vpp_stub_bundle_helper.go -- installVPPStubBundle managed VPP stub bundle

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func init() {
	Register("vpp/vpp-start-method-refused", vppStartMethodRefused)
}

// vppStartMethodRefused proves two Phase 1 VPP start-method refusal paths:
//  1. `ze config validate -` refuses the removed `vpp { external true; }` leaf
//     with the exact headline and fix naming the deleted line.
//  2. On a host with `ZE_TEST_VPP_SYSTEMD=on` and an empty systemd unit root,
//     a live SSH commit enabling `vpp { enabled true; }` is refused with a
//     diagnostic naming `ze-vpp@.service` and `sudo ze install systemd`, while
//     the running daemon stays healthy on `vpp { enabled false; }`.
func vppStartMethodRefused(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp/vpp-start-method-refused takes no arguments")
	}
	if err := checkVPPExternalLeafRefused(ctx); err != nil {
		return err
	}
	if err := checkVPPSystemdUnitMissingRefused(ctx); err != nil {
		return err
	}
	return importSay("refused removed external leaf and missing ze-vpp@.service unit cleanly")
}

func checkVPPExternalLeafRefused(ctx context.Context) error {
	valDir, err := os.MkdirTemp("", "vpp-ext-refused-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(valDir) //nolint:errcheck // fixture scratch directory cleanup

	valEnv := childEnvironment(daemonEnvironment(os.Environ(), valDir, daemonStoreMemory), map[string]string{
		vppEnvXDGDataHome: valDir,
	})
	refusedCfg := "environment {\n}\nbgp { router-id 10.0.0.1; session { asn { local 65533; } } }\nvpp { enabled true; external true; }\n"
	code, stdout, stderr, runErr := runCaptured(ctx, valEnv, refusedCfg, "ze", argConfig, "validate", "-")
	if runErr != nil {
		return fmt.Errorf("ze config validate external leaf: %w", runErr)
	}
	combined := stdout + "\n" + stderr
	if code == 0 {
		return fmt.Errorf("ze config validate accepted removed vpp external leaf: %s", combined)
	}
	const wantHeadline = "external is no longer a leaf of vpp: Ze starts VPP itself."
	const wantFix = "Delete the external line from the vpp block, then run ze config validate"
	if !strings.Contains(combined, wantHeadline) {
		return fmt.Errorf("ze config validate refusal missing %q: %s", wantHeadline, combined)
	}
	if !strings.Contains(combined, wantFix) {
		return fmt.Errorf("ze config validate refusal missing %q: %s", wantFix, combined)
	}
	return nil
}

func checkVPPSystemdUnitMissingRefused(ctx context.Context) error {
	dir, socket, stubLog, err := vppWorkPaths("vpp-systemd-refused-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch directory cleanup

	systemdRoot, err := os.MkdirTemp("", "vpp-systemd-root-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(systemdRoot) //nolint:errcheck // empty systemd root cleanup

	bundle, err := installVPPStubBundle(dir, socket, "", stubLog, 60, false)
	if err != nil {
		return err
	}
	defer bundle.stopRunningStub(false)

	loginCfg, err := vppForwardingShowLogin(ctx)
	if err != nil {
		return err
	}

	var cfg textbuf.Buffer
	cfg.Str("environment {\n}\n").
		Str("bgp { router-id 10.0.0.1; session { asn { local 65533; } } }\n").
		Str("vpp { enabled false; }\n").
		Str(loginCfg)

	configPath := filepath.Join(dir, "ze.conf")
	if err := os.WriteFile(configPath, []byte(cfg.String()), 0o600); err != nil {
		return fmt.Errorf("write config %s: %w", configPath, err)
	}

	diskEnv := daemonEnvironment(os.Environ(), dir, daemonStoreDisk)
	initEnv := childEnvironment(diskEnv, map[string]string{vppEnvXDGDataHome: dir})
	initInput := vppForwardingShowUser + "\n" + valueSecret + "\n127.0.0.1\n2222\n\n"
	if code, stdout, stderr, runErr := runCaptured(ctx, initEnv, initInput, "ze", argInit); runErr != nil {
		return fmt.Errorf("ze init: %w", runErr)
	} else if code != 0 {
		return fmt.Errorf("ze init exited %d: %s%s", code, stdout, stderr)
	}

	storeCfgName, err := resolveVPPTelStoreConfigName(dir)
	if err != nil {
		return err
	}
	if code, stdout, stderr, runErr := runCaptured(ctx, initEnv, "", "ze", argConfig, "import", "--yes", "--name", storeCfgName, configPath); runErr != nil {
		return fmt.Errorf("ze config import: %w", runErr)
	} else if code != 0 {
		return fmt.Errorf("ze config import exited %d: %s%s", code, stdout, stderr)
	}

	readyFile := filepath.Join(dir, "daemon.ready")
	sshAddrFile := filepath.Join(dir, "ssh.addr")
	daemonEnv := childEnvironment(diskEnv, vppBundleZeEnv(bundle, map[string]string{
		vppEnvXDGDataHome:          dir,
		envSSHEphemeral:            sshAddrFile,
		envReadyFile:               readyFile,
		vppEnvTestSystemd:          vppSystemdModeOn,
		"ZE_TEST_VPP_SYSTEMD_ROOT": systemdRoot,
		envLogVPP:                  logLevelInfo,
		envLogBGP:                  logLevelWarn,
	}))
	ze, err := startFixtureProcess(ctx, daemonEnv, "ze", "start")
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 5*time.Second)

	for _, file := range []string{readyFile, sshAddrFile} {
		if !waitForFile(ctx, file, WaitAttempts(30, 100*time.Millisecond, 250), 100*time.Millisecond) {
			return fmt.Errorf("ze did not write %s (output=%s)", file, ze.output.String())
		}
	}

	rawAddr, err := os.ReadFile(sshAddrFile) //nolint:gosec // fixture-owned ephemeral SSH address file
	if err != nil {
		return err
	}
	sshHost, sshPort, err := net.SplitHostPort(strings.TrimSpace(string(rawAddr)))
	if err != nil {
		return fmt.Errorf("parse ssh address %q: %w", rawAddr, err)
	}

	account := login{port: sshPort, user: vppForwardingShowUser, password: valueSecret}
	if err := submitVPPEnableOverSSHExpectRefusal(ctx, account); err != nil {
		return err
	}

	cliEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome: dir,
		envSSHHost:        sshHost,
		envSSHPort:        sshPort,
		envSSHUsername:    vppForwardingShowUser,
		envSSHPassword:    valueSecret,
	})
	code, stdout, stderr, runErr := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", vppTelCmdShowVPPJSON)
	if runErr != nil {
		return fmt.Errorf("daemon unhealthy after refused VPP commit: %w (%s)", runErr, stderr)
	}
	if code != 0 {
		return fmt.Errorf("show vpp exited %d after refused commit: %s%s", code, stdout, stderr)
	}
	payload, err := decodeShowVPPPayload(stdout)
	if err != nil {
		return err
	}
	if payload.Enabled {
		return fmt.Errorf("show vpp enabled = true after refused commit, want false: %+v", payload)
	}
	if payload.StartMethod != "" {
		return fmt.Errorf("show vpp start-method = %q after refused commit, want empty", payload.StartMethod)
	}
	return nil
}

func submitVPPEnableOverSSHExpectRefusal(ctx context.Context, account login) error {
	terminal, err := sessionLogin(ctx, account, sshclient.CLIModeEdit, sessionEditPrompt)
	if err != nil {
		return err
	}
	defer terminal.close()

	if _, err := terminal.typeAndPress(ctx, "set vpp enabled true", "true", "\r"); err != nil {
		return err
	}
	beforeCommit := len(terminal.transcript)
	if _, err := terminal.typeAndPress(ctx, externalYANGCommitLine, externalYANGCommitEcho, "\r"); err != nil {
		return err
	}
	return terminal.readUntil(ctx, func(seen string) bool {
		plain := strings.Join(strings.Fields(displayFillANSI.ReplaceAllString(seen[beforeCommit:], "")), " ")
		if !strings.Contains(plain, "ze-vpp@.service") {
			return false
		}
		return strings.Contains(plain, "sudo ze install systemd")
	}, "live commit enabling VPP without ze-vpp@.service did not refuse with systemd install hint")
}
