// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB LFA/TI-LFA backup functional fixture
// Related: register_vpp_fib_lfa_backup.go -- registers vpp/vpp-fib-lfa-backup and vpp/vpp-fib-lfa-backup-observer
// Related: misc_fixture_vpp.go -- shared VPP stub, ze launcher, and stub log helpers

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	vppLFABackupObserverPlugin = "vpp-lfa-backup-observer"
	vppLFABackupConnectedNet   = "10.0.0.0/24"
	vppLFABackupDummyCIDR      = "10.0.0.2/24"
	vppLFABackupPrefix         = "10.20.0.0/24"
	vppLFABackupPrimaryNH      = "10.0.0.11"
	vppLFABackupBackupNH       = "10.0.0.12"
	vppLFABackupFieldPref      = "preference"
	vppLFABackupOKLine         = "OK: fib-vpp programmed primary preference=0 and backup preference=1 with repair labels, then updated atomically to 1-path"
	vppLFABackupPollDelay      = 100 * time.Millisecond
)

var vppLFABackupRepairLabels = []uint32{16010, 24003}

type vppLFABackupPath struct {
	nextHop    string
	preference int
	pathType   string
	labels     []uint32
}

type vppLFABackupEvidence struct {
	withBackupIdx int
	onePathIdx    int
	deleteBetween bool
}

// vppFIBLFABackupConfig renders the daemon configuration for the AC-12 VPP
// LFA/TI-LFA backup stub test. Dummy vpp-lfa0 supplies the 10.0.0.0/24
// connected cover for both primary (10.0.0.11) and backup (10.0.0.12) next hops.
func vppFIBLFABackupConfig(socket, logPath string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint ").Str(vppLFABackupObserverPlugin).Str(" {\n").
		Str("\t\texternal {\n").
		Str("\t\t\trun \"le test fixture vpp/vpp-fib-lfa-backup-observer ").Str(logPath).Str("\";\n").
		Str("\t\t}\n").
		Str("\t\tencoding json;\n").
		Str("\t}\n").
		Str("\tendpoint rib {\n").
		Str("\t\tinternal rib;\n").
		Str("\t}\n").
		Str("}\n").
		Str("vpp {\n").
		Str("\tenabled true;\n").
		Str("\texternal true;\n").
		Str("\tapi-socket ").Str(socket).Str(";\n").
		Str("\tlcp { enabled false; }\n").
		Str("}\n").
		Str("connected {}\n").
		Str("interface {\n").
		Str("\tbackend vpp;\n").
		Str("\tdummy vpp-lfa0 {\n").
		Str("\t\tunit 0 {\n").
		Str("\t\t\tipv4 { address [ ").Str(vppLFABackupDummyCIDR).Str(" ]; }\n").
		Str("\t\t}\n").
		Str("\t}\n").
		Str("}\n").
		Str("fib {\n").
		Str("\tvpp {}\n").
		Str("}\n")
	return tb.String()
}

func vppFIBLFABackupDriver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("vpp-fib-lfa-backup fixture takes no arguments")
	}
	dir, socket, logPath, err := vppWorkPaths("vpp-lfa-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	stub, err := startStrictVPPStub(ctx, socket, logPath, 40)
	if err != nil {
		return err
	}
	stubStopped := false
	defer func() {
		if !stubStopped {
			stopFixtureProcess(stub, 2*time.Second)
		}
	}()

	ze, err := startVPPZe(ctx, vppFIBLFABackupConfig(socket, logPath), map[string]string{
		envConfigDir: dir,
		envLogVPP:    logLevelInfo,
		envLogFIBVPP: logLevelDebug,
	})
	if err != nil {
		return err
	}

	if err := waitFixtureProcess(ctx, ze, 25*time.Second); err != nil {
		stopFixtureProcess(ze, 3*time.Second)
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("ze did not exit cleanly within 25s: %w", err)
	}
	if err := stopStrictVPPStub(stub, logPath); err != nil {
		return err
	}
	stubStopped = true

	if !strings.Contains(ze.output.String(), vppLFABackupOKLine) {
		dumpVPPFailureEvidence(ze, logPath)
		return errors.New("vpp-fib-lfa-backup observer did not confirm backup install and atomic 1-path update")
	}
	return nil
}

func vppFIBLFABackupObserverDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("vpp-fib-lfa-backup-observer requires the VPP stub log path")
	}
	logPath := args[0]
	return Observe(ctx, vppLFABackupObserverPlugin, &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		return vppFIBLFABackupScenario(ctx, p, logPath)
	})
}

func vppFIBLFABackupScenario(ctx context.Context, p *sdk.Plugin, logPath string) error {
	if err := waitVPPLFABackupReady(ctx, p); err != nil {
		return err
	}

	withBackup := rpc.RouteInstallEntry{
		TableID:            networkinstance.DefaultTableID,
		Protocol:           protocolOSPF,
		AFI:                1,
		SAFI:               1,
		Prefix:             vppLFABackupPrefix,
		Instance:           1,
		NextHop:            vppLFABackupPrimaryNH,
		Metric:             10,
		RouteType:          uint8(sysribevents.RouteTypeUnicast),
		BackupNextHop:      vppLFABackupBackupNH,
		BackupRepairLabels: slices.Clone(vppLFABackupRepairLabels),
	}
	if err := sysribInstall(ctx, p, withBackup); err != nil {
		return err
	}

	withBackupIdx, err := waitVPPLFABackupInstalled(ctx, logPath)
	if err != nil {
		return err
	}

	withoutBackup := rpc.RouteInstallEntry{
		TableID:   networkinstance.DefaultTableID,
		Protocol:  protocolOSPF,
		AFI:       1,
		SAFI:      1,
		Prefix:    vppLFABackupPrefix,
		Instance:  1,
		NextHop:   vppLFABackupPrimaryNH,
		Metric:    10,
		RouteType: uint8(sysribevents.RouteTypeUnicast),
	}
	if err := sysribInstall(ctx, p, withoutBackup); err != nil {
		return err
	}

	evidence, err := waitVPPLFABackupRemoved(ctx, logPath, withBackupIdx)
	if err != nil {
		return err
	}
	if evidence.deleteBetween {
		return fmt.Errorf("AC-12 violation: stub logged is_add=false withdraw for %s between backup install (entry %d) and 1-path update (entry %d)",
			vppLFABackupPrefix, evidence.withBackupIdx, evidence.onePathIdx)
	}

	var ok textbuf.Buffer
	ok.Str(vppLFABackupOKLine).Byte('\n')
	return ok.StdErr()
}

func waitVPPLFABackupReady(ctx context.Context, p *sdk.Plugin) error {
	if !Poll(ctx, WaitAttempts(40, vppLFABackupPollDelay, 60), vppLFABackupPollDelay, func() bool {
		return fixture06DispatchDone(ctx, p, "show fib vpp") == nil
	}) {
		return errors.New("fib-vpp writer did not become ready")
	}
	if !Poll(ctx, WaitAttempts(40, vppLFABackupPollDelay, 60), vppLFABackupPollDelay, func() bool {
		held, err := ribHolds(ctx, p, vppLFABackupConnectedNet)
		return err == nil && held
	}) {
		return fmt.Errorf("connected cover %s did not appear in sysrib", vppLFABackupConnectedNet)
	}
	return nil
}

func waitVPPLFABackupInstalled(ctx context.Context, logPath string) (int, error) {
	var evidence vppLFABackupEvidence
	var scanErr error
	found := Poll(ctx, WaitAttempts(60, vppLFABackupPollDelay, 120), vppLFABackupPollDelay, func() bool {
		evidence, scanErr = readVPPLFABackupEvidence(logPath, 0)
		if scanErr != nil {
			return true
		}
		return evidence.withBackupIdx > 0
	})
	if scanErr != nil {
		return 0, scanErr
	}
	if !found {
		return 0, fmt.Errorf("stub did not log 2-path primary+backup ip_route_add_del_v2 for %s", vppLFABackupPrefix)
	}
	return evidence.withBackupIdx, nil
}

func waitVPPLFABackupRemoved(ctx context.Context, logPath string, afterEntry int) (vppLFABackupEvidence, error) {
	var evidence vppLFABackupEvidence
	var scanErr error
	found := Poll(ctx, WaitAttempts(60, vppLFABackupPollDelay, 120), vppLFABackupPollDelay, func() bool {
		evidence, scanErr = readVPPLFABackupEvidence(logPath, afterEntry)
		if scanErr != nil {
			return true
		}
		return evidence.onePathIdx > afterEntry
	})
	if scanErr != nil {
		return vppLFABackupEvidence{}, scanErr
	}
	if !found {
		return vppLFABackupEvidence{}, fmt.Errorf("stub did not log atomic 1-path update for %s after entry %d",
			vppLFABackupPrefix, afterEntry)
	}
	return evidence, nil
}

func readVPPLFABackupEvidence(logPath string, afterEntry int) (vppLFABackupEvidence, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return vppLFABackupEvidence{}, err
	}
	evidence := vppLFABackupEvidence{withBackupIdx: afterEntry}
	for idx, entry := range entries {
		entryNum := idx + 1
		if entry.Message != vppMsgIPRouteAddDelV2 {
			continue
		}
		prefix, _ := entry.Fields[vppStubFieldPrefix].(string)
		if prefix != vppLFABackupPrefix {
			continue
		}
		isAdd, ok := vppBoolField(entry, vppStubFieldIsAdd)
		if !ok {
			continue
		}
		if afterEntry == 0 {
			if isAdd && matchesVPPLFAWithBackup(entry) {
				evidence.withBackupIdx = entryNum
				return evidence, nil
			}
			continue
		}
		if entryNum <= afterEntry {
			continue
		}
		if !isAdd {
			evidence.deleteBetween = true
			continue
		}
		if matchesVPPLFAOnePath(entry) {
			evidence.onePathIdx = entryNum
			return evidence, nil
		}
	}
	return evidence, nil
}

func decodeVPPLFABackupPaths(entry plugin16VPPEntry) ([]vppLFABackupPath, bool) {
	rawPaths, ok := entry.Fields[vppBlackholeFieldPaths].([]any)
	if !ok {
		return nil, false
	}
	paths := make([]vppLFABackupPath, 0, len(rawPaths))
	for _, raw := range rawPaths {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, false
		}
		nh, ok := m[vppBlackholeFieldNextHop].(string)
		if !ok {
			return nil, false
		}
		prefNum, ok := m[vppLFABackupFieldPref].(float64)
		if !ok {
			return nil, false
		}
		pathType, _ := m[vppBlackholeFieldType].(string)
		var labels []uint32
		if rawLabels, present := m[vppStubFieldLabels]; present {
			parsed, err := vppDecodeLabelList(rawLabels)
			if err != nil {
				return nil, false
			}
			labels = parsed
		}
		paths = append(paths, vppLFABackupPath{
			nextHop:    nh,
			preference: int(prefNum),
			pathType:   pathType,
			labels:     labels,
		})
	}
	return paths, true
}

func matchesVPPLFAWithBackup(entry plugin16VPPEntry) bool {
	nPaths, ok := vppNumberField(entry, vppBlackholeFieldNPaths)
	if !ok {
		return false
	}
	if nPaths != 2 {
		return false
	}
	paths, ok := decodeVPPLFABackupPaths(entry)
	if !ok {
		return false
	}
	if len(paths) != 2 {
		return false
	}
	primary := paths[0]
	backup := paths[1]
	if primary.preference != 0 {
		return false
	}
	if primary.nextHop != vppLFABackupPrimaryNH {
		return false
	}
	if primary.pathType != vppBlackholePathTypeNormal {
		return false
	}
	if len(primary.labels) != 0 {
		return false
	}
	if backup.preference != 1 {
		return false
	}
	if backup.nextHop != vppLFABackupBackupNH {
		return false
	}
	if backup.pathType != vppBlackholePathTypeNormal {
		return false
	}
	return slices.Equal(backup.labels, vppLFABackupRepairLabels)
}

func matchesVPPLFAOnePath(entry plugin16VPPEntry) bool {
	nPaths, ok := vppNumberField(entry, vppBlackholeFieldNPaths)
	if !ok {
		return false
	}
	if nPaths != 1 {
		return false
	}
	paths, ok := decodeVPPLFABackupPaths(entry)
	if !ok {
		return false
	}
	if len(paths) != 1 {
		return false
	}
	primary := paths[0]
	return primary.preference == 0 &&
		primary.nextHop == vppLFABackupPrimaryNH &&
		primary.pathType == vppBlackholePathTypeNormal &&
		len(primary.labels) == 0
}
