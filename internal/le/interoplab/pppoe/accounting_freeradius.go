// Design: docs/architecture/testing/interop.md -- PPPoE accounting against FreeRADIUS
// Related: accounting_freeradius_judge.go -- the verdict over the server's detail files
// Related: register_accounting_freeradius.go -- registers this plan and checker
// Related: scenarios.go -- prepareZeAccessConcentrator, the Ze and pppd peers this plan extends
// Related: check_ac.go -- pppdDial, checkLCPAuthIPCP and checkTeardown, reused here
//
// pppoe-accounting-freeradius runs one PPPoE session from pppd 2.5.5 to Ze as
// the access concentrator, with FreeRADIUS 3.2.10 answering CHAP and recording
// every Accounting-Request it accepted. It is the real-peer proof that a PPPoE
// session produces one RADIUS accounting session (spec-lifecycle-invariants
// D-2): Ze's accountant reaches a PPPoE session only through the subevents
// topics pppoe.Subsystem publishes and the counter source it registers under
// subscriber.AccessPPPoE.

//go:build ze_l2tp

package pppoe

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	accountingScenario = "pppoe-accounting-freeradius"

	// radiusHost is the FreeRADIUS host octet on the lab's 172.30.0.0/24, the
	// address the scenario's ze.conf names. radiusPeerName is in pppoe.go.
	radiusHost = 3

	// accountingDetailPath and accessDetailPath are the files the scenario's
	// two detail instances write (mods-ze-detail; ${logdir} is
	// /var/log/freeradius in the pinned image).
	accountingDetailPath = "/var/log/freeradius/ze-detail"
	accessDetailPath     = "/var/log/freeradius/ze-auth-detail"

	// accountingPings is the ICMP Echo count of each traffic round, and
	// accountingPingPayload the payload of each, so each Echo-Request and each
	// Echo-Reply is an IPv4 packet of accountingPingPacket octets.
	accountingPings       = 10
	accountingPingPayload = 1000
	accountingPingPacket  = accountingPingPayload + 8 + 20

	// accountingStartTimeout bounds the wait for the Accounting-Start after
	// IPCP opened, accountingInterimTimeout the wait for the first
	// Interim-Update (acct-interval 60 in ze.conf, plus the server's write),
	// and accountingStopTimeout the wait for the Stop after pppd ended.
	accountingStartTimeout   = 30 * time.Second
	accountingInterimTimeout = 120 * time.Second
	accountingStopTimeout    = 45 * time.Second
)

// accountingPlan is the access-concentrator plan with FreeRADIUS added. The
// server starts first, so Ze's first Access-Request meets a listening socket.
func accountingPlan(source interoplab.ScenarioSource, suffix string) (interoplab.ScenarioPlan, error) {
	role, err := readRole(source.Directory)
	if err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	if role != roleZeAC {
		return interoplab.ScenarioPlan{}, fmt.Errorf("%s requires role %s", source.Name, roleZeAC)
	}
	server, err := accountingServerPeer(source, suffix)
	if err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	base, err := prepareZeAccessConcentrator(source, containerNames(suffix))
	if err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	// The accountant logs each record it sends and each answer at debug; the
	// subsystem is the plugin name with dots (plugin.CanonicalSubsystemName).
	base[0].Arguments = append(base[0].Arguments, "-e", "ze.log.l2tp.auth.radius=debug")
	peers := append([]interoplab.PeerConfig{server}, base...)
	plan := interoplab.ScenarioPlan{Source: source,
		Network: interoplab.NetworkSpec{Name: "ze-pppoe-" + suffix,
			Candidates: []interoplab.Subnet{{IPv4: netip.MustParsePrefix("172.30.0.0/24")}}},
		Peers: peers}
	for i := range peers {
		plan.Containers = append(plan.Containers, peers[i].Container)
	}
	return plan, nil
}

// accountingServerPeer is FreeRADIUS with the scenario's own four files. It
// holds no grant: it answers UDP and writes files in its own container.
func accountingServerPeer(source interoplab.ScenarioSource, suffix string) (interoplab.PeerConfig, error) {
	files := [...]struct{ name, target string }{
		{"clients.conf", "/etc/raddb/clients.conf"},
		{"site-default", "/etc/raddb/sites-enabled/default"},
		{"mods-ze-detail", "/etc/raddb/mods-enabled/ze_detail"},
		{"users", "/etc/raddb/mods-config/files/authorize"},
	}
	mounts := make([]interoplab.Mount, 0, len(files))
	for _, file := range files {
		path, err := requiredScenarioFile(source, file.name)
		if err != nil {
			return interoplab.PeerConfig{}, err
		}
		mounts = append(mounts, interoplab.Mount{Source: path, Target: file.target, ReadOnly: true})
	}
	return interoplab.PeerConfig{
		Name:      radiusPeerName,
		Container: "ze-pppoe-radius-" + suffix,
		Image:     interoplab.FreeRADIUSImageName,
		Host:      radiusHost,
		Mounts:    mounts,
		// -X keeps every decoded request on the container log, so a failed
		// scenario names what the server saw.
		Command: []string{"radiusd", "-f", "-X"},
		Ready: &interoplab.ReadyProbe{
			// 0714 is 1812, the authentication listener, and 0715 is 1813,
			// the accounting listener (site-default).
			Command:  []string{"sh", "-c", "grep -q ':0714 ' /proc/net/udp && grep -q ':0715 ' /proc/net/udp"},
			Timeout:  90 * time.Second,
			Interval: time.Second,
		},
	}, nil
}

// checkPPPoEAccountingFreeRADIUS dials one CHAP session, sends one round of
// traffic before the first Interim-Update and one after it, ends the session
// from pppd, and judges both detail files once the Stop arrived.
func checkPPPoEAccountingFreeRADIUS(ctx context.Context, check *interoplab.CheckContext) (err error) {
	if check == nil {
		return errors.New("PPPoE accounting checker has no check context")
	}
	if check.Lab == nil {
		return errors.New("PPPoE accounting checker has no lab")
	}
	lab := check.Lab
	defer func() {
		err = appendPPPDLog(ctx, lab, err)
		err = appendDiagnostics(ctx, lab, err, zeImageName, clientImageName, radiusPeerName)
	}()

	if err := waitZePPPoEConfigured(ctx, lab); err != nil {
		return fmt.Errorf("ze PPPoE AC did not bind its access interface: %w", err)
	}
	if err := waitZeRESTReady(ctx, lab); err != nil {
		return err
	}
	if err := pppdDial(ctx, lab, pppdPassword, pppoeService); err != nil {
		return err
	}
	sessions, err := waitZeSession(ctx, lab)
	if err != nil {
		return err
	}
	if err := checkDiscoverySession(sessions); err != nil {
		return err
	}
	iface, err := checkLCPAuthIPCP(ctx, lab)
	if err != nil {
		return err
	}
	facts, err := readAccountingFacts(ctx, lab, sessions[0].SID)
	if err != nil {
		return err
	}

	start, err := waitAccountingRecord(ctx, lab, accountingStartTimeout, acctStatusStart, "")
	if err != nil {
		return err
	}
	if err := accountingPingRound(ctx, lab, iface); err != nil {
		return err
	}
	if _, err := waitAccountingRecord(ctx, lab, accountingInterimTimeout, acctStatusInterim, start); err != nil {
		return err
	}
	if err := accountingPingRound(ctx, lab, iface); err != nil {
		return err
	}
	// pppd 2.5.5's handle_events turns SIGTERM into lcp_close(0, "User
	// request"), and its rp-pppoe plugin's PPPOEDisconnectDevice sends PADT:
	// either ends Ze's session as a User Request (RFC 2866 Section 5.10).
	if err := checkTeardown(ctx, lab); err != nil {
		return err
	}
	if _, err := waitAccountingRecord(ctx, lab, accountingStopTimeout, acctStatusStop, start); err != nil {
		return err
	}

	accounting, err := readDetail(ctx, lab, accountingDetailPath)
	if err != nil {
		return err
	}
	access, err := readDetail(ctx, lab, accessDetailPath)
	if err != nil {
		return err
	}
	return judgeAccounting(facts, accounting, access)
}

// readAccountingFacts reads what the records must name from the two peers that
// own it: the ifindex of Ze's access interface, and the client's MAC address,
// which sysfs prints as lower-case colon-separated octets.
func readAccountingFacts(ctx context.Context, lab interoplab.CheckerLab, sid int) (accountingFacts, error) {
	ifindexText, err := query(ctx, lab, zeImageName, []string{commandCat, "/sys/class/net/" + accessInterface + "/ifindex"})
	if err != nil {
		return accountingFacts{}, fmt.Errorf("read ze's %s ifindex: %w", accessInterface, err)
	}
	ifindex, err := strconv.Atoi(strings.TrimSpace(ifindexText))
	if err != nil {
		return accountingFacts{}, fmt.Errorf("ze's %s ifindex %q is not a number: %w", accessInterface, ifindexText, err)
	}
	mac, err := query(ctx, lab, clientImageName, []string{commandCat, "/sys/class/net/" + accessInterface + "/address"})
	if err != nil {
		return accountingFacts{}, fmt.Errorf("read the client's %s MAC address: %w", accessInterface, err)
	}
	return accountingFacts{sid: sid, ifindex: ifindex, clientMAC: strings.TrimSpace(mac)}, nil
}

// accountingPingRound sends accountingPings Echo-Requests across the session
// and requires every Echo-Reply, so the round's packet counts are known.
func accountingPingRound(ctx context.Context, lab interoplab.CheckerLab, iface string) error {
	result, err := exec(ctx, lab, clientImageName, []string{pingCommand,
		"-c", strconv.Itoa(accountingPings), "-i", "0.2", "-s", strconv.Itoa(accountingPingPayload),
		"-W", "3", "-I", iface, zeGateway})
	if err != nil {
		return fmt.Errorf("data: ping Ze gateway %s: %w", zeGateway, err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("data: %d ICMP Echo pairs did not all cross the PPPoE session to %s: %s",
			accountingPings, zeGateway, strings.TrimSpace(result.Stdout+result.Stderr))
	}
	return nil
}

// waitAccountingRecord waits for a record of status in the accounting detail
// file, and answers its Acct-Session-Id. A non-empty sessionID requires the
// record to carry it; an empty one takes the first record of status.
func waitAccountingRecord(ctx context.Context, lab interoplab.CheckerLab, timeout time.Duration,
	status, sessionID string,
) (string, error) {
	var found string
	var tb textbuf.Buffer
	description := tb.Str("an Accounting-Request of status ").Str(status).Str(" in FreeRADIUS's detail file").String()
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: timeout, Interval: time.Second, Description: description},
		func(probeCtx context.Context) ([]detailRecord, error) {
			return readDetail(probeCtx, lab, accountingDetailPath)
		},
		func(records []detailRecord) bool {
			for _, record := range records {
				got, _ := record.value(attrAcctStatusType)
				if got != status {
					continue
				}
				id, _ := record.value(attrAcctSessionID)
				if sessionID != "" && id != sessionID {
					continue
				}
				found = id
				return true
			}
			return false
		})
	if err != nil {
		return "", fmt.Errorf("FreeRADIUS recorded no %s: %w", description, err)
	}
	return found, nil
}

// readDetail reads one of the server's detail files from its container. A
// file the server has not written yet answers an error, which Wait retries.
func readDetail(ctx context.Context, lab interoplab.CheckerLab, path string) ([]detailRecord, error) {
	text, err := query(ctx, lab, radiusPeerName, []string{commandCat, path})
	if err != nil {
		return nil, fmt.Errorf("read FreeRADIUS's %s: %w", path, err)
	}
	return parseDetailRecords(text), nil
}
