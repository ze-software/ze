// Design: docs/architecture/testing/interop.md -- Stage 8C Debian 13 systemd and A-19 QEMU lifecycle proofs.
// Related: systemd_guest.go -- shared warm Debian 13 KVM guest pool.

package vpplifecycle

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const (
	systemdAliveShortVPPBlock = `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 64M; buffers 1024; hugepage-size default; }
    plugins { dpdk false; af-packet false; }
    recovery { alive-time 2; verify-time 1; deadline 35; long-read-time 20; }
}`
	systemdLoopIfacePrefix = "interface {\n    backend vpp;\n    dummy lo0 {\n        unit default {\n            ipv4 { address [ "
	systemdLoopIfaceSuffix = " ]; }\n        }\n    }\n}\n"
	systemdRestartDropin   = systemdSystemdDir + "/ze-vpp@" + systemdRelease + ".service.d/99-restart.conf"
	systemdUserDropin      = systemdSystemdDir + "/ze-vpp@" + systemdRelease + ".service.d/99-wrong-user.conf"
	systemdWrongUserConf   = "[Service]\nUser=root\nGroup=root\n"
	systemdCapExecWantHex  = "0000000000003000"
	systemdActiveStateWord = "active"
	systemdDPDKIfaceIP     = "192.0.2.2/30"
	systemdDPDKPeerIP      = "192.0.2.1/30"
)

func runSystemdBootScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioSystemdBoot, progress)
}

func runSystemdRestartScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioSystemdRestart, progress)
}

func runSystemdOutsideScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioSystemdOutside, progress)
}

func runSystemdNotOursScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioSystemdNotOurs, progress)
}

func runSystemdRightsScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioSystemdRights, progress)
}

func runCapIPCLockScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	return runSingleSystemdScenario(ctx, root, ScenarioCapIPCLock, progress)
}

func runSingleSystemdScenario(ctx context.Context, root, scenario string, progress func(string)) (ScenarioReport, error) {
	pool, err := startSystemdGuestPool(ctx, root, progress)
	if err != nil {
		return ScenarioReport{Scenario: scenario, Error: err.Error()}, err
	}
	report, runErr := runSystemdScenarioWithPool(ctx, pool, scenario, progress)
	closeErr := pool.close()
	if closeErr != nil {
		if report.CleanupError == "" {
			report.CleanupError = closeErr.Error()
		} else {
			report.CleanupError += "; " + closeErr.Error()
		}
	}
	return report, runErr
}

func runSystemdScenarioWithPool(ctx context.Context, p *systemdGuestPool, scenario string, progress func(string)) (ScenarioReport, error) {
	if progress != nil {
		progress("vpplifecycle systemd guest: resetting guest state for " + scenario + "...")
	}
	if err := p.resetState(); err != nil {
		return ScenarioReport{Scenario: scenario, Error: "reset guest state: " + err.Error()}, err
	}
	switch scenario {
	case ScenarioFullTableDump:
		return runSystemdFullTableDump(ctx, p)
	case ScenarioSystemdBoot:
		return runSystemdBoot(ctx, p)
	case ScenarioSystemdRestart:
		return runSystemdRestart(ctx, p)
	case ScenarioSystemdOutside:
		return runSystemdOutsideUnit(ctx, p)
	case ScenarioSystemdNotOurs:
		return runSystemdNotOurs(ctx, p)
	case ScenarioSystemdRights:
		return runSystemdRights(ctx, p)
	case ScenarioCapIPCLock:
		return runCapIPCLock(ctx, p)
	default:
		return ScenarioReport{Scenario: scenario, Error: "unknown systemd scenario"},
			opererr.New("unknown systemd scenario "+strconv.Quote(scenario), "Select one of the declared vpp-systemd-* scenarios.", "./le test deployment vpp-lifecycle run")
	}
}

func errDetail(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

func runSystemdBoot(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	conf := p.buildZeConf(systemdAliveShortVPPBlock, systemdLoopIfacePrefix+"10.250.0.10/32"+systemdLoopIfaceSuffix)
	if err := p.installZeConf(ctx, conf); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if err := p.clearEventLog(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}

	checks := make([]CheckReport, 0, 5)
	showVPP, err := p.zeShowVPPJSON(ctx)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	sm, err := parseShowVPPStartMethod(showVPP)
	if err != nil {
		return failScenarioErr(ScenarioSystemdBoot, checks, "show-vpp-systemd", err)
	}
	if sm != "systemd" {
		checks = append(checks, failCheck("show-vpp-systemd", "start-method="+sm+", want systemd", showVPP))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	checks = append(checks, passCheck("show-vpp-systemd", "show vpp reported start-method=systemd (AC-46)"))

	pid1, err := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	if err != nil {
		return failScenarioErr(ScenarioSystemdBoot, checks, "boot-started-unit", err)
	}
	if pid1 == "0" {
		checks = append(checks, failCheck("boot-started-unit", "unit MainPID=0"))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	if pid1 == "" {
		checks = append(checks, failCheck("boot-started-unit", "unit MainPID empty"))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	inv1, err := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
	if err != nil {
		return failScenarioErr(ScenarioSystemdBoot, checks, "boot-started-unit", err)
	}
	if inv1 == "" {
		checks = append(checks, failCheck("boot-started-unit", "InvocationID empty"))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	checks = append(checks, passCheck("boot-started-unit", "started inactive "+systemdUnitName+" (pid="+pid1+")"))

	if _, err := p.mustSSH(ctx, "restart ze.service to verify matching adoption", "systemctl restart "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	pid2, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	inv2, _ := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
	if pid2 != pid1 {
		checks = append(checks, failCheck("adopt-matching-digest", "unit changed on matching restart: pid "+pid1+"->"+pid2+" inv "+inv1+"->"+inv2))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	if inv2 != inv1 {
		checks = append(checks, failCheck("adopt-matching-digest", "unit changed on matching restart: pid "+pid1+"->"+pid2+" inv "+inv1+"->"+inv2))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	checks = append(checks, passCheck("adopt-matching-digest", "adopted running "+systemdUnitName+" with InvocationID and MainPID unchanged"))

	if _, err := p.mustSSH(ctx, "stop ze.service leaving VPP unit active",
		"systemctl stop "+systemdZeUnit+"\ntest \"$(systemctl is-active "+systemdUnitName+")\" = \""+systemdActiveStateWord+"\""); err != nil {
		checks = append(checks, failCheck("ze-stop-leaves-unit-active", err.Error()))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}

	// Start older release unit with differing manifest SHA-256 and prove strict stop-before-start upgrade restart.
	if _, err := p.mustSSH(ctx, "switch to older release unit",
		"sudo -u ze systemctl --no-ask-password stop "+systemdUnitName+"\n"+
			"rm -f /run/ze-vpp/api.sock /run/ze-vpp/start-record\n"+
			"sudo -u ze systemctl --no-ask-password start "+systemdOtherUnitName); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if err := p.await(ctx, systemdOtherUnitName+" active", 30*time.Second, func() (bool, string) {
		state, stErr := p.systemctlShow(ctx, systemdOtherUnitName, "ActiveState")
		if stErr != nil {
			return false, "err=" + stErr.Error()
		}
		if state != systemdActiveStateWord {
			return false, "state=" + state
		}
		res, _ := p.ssh(ctx, "sudo test -S /run/ze-vpp/api.sock", nil)
		return res.Code == 0, "waiting for api.sock"
	}); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	oldPID, _ := p.systemctlShow(ctx, systemdOtherUnitName, "MainPID")

	if err := p.clearEventLog(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service for planned upgrade", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	otherState, _ := p.systemctlShow(ctx, systemdOtherUnitName, "ActiveState")
	newState, _ := p.systemctlShow(ctx, systemdUnitName, "ActiveState")
	newPID, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	upgradeDetail := "old=" + otherState + " new=" + newState + " oldPID=" + oldPID + " newPID=" + newPID
	if otherState == systemdActiveStateWord {
		checks = append(checks, failCheck("planned-upgrade-restart", upgradeDetail))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	if newState != systemdActiveStateWord {
		checks = append(checks, failCheck("planned-upgrade-restart", upgradeDetail))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	if newPID == "" {
		checks = append(checks, failCheck("planned-upgrade-restart", upgradeDetail))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	if newPID == oldPID {
		checks = append(checks, failCheck("planned-upgrade-restart", upgradeDetail))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	events, err := p.readEvents(ctx)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if lost := countEvent(events, vppevents.EventLost); lost != 0 {
		checks = append(checks, failCheck("planned-upgrade-restart", "expected 0 vpp/lost during upgrade restart, got "+strconv.Itoa(lost)))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	docOut, err := p.zeDoctor(ctx)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdBoot, Error: err.Error()}, err
	}
	if strings.Contains(docOut, "doctor-vpp-recovery") {
		checks = append(checks, failCheck("planned-upgrade-restart", "unexpected doctor-vpp-recovery after planned upgrade", docOut))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	checks = append(checks, passCheck("planned-upgrade-restart",
		"stopped "+systemdOtherUnitName+" (pid="+oldPID+") before starting "+systemdUnitName+" (pid="+newPID+") with 0 vpp/lost (AC-45)"))

	if _, err := p.mustSSH(ctx, "final ze stop preserves active VPP unit",
		"systemctl stop "+systemdZeUnit+"\ntest \"$(systemctl is-active "+systemdUnitName+")\" = \""+systemdActiveStateWord+"\"\ntest \"$(systemctl show -p MainPID --value "+systemdUnitName+")\" = \""+newPID+"\""); err != nil {
		checks = append(checks, failCheck("ze-stop-leaves-unit-active", err.Error()))
		return finishScenario(ScenarioSystemdBoot, checks, ""), nil
	}
	checks = append(checks, passCheck("ze-stop-leaves-unit-active", "stopping ze.service left "+systemdUnitName+" active (AC-25, AC-26, AC-27)"))

	return finishScenario(ScenarioSystemdBoot, checks, "boot, matching adopt, upgrade stop-before-start, and stop preservation verified"), nil
}

func runSystemdRestart(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	vppBlock := `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 64M; buffers 1024; hugepage-size default; }
    plugins { dpdk false; af-packet false; }
    recovery { alive-time 2; verify-time 1; deadline 60; long-read-time 20; crash-loop { count 15; window 300; } }
}`
	const wantAddr = "10.250.0.1/32"
	conf := p.buildZeConf(vppBlock, systemdLoopIfacePrefix+wantAddr+systemdLoopIfaceSuffix)
	if err := p.installZeConf(ctx, conf); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	if err := awaitGuestLoopAddr(ctx, p, wantAddr); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	zePID1, _ := p.systemctlShow(ctx, systemdZeUnit, "MainPID")
	pid1, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	inv1, _ := p.systemctlShow(ctx, systemdUnitName, "InvocationID")

	checks := make([]CheckReport, 0, 3)

	// 1. Restart=no (default): Ze restarts unit and reconfigures VPP.
	if _, err := p.mustSSH(ctx, "kill VPP under Restart=no", "kill -9 "+pid1); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	if err := awaitNewUnitInvocation(ctx, p, inv1, 35*time.Second); err != nil {
		checks = append(checks, failCheck("restart-no", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		checks = append(checks, failCheck("restart-no", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	if err := awaitGuestLoopAddr(ctx, p, wantAddr); err != nil {
		checks = append(checks, failCheck("restart-no", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	pid2, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	inv2, _ := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
	checks = append(checks, passCheck("restart-no", "Restart=no recovered pid "+pid1+"->"+pid2+" and reconfigured "+wantAddr+" (AC-13)"))

	// 2. Live change to Restart=always via drop-in + daemon-reload without restarting ze.service.
	dropinDir := systemdSystemdDir + "/ze-vpp@" + systemdRelease + ".service.d"
	if _, err := p.mustSSH(ctx, "set Restart=always live drop-in",
		"mkdir -p "+dropinDir+"\nprintf '[Service]\\nRestart=always\\nRestartSec=1\\n' > "+systemdRestartDropin+"\nsystemctl daemon-reload"); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "kill VPP under Restart=always", "kill -9 "+pid2); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRestart, Error: err.Error()}, err
	}
	if err := awaitNewUnitInvocation(ctx, p, inv2, 35*time.Second); err != nil {
		checks = append(checks, failCheck("restart-always-live", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	nRestarts, _ := p.systemctlShow(ctx, systemdUnitName, "NRestarts")
	zePID2, _ := p.systemctlShow(ctx, systemdZeUnit, "MainPID")
	if err := p.awaitZeConnected(ctx); err != nil {
		return failScenarioErr(ScenarioSystemdRestart, checks, "restart-always-live", err)
	}
	if zePID2 != zePID1 {
		checks = append(checks, failCheck("restart-always-live", "zePID "+zePID1+"->"+zePID2))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	if err := awaitGuestLoopAddr(ctx, p, wantAddr); err != nil {
		checks = append(checks, failCheck("restart-always-live", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	inv3, _ := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
	checks = append(checks, passCheck("restart-always-live",
		"live Restart=always change observed without restarting Ze (NRestarts="+nRestarts+") and reconfigured "+wantAddr+" (AC-14)"))

	// 3. Unit hitting StartLimitBurst enters start-limit-hit / failed state -> Ze reset-failed + start -> reconfigured.
	if _, err := p.mustSSH(ctx, "induce start-limit-hit then let Ze recover",
		"printf '[Unit]\\nStartLimitIntervalSec=120\\nStartLimitBurst=2\\n[Service]\\nRestart=always\\nRestartSec=0\\n' > "+systemdRestartDropin+"\n"+
			"systemctl daemon-reload\n"+
			"for _i in $(seq 1 20); do\n"+
			"  res=$(systemctl show -p Result --value "+systemdUnitName+")\n"+
			"  act=$(systemctl show -p ActiveState --value "+systemdUnitName+")\n"+
			"  if [ \"$res\" = \"start-limit-hit\" ]; then break; fi\n"+
			"  if [ \"$act\" = \"failed\" ] && journalctl -u "+systemdUnitName+" --since '-30s' --no-pager | grep -q 'Start request repeated too quickly'; then break; fi\n"+
			"  mp=$(systemctl show -p MainPID --value "+systemdUnitName+")\n"+
			"  if [ -n \"$mp\" ] && [ \"$mp\" -gt 0 ]; then kill -9 \"$mp\" || true; fi\n"+
			"  sleep 0.2\n"+
			"done\n"+
			"res=$(systemctl show -p Result --value "+systemdUnitName+")\n"+
			"act=$(systemctl show -p ActiveState --value "+systemdUnitName+")\n"+
			"test \"$res\" = \"start-limit-hit\" || { test \"$act\" = \"failed\" && journalctl -u "+systemdUnitName+" --since '-30s' --no-pager | grep -q 'Start request repeated too quickly'; }\n"+
			"rm -f "+systemdRestartDropin+"\n"+
			"systemctl daemon-reload"); err != nil {
		checks = append(checks, failCheck("restart-start-limit-hit", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	if err := awaitNewUnitInvocation(ctx, p, inv3, 35*time.Second); err != nil {
		checks = append(checks, failCheck("restart-start-limit-hit", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		checks = append(checks, failCheck("restart-start-limit-hit", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	if err := awaitGuestLoopAddr(ctx, p, wantAddr); err != nil {
		checks = append(checks, failCheck("restart-start-limit-hit", err.Error()))
		return finishScenario(ScenarioSystemdRestart, checks, ""), nil
	}
	checks = append(checks, passCheck("restart-start-limit-hit",
		"Ze reset start-limit-hit failed unit, started "+systemdUnitName+", and reconfigured "+wantAddr+" (AC-15)"))

	return finishScenario(ScenarioSystemdRestart, checks, "Restart=no, live Restart=always, and start-limit-hit recovery verified"), nil
}

func runSystemdOutsideUnit(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	checks := make([]CheckReport, 0, 4)

	// Part A: manual Ze VPP started outside ze-vpp@<release>.service as user ze.
	startupConf := p.manualStartupConf(systemdRunDir+"/cli.sock", vppAPISocket)
	if _, err := p.ssh(ctx, "sudo tee "+systemdRunDir+"/startup.conf >/dev/null && sudo chown ze:ze "+systemdRunDir+"/startup.conf && sudo chmod 0640 "+systemdRunDir+"/startup.conf",
		strings.NewReader(startupConf)); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start outside-unit Ze VPP as user ze",
		"systemd-run --unit=ze-outside-manual.service -p User=ze -p Group=ze -p \"AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW\" -p \"CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW\" -p LimitMEMLOCK=infinity "+systemdLauncherPath+" vpp bundle exec --config "+systemdRunDir+"/startup.conf"); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.await(ctx, "outside-unit api.sock", 25*time.Second, func() (bool, string) {
		res, _ := p.ssh(ctx, "sudo test -S "+vppAPISocket+" && sudo test -f "+systemdRunDir+"/start-record", nil)
		return res.Code == 0, "waiting for manual VPP socket and start-record"
	}); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	outsidePID, _ := p.systemctlShow(ctx, "ze-outside-manual.service", "MainPID")

	confA := p.buildZeConf(systemdAliveShortVPPBlock, systemdLoopIfacePrefix+"10.250.0.2/32"+systemdLoopIfaceSuffix)
	if err := p.installZeConf(ctx, confA); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service beside outside-unit VPP", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := awaitGuestLoopAddr(ctx, p, "10.250.0.2/32"); err != nil {
		checks = append(checks, failCheck("outside-unit-ze-used", err.Error()))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	docOut, err := p.zeDoctor(ctx)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if !strings.Contains(docOut, "doctor-vpp-outside-unit") {
		checks = append(checks, failCheck("outside-unit-doctor-warning", "doctor missing doctor-vpp-outside-unit", docOut))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	if !strings.Contains(docOut, "ze-outside-manual.service") {
		checks = append(checks, failCheck("outside-unit-doctor-warning", "doctor missing unit name ze-outside-manual.service", docOut))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	checks = append(checks, passCheck("outside-unit-ze-used",
		"outside-unit VPP (pid="+outsidePID+") reported under doctor-vpp-outside-unit and programmed cleanly (AC-16)"))

	if _, err := p.mustSSH(ctx, "freeze outside-unit ze VPP", "kill -STOP "+outsidePID); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.await(ctx, systemdUnitName+" takeover after outside-unit freeze", 35*time.Second, func() (bool, string) {
		state, _ := p.systemctlShow(ctx, systemdUnitName, "ActiveState")
		if state != systemdActiveStateWord {
			return false, "unit state=" + state
		}
		aliveRes, _ := p.ssh(ctx, "sudo kill -0 "+outsidePID, nil)
		if aliveRes.Code == 0 {
			return false, "outsidePID " + outsidePID + " still alive"
		}
		return true, ""
	}); err != nil {
		checks = append(checks, failCheck("outside-unit-takeover", err.Error()))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		checks = append(checks, failCheck("outside-unit-takeover", err.Error()))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	if err := p.await(ctx, "doctor-vpp-outside-unit cleared", 15*time.Second, func() (bool, string) {
		d, dErr := p.zeDoctor(ctx)
		if dErr != nil {
			return false, dErr.Error()
		}
		return !strings.Contains(d, "doctor-vpp-outside-unit"), d
	}); err != nil {
		checks = append(checks, failCheck("outside-unit-takeover", err.Error()))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	checks = append(checks, passCheck("outside-unit-takeover", "frozen outside-unit ze VPP terminated via pidfd and "+systemdUnitName+" took over (AC-17)"))

	// Part B: outside-unit Ze VPP started by root is used when healthy, NOT signaled, and deadline withdraws.
	if err := p.resetState(); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if _, err := p.ssh(ctx, "sudo tee "+systemdRunDir+"/startup.conf >/dev/null && sudo chown ze:ze "+systemdRunDir+"/startup.conf && sudo chmod 0640 "+systemdRunDir+"/startup.conf",
		strings.NewReader(startupConf)); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start root-owned outside-unit VPP",
		"systemd-run --unit=ze-outside-root.service -p User=root -p LimitMEMLOCK=infinity "+systemdPrefix+"/lib/ze/"+systemdRelease+"/ze vpp bundle exec --config "+systemdRunDir+"/startup.conf"); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.await(ctx, "root outside-unit api.sock", 25*time.Second, func() (bool, string) {
		res, _ := p.ssh(ctx, "sudo test -S "+vppAPISocket+" && sudo chmod 0666 "+vppAPISocket+" "+systemdRunDir+"/cli.sock && sudo test -f "+systemdRunDir+"/start-record", nil)
		return res.Code == 0, "waiting for root VPP socket"
	}); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	rootPID, _ := p.systemctlShow(ctx, "ze-outside-root.service", "MainPID")

	rootVPPBlock := strings.Replace(systemdAliveShortVPPBlock, "deadline 35;", "deadline 30;", 1)
	confB := p.buildZeConf(rootVPPBlock, systemdLoopIfacePrefix+"10.250.0.3/32"+systemdLoopIfaceSuffix)
	if err := p.installZeConf(ctx, confB); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.clearEventLog(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service beside root outside-unit VPP", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}

	if _, err := p.mustSSH(ctx, "freeze root-owned VPP", "kill -STOP "+rootPID); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdOutside, Error: err.Error()}, err
	}
	if err := p.await(ctx, "vpp/withdrawn past deadline for unsignallable root VPP", 50*time.Second, func() (bool, string) {
		evs, evErr := p.readEvents(ctx)
		if evErr != nil {
			return false, evErr.Error()
		}
		if countEvent(evs, vppevents.EventWithdrawn) > 0 {
			return true, ""
		}
		return false, "waiting for vpp/withdrawn"
	}); err != nil {
		checks = append(checks, failCheck("root-outside-unit-not-signaled", err.Error()))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	aliveRes, _ := p.ssh(ctx, "sudo kill -0 "+rootPID, nil)
	unitState, _ := p.systemctlShow(ctx, systemdUnitName, "ActiveState")
	rootDetail := "rootPID " + rootPID + " aliveCode=" + strconv.Itoa(aliveRes.Code) + " unitState=" + unitState
	if aliveRes.Code != 0 {
		checks = append(checks, failCheck("root-outside-unit-not-signaled", rootDetail))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	if unitState == systemdActiveStateWord {
		checks = append(checks, failCheck("root-outside-unit-not-signaled", rootDetail))
		return finishScenario(ScenarioSystemdOutside, checks, ""), nil
	}
	checks = append(checks, passCheck("root-outside-unit-not-signaled",
		"root outside-unit VPP (pid="+rootPID+") remained unsignaled and deadline withdrew cleanly (AC-33)"))

	return finishScenario(ScenarioSystemdOutside, checks, "ze and root outside-unit scenarios verified"), nil
}

func runSystemdNotOurs(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	relRuntime := systemdPrefix + "/lib/ze/" + systemdRelease + "/vpp/runtime"
	foreignDir := "/var/tmp/foreign-vpp"
	foreignCLI := "/var/tmp/foreign-cli.sock"
	foreignStats := "/var/tmp/foreign-stats.sock"

	var foreignConf textbuf.Buffer
	foreignConf.Str("unix {\n  nodaemon\n  cli-listen ").Str(foreignCLI).Str("\n  full-coredump\n}\n").
		Str("api-segment { prefix ze-vpp }\n").
		Str("socksvr { socket-name ").Str(vppAPISocket).Str(" }\n").
		Str("api-trace { on }\n").
		Str("buffers { buffers-per-numa 1024 default data-size 2048 page-size default }\n").
		Str("memory { main-heap-size 64M }\n").
		Str("statseg { size 32M page-size default socket-name ").Str(foreignStats).Str(" }\n").
		Str("plugins {\n  path ").Str(foreignDir).Byte('/').Str(p.pluginDir).Str("\n  plugin default { disable }\n")
	for _, plug := range p.nonDPDK {
		foreignConf.Str("  plugin ").Str(plug).Str(" { enable }\n")
	}
	foreignConf.Str("}\n")

	foreignEntry := p.bundleEntry
	if foreignEntry == "" {
		foreignEntry = "bin/vpp"
	}
	foreignLibDir := p.bundleLibDir
	if foreignLibDir == "" {
		foreignLibDir = "lib"
	}
	foreignStartCmd := "-p Environment=\"LD_LIBRARY_PATH=" + foreignDir + "/" + foreignLibDir + "\" " + foreignDir + "/" + foreignEntry + " -c /var/tmp/foreign-vpp.conf"
	if p.bundleLoader != "" {
		foreignStartCmd = foreignDir + "/" + p.bundleLoader + " --library-path " + foreignDir + "/" + foreignLibDir + " " + foreignDir + "/" + foreignEntry + " -c /var/tmp/foreign-vpp.conf"
	}
	if _, err := p.mustSSH(ctx, "stage foreign VPP runtime",
		"rm -rf "+foreignDir+"\ncp -al "+relRuntime+" "+foreignDir+"\nrm -f "+foreignDir+"/"+foreignEntry+"\ncp "+relRuntime+"/"+foreignEntry+" "+foreignDir+"/"+foreignEntry+"\nchmod 0755 "+foreignDir+"/"+foreignEntry); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	if _, err := p.ssh(ctx, "sudo tee /var/tmp/foreign-vpp.conf >/dev/null", strings.NewReader(foreignConf.String())); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start foreign non-Ze VPP on /run/ze-vpp/api.sock",
		"systemd-run --unit=foreign-vpp.service -p User=root -p LimitMEMLOCK=infinity "+foreignStartCmd); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	if err := p.await(ctx, "foreign VPP sockets", 25*time.Second, func() (bool, string) {
		res, _ := p.ssh(ctx, "sudo test -S "+vppAPISocket+" && sudo test -S "+foreignCLI+" && sudo chmod 0666 "+vppAPISocket+" "+foreignCLI, nil)
		return res.Code == 0, "waiting for foreign sockets"
	}); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	foreignPID, _ := p.systemctlShow(ctx, "foreign-vpp.service", "MainPID")

	conf := p.buildZeConf(systemdAliveShortVPPBlock, systemdLoopIfacePrefix+"10.250.0.4/32"+systemdLoopIfaceSuffix)
	if err := p.installZeConf(ctx, conf); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service beside foreign VPP", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}

	checks := make([]CheckReport, 0, 3)
	if err := p.await(ctx, "doctor-vpp-not-ours warning", 20*time.Second, func() (bool, string) {
		docOut, dErr := p.zeDoctor(ctx)
		if dErr != nil {
			return false, dErr.Error()
		}
		if strings.Contains(docOut, "doctor-vpp-not-ours") {
			return true, ""
		}
		return false, docOut
	}); err != nil {
		checks = append(checks, failCheck("foreign-vpp-doctor", err.Error()))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	if err := waitDuration(ctx, 4*time.Second); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	zeState, _ := p.systemctlShow(ctx, systemdZeUnit, "ActiveState")
	vppUnitState, _ := p.systemctlShow(ctx, systemdUnitName, "ActiveState")
	aliveRes, _ := p.ssh(ctx, "sudo kill -0 "+foreignPID, nil)
	foreignDetail := "ze=" + zeState + " unit=" + vppUnitState + " foreignAliveCode=" + strconv.Itoa(aliveRes.Code)
	if zeState != systemdActiveStateWord {
		checks = append(checks, failCheck("foreign-vpp-untouched", foreignDetail))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	if vppUnitState == systemdActiveStateWord {
		checks = append(checks, failCheck("foreign-vpp-untouched", foreignDetail))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	if aliveRes.Code != 0 {
		checks = append(checks, failCheck("foreign-vpp-untouched", foreignDetail))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	if err := checkForeignVPPUntouched(ctx, p, foreignCLI); err != nil {
		checks = append(checks, failCheck("foreign-vpp-no-program", err.Error()))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	checks = append(checks, passCheck("foreign-vpp-untouched",
		"foreign VPP (pid="+foreignPID+") reported doctor-vpp-not-ours and received zero programming or signals (AC-18)"))

	// Stop foreign VPP and verify Ze starts ze-vpp@<release>.service automatically.
	if _, err := p.mustSSH(ctx, "stop foreign VPP", "systemctl stop foreign-vpp.service"); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdNotOurs, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		checks = append(checks, failCheck("post-foreign-unit-start", err.Error()))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	if err := awaitGuestLoopAddr(ctx, p, "10.250.0.4/32"); err != nil {
		checks = append(checks, failCheck("post-foreign-unit-start", err.Error()))
		return finishScenario(ScenarioSystemdNotOurs, checks, ""), nil
	}
	checks = append(checks, passCheck("post-foreign-unit-start",
		"after foreign VPP exited, Ze started "+systemdUnitName+" and configured 10.250.0.4/32 (AC-34)"))

	return finishScenario(ScenarioSystemdNotOurs, checks, "foreign VPP isolation, doctor-vpp-not-ours, and post-exit start verified"), nil
}

func checkForeignVPPUntouched(ctx context.Context, p *systemdGuestPool, foreignCLI string) error {
	ifaces, err := p.vppCLIAt(ctx, foreignCLI, "show interface")
	if err != nil {
		return err
	}
	if strings.Contains(ifaces, "loop0") {
		return opererr.New("foreign VPP unexpectedly contains loop0", ifaces, "ze doctor")
	}
	if _, err := p.vppCLIAt(ctx, foreignCLI, "api trace save /tmp/foreign-trace.vpp"); err != nil {
		return err
	}
	trace, err := p.vppCLIAt(ctx, foreignCLI, "api trace dump /tmp/foreign-trace.vpp")
	if err != nil {
		return err
	}
	for _, msg := range []string{"create_loopback", "sw_interface_add_del_address", "ip_route_add_del"} {
		if strings.Contains(trace, msg) {
			return opererr.New("foreign VPP trace unexpectedly contains "+msg, trace, "ze doctor")
		}
	}
	return nil
}

func runSystemdRights(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	disabledConf := p.buildZeConf("vpp { enabled false; }", "")
	if err := p.installZeConf(ctx, disabledConf); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start ze.service with VPP disabled", "systemctl start "+systemdZeUnit); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	if err := p.await(ctx, "ze SSH ready", 60*time.Second, func() (bool, string) {
		out, cliErr := p.zeShowVPPJSON(ctx)
		return cliErr == nil && strings.Contains(out, `"enabled"`), "err=" + errDetail(cliErr) + " out=" + out
	}); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}

	checks := make([]CheckReport, 0, 4)

	zePID, _ := p.systemctlShow(ctx, systemdZeUnit, "MainPID")
	statusRes, err := p.mustSSH(ctx, "read ze CapEff", "cat /proc/"+zePID+"/status")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	hasKill, hexCap, capErr := parseCapEffBit(statusRes, capBitKill)
	if capErr != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: capErr.Error()}, capErr
	}
	if hasKill {
		checks = append(checks, failCheck("ze-no-cap-kill", "CapEff="+hexCap+" hasCAP_KILL=true"))
		return finishScenario(ScenarioSystemdRights, checks, ""), nil
	}
	checks = append(checks, passCheck("ze-no-cap-kill", "ze.service runs as user ze with zero CAP_KILL (CapEff="+hexCap+")"))

	// 1. Without polkit rule, live commit enabling VPP must be refused.
	if _, err := p.mustSSH(ctx, "hide polkit rule", "mv "+systemdPolkitRule+" /var/tmp/50-ze-vpp.rules.bak\nsystemctl restart polkit.service\nsleep 0.5"); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	outNoPolkit, err := p.zeSSHCommit(ctx, "configure", "set vpp enabled true", "commit now")
	if !strings.Contains(outNoPolkit, "polkit") && !strings.Contains(outNoPolkit, "ze install systemd") {
		diagRes, _ := p.ssh(ctx, "sudo bash -c 'sudo -u ze -- systemctl --no-ask-password stop ze-vpp@00.01.10.service 2>&1; echo probe_rc=$?; ls -ld /etc/polkit-1/rules.d /usr/share/polkit-1/rules.d 2>&1; systemctl show "+systemdUnitName+" -p LoadState -p User -p ActiveState -p MainPID; journalctl -u "+systemdZeUnit+" --no-pager -n 30 2>&1'", nil)
		_, _ = p.mustSSH(ctx, "restore polkit rule", "mv /var/tmp/50-ze-vpp.rules.bak "+systemdPolkitRule+"\nsystemctl restart polkit.service\nsleep 0.5")
		if err != nil {
			return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
		}
		checks = append(checks, failCheck("refused-without-polkit", "expected refusal naming polkit / ze install systemd (got: "+strings.TrimSpace(outNoPolkit)+")\n---DIAG---\n"+diagRes.Stdout+"\n"+diagRes.Stderr, outNoPolkit))
		return finishScenario(ScenarioSystemdRights, checks, ""), nil
	}
	_, _ = p.mustSSH(ctx, "restore polkit rule", "mv /var/tmp/50-ze-vpp.rules.bak "+systemdPolkitRule+"\nsystemctl restart polkit.service\nsleep 0.5")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	checks = append(checks, passCheck("refused-without-polkit", "commit enabling VPP refused without polkit rule (AC-24)"))

	// 2. With unit running as root (wrong user), live commit enabling VPP must be refused.
	dropinDir := systemdSystemdDir + "/ze-vpp@" + systemdRelease + ".service.d"
	if _, err := p.mustSSH(ctx, "override unit User=root",
		"mkdir -p "+dropinDir+"\ncat >"+systemdUserDropin+" <<'DROPIN'\n"+systemdWrongUserConf+"DROPIN\nsystemctl daemon-reload"); err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	outWrongUser, err := p.zeSSHCommit(ctx, "configure", "set vpp enabled true", "commit now")
	if !strings.Contains(outWrongUser, "User=root") && !strings.Contains(outWrongUser, "runs as") && !strings.Contains(outWrongUser, "pidfd") {
		diagRes, _ := p.ssh(ctx, "sudo bash -c 'systemctl show "+systemdUnitName+" -p LoadState -p User -p ActiveState -p MainPID; journalctl -u "+systemdZeUnit+" --no-pager -n 30 2>&1'", nil)
		_, _ = p.mustSSH(ctx, "remove wrong-user dropin", "rm -f "+systemdUserDropin+"\nsystemctl daemon-reload")
		if err != nil {
			return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
		}
		checks = append(checks, failCheck("refused-wrong-unit-user", "expected refusal naming User=root / pidfd (got: "+strings.TrimSpace(outWrongUser)+")\n---DIAG---\n"+diagRes.Stdout+"\n"+diagRes.Stderr, outWrongUser))
		return finishScenario(ScenarioSystemdRights, checks, ""), nil
	}
	_, _ = p.mustSSH(ctx, "remove wrong-user dropin", "rm -f "+systemdUserDropin+"\nsystemctl daemon-reload")
	if err != nil {
		return ScenarioReport{Scenario: ScenarioSystemdRights, Error: err.Error()}, err
	}
	// 3. With both right: commit succeeds, start-record proves identity, and user ze kills frozen VPP via pidfd.
	rightsCommit := verifyRightsCommitAndKill(ctx, p)
	checks = append(checks,
		passCheck("refused-wrong-unit-user", "commit enabling VPP refused when ze-vpp@.service runs as User=root (AC-24)"),
		rightsCommit,
	)
	if rightsCommit.Verdict != VerdictPass {
		return finishScenario(ScenarioSystemdRights, checks, ""), nil
	}

	return finishScenario(ScenarioSystemdRights, checks, "rights refusals, start-record identity, and CAP_KILL-free pidfd kill verified"), nil
}

func verifyRightsCommitAndKill(ctx context.Context, p *systemdGuestPool) CheckReport {
	outOK, commitErr := p.zeSSHCommit(ctx,
		"configure",
		"set vpp enabled true",
		"set vpp lcp enabled false",
		"set vpp cpu poll-sleep 1ms",
		"set vpp memory main-heap 64M",
		"set vpp memory buffers 4096",
		"set vpp memory hugepage-size default",
		"set vpp plugins dpdk false",
		"set vpp plugins af-packet false",
		"set vpp recovery alive-time 2",
		"set vpp recovery verify-time 1",
		"set vpp recovery deadline 35",
		"commit now",
	)
	if commitErr != nil {
		return failCheck("commit-and-pidfd-kill", "commit command failed: "+commitErr.Error()+"\n"+outOK)
	}
	if waitErr := p.awaitZeConnected(ctx); waitErr != nil {
		return failCheck("commit-and-pidfd-kill", "commit did not connect VPP: "+waitErr.Error()+"\n"+outOK)
	}
	vppPID1, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	if _, recErr := p.mustSSH(ctx, "validate start-record matches unit MainPID and manifest",
		`python3 - "`+vppPID1+`" <<'PY'
import hashlib, json, sys
want_pid = int(sys.argv[1])
rec = json.load(open("`+systemdRunDir+`/start-record"))
assert rec["pid"] == want_pid, rec
assert rec["pidfd_inode"] > 0, rec
digest = hashlib.sha256(open("`+systemdPrefix+`/lib/ze/`+systemdRelease+`/vpp/runtime/manifest.json", "rb").read()).hexdigest()
assert rec["manifest_sha256"] == digest, (rec, digest)
PY`); recErr != nil {
		return failCheck("commit-and-pidfd-kill", recErr.Error())
	}
	if _, stopErr := p.mustSSH(ctx, "freeze VPP to verify pidfd kill without CAP_KILL", "kill -STOP "+vppPID1); stopErr != nil {
		return failCheck("commit-and-pidfd-kill", stopErr.Error())
	}
	if waitErr := p.await(ctx, systemdUnitName+" restarted via pidfd kill", 35*time.Second, func() (bool, string) {
		pNow, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
		state, _ := p.systemctlShow(ctx, systemdUnitName, "ActiveState")
		if state == systemdActiveStateWord && pNow != "" && pNow != "0" && pNow != vppPID1 {
			return true, ""
		}
		return false, "pid=" + pNow + " state=" + state
	}); waitErr != nil {
		return failCheck("commit-and-pidfd-kill", waitErr.Error())
	}
	vppPID2, _ := p.systemctlShow(ctx, systemdUnitName, "MainPID")
	return passCheck("commit-and-pidfd-kill",
		"verified start-record identity and killed frozen VPP (pid "+vppPID1+"->"+vppPID2+") without CAP_KILL (A-5, A-15)")
}

func runCapIPCLock(ctx context.Context, p *systemdGuestPool) (ScenarioReport, error) {
	checks := make([]CheckReport, 0, 2)

	// Run 1: 2M hugepages under exec as user ze with LimitMEMLOCK=infinity and zero CAP_IPC_LOCK.
	vppHP := `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 64M; buffers 4096; hugepage-size 2M; }
    plugins { dpdk false; af-packet false; }
}`
	conf1 := p.buildZeConf(vppHP, systemdLoopIfacePrefix+"10.250.19.1/32"+systemdLoopIfaceSuffix)
	if err := p.installZeConf(ctx, conf1); err != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start exec Ze with 2M hugepages and zero CAP_IPC_LOCK",
		"systemd-run --unit=ze-exec-a19-hp.service -p User=ze -p Group=ze -p WorkingDirectory=/etc/ze -p TemporaryFileSystem=/run/systemd -p Environment=ZE_CONFIG_DIR=/etc/ze -p Environment=XDG_RUNTIME_DIR=/run/ze -p Environment=ZE_SSH_EPHEMERAL="+systemdGuestSSHAddr+" -p LimitMEMLOCK=infinity -p \"AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW\" -p \"CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW\" "+systemdLauncherPath+" start"); err != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		checks = append(checks, failCheck("a19-hugepages-exec", err.Error()))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	if err := awaitGuestLoopAddr(ctx, p, "10.250.19.1/32"); err != nil {
		checks = append(checks, failCheck("a19-hugepages-exec", err.Error()))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	showHP, err := p.zeShowVPPJSON(ctx)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: err.Error()}, err
	}
	smHP, _ := parseShowVPPStartMethod(showHP)
	if smHP != "exec" {
		checks = append(checks, failCheck("a19-hugepages-exec", "start-method="+smHP+", want exec", showHP))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	hpVerify, err := p.mustSSH(ctx, "verify VPP hugepages, memlock=infinity, and zero CAP_IPC_LOCK",
		`pid=$(pgrep -u ze -x vpp_main | head -n 1)
if [ -z "$pid" ]; then
  echo "missing ze vpp_main process" >&2
  ps -eo pid,uid,comm,args >&2
  exit 1
fi
awk '/^CapEff:/ { print }' /proc/"$pid"/status
grep -F "Max locked memory" /proc/"$pid"/limits | grep -qi unlimited || { cat /proc/"$pid"/limits >&2; exit 1; }
awk '/^HugePages_Total:/ { tot=$2 } /^HugePages_Free:/ { free=$2 } END { if (tot <= 0 || free >= tot) { print "HP_NOT_USED", tot, free; exit 1 } }' /proc/meminfo
cat /proc/"$pid"/status`)
	if err != nil {
		checks = append(checks, failCheck("a19-hugepages-exec", err.Error()))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	hasIPC1, hex1, capErr1 := parseCapEffBit(hpVerify, capBitIPCLock)
	if capErr1 != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: capErr1.Error()}, capErr1
	}
	if hasIPC1 {
		checks = append(checks, failCheck("a19-hugepages-exec", "CapEff="+hex1+" hasIPC=true"))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	if hex1 != systemdCapExecWantHex {
		checks = append(checks, failCheck("a19-hugepages-exec", "CapEff="+hex1+", want "+systemdCapExecWantHex))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	docOut, docErr := p.zeDoctor(ctx)
	if docErr != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: docErr.Error()}, docErr
	}
	if strings.Contains(docOut, "doctor-vpp-start-method") {
		checks = append(checks, failCheck("a19-hugepages-exec", "unexpected doctor-vpp-start-method: out="+docOut))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	checks = append(checks, passCheck("a19-hugepages-exec", "exec VPP ran with 2M hugepages, RLIMIT_MEMLOCK=unlimited, CapEff="+hex1+" (zero CAP_IPC_LOCK)"))

	// Run 2: emulated IOMMU vfio-pci card under exec as user ze with LimitMEMLOCK=infinity and zero CAP_IPC_LOCK.
	if err := p.resetState(); err != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: err.Error()}, err
	}
	iommuPrepOut, err := p.mustSSH(ctx, "locate IOMMU NICs and bind DPDK card to vfio-pci with ACL for user ze", `
python3 - <<'PY'
import glob, os
peer_pci = peer_if = dpdk_pci = dpdk_if = ""
for addr_path in sorted(glob.glob("/sys/class/net/*/address")):
    mac = open(addr_path).read().strip().lower()
    iface = os.path.basename(os.path.dirname(addr_path))
    dev_link = os.path.join("/sys/class/net", iface, "device")
    if not os.path.exists(dev_link):
        continue
    cur = os.path.realpath(dev_link)
    pci = ""
    while cur != "/":
        base = os.path.basename(cur)
        if os.path.exists(os.path.join(cur, "vendor")) and len(base) == 12:
            pci = base
            break
        cur = os.path.dirname(cur)
    if mac == "`+systemdPeerMAC+`":
        peer_pci, peer_if = pci, iface
    elif mac == "`+systemdDPDKMAC+`":
        dpdk_pci, dpdk_if = pci, iface
assert peer_pci and dpdk_pci, f"missing IOMMU test NICs: peer={peer_pci} dpdk={dpdk_pci}"
dpdk_grp = os.path.basename(os.readlink(f"/sys/bus/pci/devices/{dpdk_pci}/iommu_group"))
with open("/tmp/ze-a19-env.sh", "w") as f:
    f.write(f"PEER_PCI={peer_pci}\nPEER_IF={peer_if}\nDPDK_PCI={dpdk_pci}\nDPDK_IF={dpdk_if}\nDPDK_GRP={dpdk_grp}\n")
PY
. /tmp/ze-a19-env.sh
printf 'virtio-pci' > "/sys/bus/pci/devices/$DPDK_PCI/driver_override"
printf '%s\n' "$DPDK_PCI" > /run/ze-vpp/cards
chown ze:ze /run/ze-vpp/cards
chmod 0640 /run/ze-vpp/cards
`+systemdCardHelper+` start
echo "DPDK_PCI=$DPDK_PCI"
echo "DPDK_GRP=$DPDK_GRP"
echo "PEER_IF=$PEER_IF"`)
	if err != nil {
		checks = append(checks, failCheck("a19-vfio-card-exec", err.Error()))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	var dpdkPCI, dpdkGRP, peerIF string
	for line := range strings.SplitSeq(iommuPrepOut, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "DPDK_PCI="); ok {
			dpdkPCI = v
		} else if v, ok := strings.CutPrefix(strings.TrimSpace(line), "DPDK_GRP="); ok {
			dpdkGRP = v
		} else if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PEER_IF="); ok {
			peerIF = v
		}
	}
	if dpdkPCI == "" {
		checks = append(checks, failCheck("a19-vfio-card-exec", "failed resolving DPDK_PCI from IOMMU NIC env", iommuPrepOut))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	if dpdkGRP == "" {
		checks = append(checks, failCheck("a19-vfio-card-exec", "failed resolving DPDK_GRP from IOMMU NIC env", iommuPrepOut))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	if peerIF == "" {
		checks = append(checks, failCheck("a19-vfio-card-exec", "failed resolving PEER_IF from IOMMU NIC env", iommuPrepOut))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}

	vppCard := `vpp {
    enabled true;
    api-socket /run/ze-vpp/api.sock;
    stats { socket-path /run/ze-vpp/stats.sock; }
    lcp { enabled true; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 64M; buffers 4096; hugepage-size 2M; }
    plugins { dpdk true; af-packet false; }
    dpdk {
        interface ` + dpdkPCI + ` { name dpdk0; }
    }
}`
	ethCfg := "interface {\n    backend vpp;\n    ethernet zedpdk0 {\n        os-name dpdk0;\n        unit default {\n            ipv4 { address [ " + systemdDPDKIfaceIP + " ]; }\n        }\n    }\n}\n"
	conf2 := p.buildZeConf(vppCard, ethCfg)
	if err := p.installZeConf(ctx, conf2); err != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: err.Error()}, err
	}
	if _, err := p.mustSSH(ctx, "start exec Ze with vfio-pci card and zero CAP_IPC_LOCK",
		"systemd-run --unit=ze-exec-a19-card.service -p User=ze -p Group=ze -p WorkingDirectory=/etc/ze -p TemporaryFileSystem=/run/systemd -p Environment=ZE_CONFIG_DIR=/etc/ze -p Environment=XDG_RUNTIME_DIR=/run/ze -p Environment=ZE_SSH_EPHEMERAL="+systemdGuestSSHAddr+" -p LimitMEMLOCK=infinity -p \"AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW\" -p \"CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW\" "+systemdLauncherPath+" start"); err != nil {
		return ScenarioReport{Scenario: ScenarioCapIPCLock, Error: err.Error()}, err
	}
	if err := p.awaitZeConnected(ctx); err != nil {
		checks = append(checks, failCheck("a19-vfio-card-exec", err.Error()))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}

	if _, err := p.mustSSH(ctx, "verify VFIO fd held, zero CAP_IPC_LOCK, and ping over DPDK card",
		`pid=$(pgrep -u ze -x vpp_main | head -n 1)
if [ -z "$pid" ]; then
  echo "missing ze vpp_main process" >&2
  ps -eo pid,uid,comm,args >&2
  exit 1
fi
grep -E '^CapEff:[[:space:]]*`+systemdCapExecWantHex+`$' /proc/"$pid"/status >/dev/null || { grep '^Cap' /proc/"$pid"/status >&2; exit 1; }
grep -F "Max locked memory" /proc/"$pid"/limits | grep -qi unlimited || { cat /proc/"$pid"/limits >&2; exit 1; }
python3 - "$pid" "/dev/vfio/`+dpdkGRP+`" <<'PY'
import glob, os, sys
pid, want = sys.argv[1], sys.argv[2]
fds = []
for f in glob.glob(f"/proc/{pid}/fd/*"):
    try:
        fds.append(os.readlink(f))
    except OSError:
        pass
assert want in fds, f"pid {pid} missing {want} in {fds}"
PY
ip netns del ze-dpdk-peer 2>/dev/null || true
ip netns add ze-dpdk-peer
ip -n ze-dpdk-peer link set lo up
ip link set dev `+peerIF+` netns ze-dpdk-peer
if command -v ethtool >/dev/null 2>&1; then
  ip netns exec ze-dpdk-peer ethtool -K `+peerIF+` tx off rx off >/dev/null 2>&1 || true
fi
ip -n ze-dpdk-peer link set dev `+peerIF+` up
ip -n ze-dpdk-peer addr add `+systemdDPDKPeerIP+` dev `+peerIF+`
for _i in $(seq 1 40); do
  if ip netns exec ze-dpdk-peer ping -c 2 -W 1 192.0.2.2 >/dev/null 2>&1; then
    echo "A19_VFIO_PING_OK"
    exit 0
  fi
  sleep 0.25
done
echo "A19_VFIO_PING_FAIL"
ip link show dev zedpdk0 || true
exit 1`); err != nil {
		checks = append(checks, failCheck("a19-vfio-card-exec", err.Error()))
		return finishScenario(ScenarioCapIPCLock, checks, ""), nil
	}
	checks = append(checks, passCheck("a19-vfio-card-exec",
		"exec VPP drove vfio-pci card "+dpdkPCI+" (/dev/vfio/"+dpdkGRP+") with CapEff="+systemdCapExecWantHex+" (zero CAP_IPC_LOCK), RLIMIT_MEMLOCK=unlimited, and forwarded ping (A-19)"))

	return finishScenario(ScenarioCapIPCLock, checks, "A-19 hugepages + emulated IOMMU vfio-pci card without CAP_IPC_LOCK verified"), nil
}

func awaitNewUnitInvocation(ctx context.Context, p *systemdGuestPool, prevInv string, timeout time.Duration) error {
	return p.await(ctx, systemdUnitName+" new InvocationID", timeout, func() (bool, string) {
		state, stErr := p.systemctlShow(ctx, systemdUnitName, "ActiveState")
		if stErr != nil {
			return false, "ActiveState err=" + stErr.Error()
		}
		if state != systemdActiveStateWord {
			return false, "ActiveState=" + state
		}
		inv, invErr := p.systemctlShow(ctx, systemdUnitName, "InvocationID")
		if invErr != nil {
			return false, "InvocationID err=" + invErr.Error()
		}
		if inv == "" {
			return false, "InvocationID empty"
		}
		if inv == prevInv {
			return false, "InvocationID=" + inv
		}
		return true, ""
	})
}

func failScenarioErr(scenario string, checks []CheckReport, checkName string, err error) (ScenarioReport, error) {
	checks = append(checks, failCheck(checkName, err.Error()))
	rep := finishScenario(scenario, checks, "")
	rep.Error = err.Error()
	return rep, err
}

func awaitGuestLoopAddr(ctx context.Context, p *systemdGuestPool, wantAddr string) error {
	err := p.await(ctx, "VPP loopback "+wantAddr, 20*time.Second, func() (bool, string) {
		out, cliErr := p.vppctl(ctx, "show interface addr")
		if cliErr != nil {
			return false, cliErr.Error()
		}
		if strings.Contains(out, wantAddr) {
			return true, ""
		}
		return false, out
	})
	if err == nil {
		return nil
	}
	diagRes, _ := p.ssh(ctx, "sudo bash -c 'systemctl status "+systemdZeUnit+" "+systemdUnitName+" --no-pager -l 2>&1 | tail -n 30; echo \"---journal ze---\"; journalctl -u "+systemdZeUnit+" --no-pager 2>&1 | grep -v \"INFO SSH \" | tail -n 30'", nil)
	return opererr.Wrap(err, err.Error(), strings.TrimSpace(diagRes.Stdout+"\n"+diagRes.Stderr), "ze show interface")
}
