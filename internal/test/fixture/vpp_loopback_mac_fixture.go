// Design: docs/research/vpp-deployment-reference.md -- VPP loopback MAC derivation, override, and restore functional fixture.
// Related: register_vpp_loopback_mac.go -- registers vpp/vpp-loopback-mac.

package fixture

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	vppLoopbackMACDriverName  = "vpp/vpp-loopback-mac"
	vppLoopbackMACMachineID   = "ze-ci-vpp-loopback-mac-node-a"
	vppLoopbackMACDomain      = "ze:vpp:loopback-mac:v1"
	vppLoopbackMACLo0         = "lo0"
	vppLoopbackMACLo1         = "lo1"
	vppLoopbackMACOverride    = "02:aa:bb:cc:dd:ee"
	vppLoopbackMACVPPDefault0 = "de:ad:00:00:00:00"
	vppLoopbackMACVPPDefault1 = "de:ad:00:00:00:01"

	vppLoopbackMACMsgSetMAC    = "sw_interface_set_mac_address"
	vppLoopbackMACMsgTagAddDel = "sw_interface_tag_add_del"
	vppLoopbackMACFieldIndex   = "sw_if_index"
	vppLoopbackMACFieldMAC     = "mac_address"
	vppLoopbackMACFieldTag     = "tag"
	vppLoopbackMACRowKey       = "interfaces"
	vppLoopbackMACFieldMACAddr = "mac-address"
	vppLoopbackMACShowCmd      = "show interface | json"
	vppLoopbackMACStubDeadline = 120
	vppLoopbackMACPollDelay    = 100 * time.Millisecond
	vppLoopbackMACCLIPollDelay = 200 * time.Millisecond
)

// vppLoopbackMACSetEntry records one sw_interface_set_mac_address stub log entry.
type vppLoopbackMACSetEntry struct {
	swIfIndex float64
	mac       string
}

// vppLoopbackMACEvidence summarizes loopback creation, tagging, and MAC updates
// read from the VPP stub JSONL log.
type vppLoopbackMACEvidence struct {
	createCount int
	createByIdx map[float64]string
	indexByName map[string]float64
	setMACs     []vppLoopbackMACSetEntry
}

// vppLoopbackMACDerived computes the expected IEEE 802 locally-administered
// unicast MAC for (machineID, name) independently of ifacevpp.
func vppLoopbackMACDerived(machineID, name string) string {
	var input textbuf.Buffer
	input.Str(vppLoopbackMACDomain).Byte(0).Str(machineID).Byte(0).Str(name)
	sum := sha256.Sum256(input.Bytes())
	var mac [6]byte
	copy(mac[:], sum[:6])
	mac[0] = (mac[0] | 0x02) &^ 0x01
	return net.HardwareAddr(mac[:]).String()
}

// vppLoopbackMACConfig renders the VPP + SSH daemon configuration with lo0
// (always derived MAC) and lo1 (optional explicit mac { address } override).
func vppLoopbackMACConfig(socket string, sshPort int, lo1Override string) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tauthentication {\n\t\tuser ").Str(vppBatchingAdminUser).Str(" {\n\t\t\tpassword \"").
		Str(lsTestPasswordHash).Str("\";\n\t\t\tprofile [ admin ];\n\t\t}\n\t}\n}\n").
		Str("environment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip ").
		Str(addrLoopback).Str(";\n\t\t\tport ").Int(int64(sshPort)).Str(";\n\t\t}\n\t}\n}\n").
		Str("bgp {\n\trouter-id 10.0.0.1;\n\tsession { asn { local 65533; } }\n}\n").
		Str("vpp {\n\tenabled true;\n\texternal true;\n\tapi-socket ").Str(socket).Str(";\n\tlcp { enabled false; }\n}\n").
		Str("interface {\n\tbackend vpp;\n\tdummy ").Str(vppLoopbackMACLo0).Str(" { }\n\tdummy ").Str(vppLoopbackMACLo1).Str(" {")
	if lo1Override == "" {
		tb.Byte(' ')
	} else {
		tb.Str("\n\t\tmac { address ").Str(lo1Override).Str("; }\n\t")
	}
	tb.Str("}\n}\n")
	return tb.String()
}

// vppLoopbackMACWriteConfigAtomic publishes content to path via temp file and
// atomic rename so a SIGHUP reader never observes a truncated file.
func vppLoopbackMACWriteConfigAtomic(path, content string) error {
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write staging config %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename config %s: %w", path, err)
	}
	return nil
}

// vppLoopbackMACReadEvidence decodes create_loopback, sw_interface_tag_add_del,
// and sw_interface_set_mac_address records from the VPP stub JSONL log.
func vppLoopbackMACReadEvidence(logPath string) (vppLoopbackMACEvidence, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return vppLoopbackMACEvidence{}, err
	}
	ev := vppLoopbackMACEvidence{
		createByIdx: make(map[float64]string),
		indexByName: make(map[string]float64),
	}
	for _, entry := range entries {
		switch entry.Message {
		case vppMsgCreateLoopback:
			ev.createCount++
			idx, okIdx := entry.Fields[vppLoopbackMACFieldIndex].(float64)
			mac, okMAC := entry.Fields[vppLoopbackMACFieldMAC].(string)
			if okIdx {
				if okMAC {
					ev.createByIdx[idx] = mac
				}
			}
		case vppLoopbackMACMsgTagAddDel:
			idx, okIdx := entry.Fields[vppLoopbackMACFieldIndex].(float64)
			tag, okTag := entry.Fields[vppLoopbackMACFieldTag].(string)
			if !okIdx {
				continue
			}
			if !okTag {
				continue
			}
			name, okPrefix := strings.CutPrefix(strings.TrimRight(tag, "\x00"), "ze:")
			if okPrefix {
				ev.indexByName[name] = idx
			}
		case vppLoopbackMACMsgSetMAC:
			idx, okIdx := entry.Fields[vppLoopbackMACFieldIndex].(float64)
			mac, okMAC := entry.Fields[vppLoopbackMACFieldMAC].(string)
			if okIdx {
				if okMAC {
					ev.setMACs = append(ev.setMACs, vppLoopbackMACSetEntry{swIfIndex: idx, mac: mac})
				}
			}
		}
	}
	return ev, nil
}

// vppLoopbackMACQueryInterfaces queries `show interface | json` over SSH and
// returns a map from interface name to reported mac-address.
func vppLoopbackMACQueryInterfaces(ctx context.Context, cliEnv []string) (map[string]string, error) {
	code, stdout, stderr, err := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", vppLoopbackMACShowCmd)
	if err != nil {
		return nil, fmt.Errorf("run %s: %w", vppLoopbackMACShowCmd, err)
	}
	if code != 0 {
		return nil, fmt.Errorf("%s exited %d: %s", vppLoopbackMACShowCmd, code, strings.TrimSpace(stderr))
	}
	rows, err := wedgedRows(stdout, vppLoopbackMACRowKey)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", vppLoopbackMACShowCmd, err)
	}
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		name, okName := row[fieldName].(string)
		if !okName {
			continue
		}
		mac, _ := row[vppLoopbackMACFieldMACAddr].(string)
		result[name] = mac
	}
	return result, nil
}

// vppLoopbackMACAwaitShow polls `show interface | json` until both lo0 and lo1
// appear with the expected MAC addresses.
func vppLoopbackMACAwaitShow(ctx context.Context, cliEnv []string, wantLo0, wantLo1 string) error {
	var last map[string]string
	var lastErr error
	matched := Poll(ctx, WaitAttempts(25, vppLoopbackMACCLIPollDelay, 100), vppLoopbackMACCLIPollDelay, func() bool {
		got, err := vppLoopbackMACQueryInterfaces(ctx, cliEnv)
		if err != nil {
			lastErr = err
			return false
		}
		lastErr = nil
		last = got
		if got[vppLoopbackMACLo0] != wantLo0 {
			return false
		}
		return got[vppLoopbackMACLo1] == wantLo1
	})
	if matched {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("show interface never answered: %w", lastErr)
	}
	return fmt.Errorf("show interface reported %v, want %s=%s %s=%s", last, vppLoopbackMACLo0, wantLo0, vppLoopbackMACLo1, wantLo1)
}

// vppLoopbackMACDriver proves spec-vpp-loopback-mac AC-8 end to end:
//   - Seeds meta/instance/machine-id in the DUT's disk store.
//   - Starts le test vpp stub and ze with dummy lo0 (derived MAC) and dummy lo1
//     (explicit mac { address 02:aa:bb:cc:dd:ee; }).
//   - Verifies create_loopback and `show interface | json` report the exact
//     derived MAC on lo0 (not de:ad:00:00:00:00) and 02:aa:bb:cc:dd:ee on lo1.
//   - Rewrites config removing mac { address } on lo1, sends SIGHUP, and
//     verifies sw_interface_set_mac_address and `show interface | json` restore
//     lo1 to its exact derived MAC.
func vppLoopbackMACDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: " + vppLoopbackMACDriverName + " <ssh-port>")
	}
	sshPort, err := parsePort(args, 0)
	if err != nil {
		return fmt.Errorf("SSH port: %w", err)
	}

	wantLo0 := vppLoopbackMACDerived(vppLoopbackMACMachineID, vppLoopbackMACLo0)
	wantLo1 := vppLoopbackMACDerived(vppLoopbackMACMachineID, vppLoopbackMACLo1)
	if wantLo0 == vppLoopbackMACVPPDefault0 {
		return fmt.Errorf("derived MAC for %s unexpectedly matched VPP default %s", vppLoopbackMACLo0, vppLoopbackMACVPPDefault0)
	}
	if wantLo1 == vppLoopbackMACVPPDefault1 {
		return fmt.Errorf("derived MAC for %s unexpectedly matched VPP default %s", vppLoopbackMACLo1, vppLoopbackMACVPPDefault1)
	}

	dir, socket, logPath, err := vppWorkPaths("vpp-loopback-mac-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	diskEnv := daemonEnvironment(os.Environ(), dir, daemonStoreDisk)
	seeded, err := createDaemonStorePopulated(diskEnv, dir, func(store storage.Storage) error {
		return store.WriteFile(zefs.KeyMachineID.Pattern, []byte(vppLoopbackMACMachineID), 0o600)
	})
	if err != nil {
		return fmt.Errorf("seed disk store with %s: %w", zefs.KeyMachineID.Pattern, err)
	}
	if err := seeded.Close(); err != nil {
		return fmt.Errorf("close seeded disk store: %w", err)
	}

	configPath := filepath.Join(dir, "vpp.conf")
	if err := vppLoopbackMACWriteConfigAtomic(configPath, vppLoopbackMACConfig(socket, sshPort, vppLoopbackMACOverride)); err != nil {
		return err
	}

	stub, err := startVPPStub(ctx, socket, logPath, vppLoopbackMACStubDeadline)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(stub, 2*time.Second)
	if !waitForFile(ctx, socket, WaitAttempts(15, 50*time.Millisecond, 100), 50*time.Millisecond) {
		return errors.New("VPP stub socket did not appear")
	}

	readyFile := filepath.Join(dir, "daemon.ready")
	daemonEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome:    dir,
		envReadyFile:         readyFile,
		envLogVPP:            logLevelInfo,
		envLogInterface:      logLevelInfo,
		envLogBGP:            logLevelWarn,
		envSSHPasswordDotted: valueTestPassword,
	})
	ze, err := startFixtureProcess(ctx, daemonEnv, "ze", "start", configPath)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(ze, 3*time.Second)

	if !waitForFile(ctx, readyFile, WaitAttempts(25, vppLoopbackMACPollDelay, 150), vppLoopbackMACPollDelay) {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("ze did not write ready file %s", readyFile)
	}

	var scanErr error
	var ev vppLoopbackMACEvidence
	initialReady := Poll(ctx, WaitAttempts(25, vppLoopbackMACPollDelay, 150), vppLoopbackMACPollDelay, func() bool {
		ev, scanErr = vppLoopbackMACReadEvidence(logPath)
		if scanErr != nil {
			return true
		}
		if _, hasLo0 := ev.indexByName[vppLoopbackMACLo0]; !hasLo0 {
			return false
		}
		if _, hasLo1 := ev.indexByName[vppLoopbackMACLo1]; !hasLo1 {
			return false
		}
		return len(ev.setMACs) >= 1
	})
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return scanErr
	}
	if !initialReady {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("VPP stub never observed both loopbacks and initial override (creates=%d tags=%v setMACs=%+v)",
			ev.createCount, ev.indexByName, ev.setMACs)
	}

	lo0Idx := ev.indexByName[vppLoopbackMACLo0]
	lo1Idx := ev.indexByName[vppLoopbackMACLo1]
	if got := ev.createByIdx[lo0Idx]; got != wantLo0 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("create_loopback for %s (sw_if_index=%v) sent mac=%q, want derived %q", vppLoopbackMACLo0, lo0Idx, got, wantLo0)
	}
	if got := ev.createByIdx[lo1Idx]; got != wantLo1 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("create_loopback for %s (sw_if_index=%v) sent mac=%q, want derived %q", vppLoopbackMACLo1, lo1Idx, got, wantLo1)
	}
	if ev.setMACs[0].swIfIndex != lo1Idx {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("initial sw_interface_set_mac_address targeted sw_if_index=%v, want %s (%v)", ev.setMACs[0].swIfIndex, vppLoopbackMACLo1, lo1Idx)
	}
	if ev.setMACs[0].mac != vppLoopbackMACOverride {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("initial sw_interface_set_mac_address sent mac=%q, want override %q", ev.setMACs[0].mac, vppLoopbackMACOverride)
	}

	cliEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome:    dir,
		envSSHHost:           addrLoopback,
		envSSHPort:           strconv.Itoa(sshPort),
		envSSHUsername:       vppBatchingAdminUser,
		envSSHPasswordDotted: valueTestPassword,
	})
	if err := vppLoopbackMACAwaitShow(ctx, cliEnv, wantLo0, vppLoopbackMACOverride); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("before reload: %w", err)
	}

	// Remove explicit mac { address } on lo1 and reload via SIGHUP.
	if err := vppLoopbackMACWriteConfigAtomic(configPath, vppLoopbackMACConfig(socket, sshPort, "")); err != nil {
		return err
	}
	reloadFrom := len(ze.output.String())
	if err := ze.command.Process.Signal(syscall.SIGHUP); err != nil {
		return fmt.Errorf("send SIGHUP to ze: %w", err)
	}
	var reloadOut string
	reloadCompleted := false
	reloadEnded := Poll(ctx, WaitAttempts(25, vppLoopbackMACPollDelay, 150), vppLoopbackMACPollDelay, func() bool {
		reloadOut = ze.output.String()[reloadFrom:]
		if strings.Contains(reloadOut, plugin16ReloadCompleted) {
			reloadCompleted = true
			return true
		}
		return strings.Contains(reloadOut, plugin16ReloadFailed)
	})
	if !reloadEnded {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("SIGHUP reload removing lo1 mac override never completed")
	}
	if !reloadCompleted {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("SIGHUP reload removing lo1 mac override failed: %s", reloadOut)
	}

	afterEv, err := vppLoopbackMACReadEvidence(logPath)
	if err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}
	if afterEv.createCount != 2 {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("create_loopback count after reload = %d, want 2 (no duplicate loopback create)", afterEv.createCount)
	}
	restoredLogged := false
	for _, entry := range afterEv.setMACs[1:] {
		if entry.swIfIndex == lo1Idx {
			if entry.mac == wantLo1 {
				restoredLogged = true
				break
			}
		}
	}
	if !restoredLogged {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("stub log missing sw_interface_set_mac_address restore for %s (sw_if_index=%v mac=%q): got %+v",
			vppLoopbackMACLo1, lo1Idx, wantLo1, afterEv.setMACs)
	}

	if err := vppLoopbackMACAwaitShow(ctx, cliEnv, wantLo0, wantLo1); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("after reload: %w", err)
	}

	var ok textbuf.Buffer
	return ok.Str("OK: VPP loopback MAC derived (").Str(vppLoopbackMACLo0).Byte('=').Str(wantLo0).
		Str("), overridden (").Str(vppLoopbackMACLo1).Byte('=').Str(vppLoopbackMACOverride).
		Str("), and restored across reload (").Str(vppLoopbackMACLo1).Byte('=').Str(wantLo1).
		Str(")\n").StdErr()
}
