// Design: docs/labs/pppoe-interop.md -- VPP crash recovery proof for real PPPoE sessions.
// Related: product_check.go -- shared product preparation, dial, session and traffic helpers.
package testvpppppoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const productRecoveryVPP = "recovery { alive-time 20; verify-time 6; deadline 45; long-read-time 30; }"

func productRestartPlan(root, work, suffix string) interoplab.ScenarioPlan {
	plan := productPlan(root, work, suffix, modePlain, 1)
	plan.Source.Name = "pppoe-vpp-restart"
	plan.Source.Checker = checkProductRestart
	for index := range plan.Peers {
		if plan.Peers[index].Name == clientPeer {
			plan.Peers[index].LogFiles = append(plan.Peers[index].LogFiles, productLog(1))
		}
	}
	return plan
}

// checkProductRestart proves Ze drains admitted PPPoE sessions when VPP dies
// unexpectedly (SIGKILL), raises doctor-pppoe-backend-lost, restarts VPP
// cleanly under a new PID, clears recovery warnings, and serves a fresh dial.
func checkProductRestart(ctx context.Context, check *interoplab.CheckContext) error {
	if check == nil {
		return errors.New("restart checker has no context")
	}
	if check.Lab == nil {
		return errors.New("restart checker has no peers")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	lab := check.Lab

	access, _, namespace, err := prepareProduct(ctx, check, modePlain)
	if err != nil {
		return err
	}
	config := productConfigExtra(access, namespace, productLocalAuth, productRecoveryVPP+"\n", "", "")
	if err := startProductDaemon(ctx, check, config); err != nil {
		return err
	}
	if err := waitProductInterfaces(ctx, lab, access); err != nil {
		return err
	}
	pid1, err := waitProductVPPPID(ctx, lab, 0)
	if err != nil {
		return err
	}
	if err := dialProduct(ctx, lab, accessDevice, "s3cr3t", 0); err != nil {
		return err
	}
	sessions1, err := waitProductSessions(ctx, lab, access, 1)
	if err != nil {
		return err
	}
	native1, err := productNativeSessions(ctx, lab, sessions1)
	if err != nil {
		return err
	}
	links1, err := waitProductLinks(ctx, lab, 1)
	if err != nil {
		return err
	}
	if err := productPopulation(sessions1, native1, links1, 1); err != nil {
		return err
	}
	if err := verifySingleTraffic(ctx, check, links1[0], sessions1[0].Name); err != nil {
		return err
	}

	// Kill VPP ungracefully while the subscriber session is forwarding.
	if _, err := query(ctx, lab, vppPeer, "kill", "-KILL", strconv.Itoa(pid1)); err != nil {
		return err
	}
	if _, err := waitProductSessions(ctx, lab, access, 0); err != nil {
		return fmt.Errorf("sessions did not drain after VPP SIGKILL: %w", err)
	}
	if _, err := waitText(ctx, lab, []string{readFileCommand, "/evidence/product-ze.log"}, "doctor-pppoe-backend-lost"); err != nil {
		return fmt.Errorf("doctor-pppoe-backend-lost not observed after VPP SIGKILL: %w", err)
	}
	pid2, err := waitProductVPPPID(ctx, lab, pid1)
	if err != nil {
		return fmt.Errorf("managed VPP did not restart with a new PID after SIGKILL of %d: %w", pid1, err)
	}
	if err := waitProductInterfaces(ctx, lab, access); err != nil {
		return fmt.Errorf("PPPoE access did not re-adopt after VPP restart (pid %d): %w", pid2, err)
	}
	if err := waitProductWarningsClear(ctx, lab, "doctor-pppoe-backend-lost", "doctor-pppoe-vpp-reconcile"); err != nil {
		return err
	}

	// Signal the pre-SIGKILL pppd and wait for it to exit and transmit PADT
	// before dialing a fresh subscriber on the same client MAC.
	_ = signalProductDial(ctx, lab, 0)
	if _, err := joinProductDial(ctx, lab, 0); err != nil {
		return fmt.Errorf("initial pppd did not exit before post-restart dial: %w", err)
	}
	if _, err := waitProductLinks(ctx, lab, 0); err != nil {
		return err
	}
	if err := dialProduct(ctx, lab, accessDevice, "s3cr3t", 1); err != nil {
		return err
	}
	sessions2, err := waitProductSessions(ctx, lab, access, 1)
	if err != nil {
		return err
	}
	native2, err := productNativeSessions(ctx, lab, sessions2)
	if err != nil {
		return err
	}
	links2, err := waitProductLinks(ctx, lab, 1)
	if err != nil {
		return err
	}
	if err := productPopulation(sessions2, native2, links2, 1); err != nil {
		return err
	}
	if err := verifySingleTraffic(ctx, check, links2[0], sessions2[0].Name); err != nil {
		return err
	}
	pidNow, err := waitProductVPPPID(ctx, lab, 0)
	if err != nil {
		return err
	}
	if pidNow != pid2 {
		return fmt.Errorf("VPP restarted again during post-recovery traffic: got pid %d, want %d", pidNow, pid2)
	}
	if _, err := query(ctx, lab, clientPeer, "pkill", "-TERM", "-x", pppdCommand); err != nil {
		return err
	}
	if err := waitProductEmpty(ctx, lab, access, namespace); err != nil {
		return err
	}
	return productRoutesGone(ctx, lab, links2)
}

func waitProductWarningsClear(ctx context.Context, lab interoplab.CheckerLab, codes ...string) error {
	_, _, err := interoplab.Wait(ctx, productWait("cleared lifecycle warnings"), func(ctx context.Context) ([]productWarningRow, error) {
		var raw json.RawMessage
		if err := readProduct(ctx, lab, "show warnings", &raw); err != nil {
			return nil, err
		}
		return parseProductWarnings(raw)
	}, func(rows []productWarningRow) bool {
		return !productHasWarningCode(rows, codes...)
	})
	return err
}

func verifySingleTraffic(ctx context.Context, check *interoplab.CheckContext, link productLink, session string) error {
	lab := check.Lab
	via, err := networkHost(check.Network.IPv4, 2)
	if err != nil {
		return err
	}
	traffic, err := networkHost(check.Network.IPv4, 4)
	if err != nil {
		return err
	}
	if _, err := query(ctx, lab, trafficPeer, "ip", "route", "replace", "10.20.0.0/24", "via", via); err != nil {
		return err
	}
	if _, err := query(ctx, lab, clientPeer, "ip", "route", "replace", traffic+"/32", "dev", link.Name); err != nil {
		return err
	}
	if _, err := query(ctx, lab, trafficPeer, pingCommand, "-n", "-c", "1", "-W", "3", link.Address); err != nil {
		return fmt.Errorf("traffic peer to %s: %w", link.Address, err)
	}
	beforeText, err := productCLI(ctx, lab, showCommand, "interface", session)
	if err != nil {
		return err
	}
	before, err := readPacketCounters(beforeText)
	if err != nil {
		return err
	}
	if _, err := query(ctx, lab, clientPeer, pingCommand, "-n", "-c", "2", "-W", "3", "-I", link.Address, traffic); err != nil {
		return fmt.Errorf("subscriber %s to traffic peer: %w", link.Address, err)
	}
	afterText, err := productCLI(ctx, lab, showCommand, "interface", session)
	if err != nil {
		return err
	}
	after, err := readPacketCounters(afterText)
	if err != nil {
		return err
	}
	if after.received <= before.received {
		return fmt.Errorf("native %s received did not move: before=%+v after=%+v", session, before, after)
	}
	if after.sent <= before.sent {
		return fmt.Errorf("native %s sent did not move: before=%+v after=%+v", session, before, after)
	}
	if strings.TrimSpace(afterText) == "" {
		return errors.New("empty native interface counters")
	}
	return nil
}
