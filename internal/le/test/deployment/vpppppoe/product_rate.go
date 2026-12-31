// Design: docs/labs/pppoe-interop.md -- VPP per-session policer and RADIUS CoA proof.
// Related: product_framed.go -- shared FreeRADIUS peer, NAS macvlan and detail reader.
package testvpppppoe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	radiusDetailPath = "/var/log/freeradius/ze-detail"
	rateCoAReqPath   = "/tmp/rate-coa-request"
	ratePolicyTop    = "policy {\n shaper default-policer {\n  mode policer;\n  download-rate 10mbit;\n  upload-rate 5mbit;\n }\n}\n"
	ratePPPoEExtra   = "shaper default-policer;"
)

func productRatePlan(root, work, suffix string) (interoplab.ScenarioPlan, error) {
	return productRADIUSPlan(root, work, suffix, "pppoe-vpp-ze-ac-radius-policer-coa", checkProductRate, rateUsers(), "rate-radius")
}

func rateUsers() string {
	return "alice\tCleartext-Password := \"s3cr3t\"\n\tFramed-Protocol = PPP\n"
}

func rateAuth(nas, server string) string {
	var text textbuf.Buffer
	return text.Str("auth { radius { nas-identifier ze-vpp-bng; coa-port 3799; server freeradius { address ").
		Str(server).Str("; port 1812; source-address ").Str(nas).Str("; key ").Str(radiusSecret).Str("; } } }").String()
}

// checkProductRate proves initial policy shaper mode policer installation on
// VPP, live RADIUS CoA rate replacement via radclient without restarting VPP,
// live traffic under the updated rate, and policer cleanup on session end.
func checkProductRate(ctx context.Context, check *interoplab.CheckContext) error {
	if check == nil {
		return errors.New("rate checker has no context")
	}
	if check.Lab == nil {
		return errors.New("rate checker has no peers")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	lab := check.Lab

	access, _, namespace, err := prepareProduct(ctx, check, modePlain)
	if err != nil {
		return err
	}
	if _, err := framedNAS(ctx, check); err != nil {
		return err
	}
	nas, err := networkHost(check.Network.IPv4, radiusNASHost)
	if err != nil {
		return err
	}
	server, err := networkHost(check.Network.IPv4, radiusHost)
	if err != nil {
		return err
	}
	config := productConfigExtra(access, namespace, rateAuth(nas, server), "", ratePPPoEExtra, ratePolicyTop)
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
	sessions, err := waitProductSessions(ctx, lab, access, 1)
	if err != nil {
		return err
	}
	native, err := productNativeSessions(ctx, lab, sessions)
	if err != nil {
		return err
	}
	links, err := waitProductLinks(ctx, lab, 1)
	if err != nil {
		return err
	}
	if err := productPopulation(sessions, native, links, 1); err != nil {
		return err
	}
	if err := verifySingleTraffic(ctx, check, links[0], sessions[0].Name); err != nil {
		return err
	}

	var prefixBuf textbuf.Buffer
	prefix := prefixBuf.Str("ze-pppoe/s").Uint(uint64(native[0].Index)).Byte('-').Uint(uint64(sessions[0].SID)).String()
	if err := waitProductPolicerCIR(ctx, lab, prefix+"/rx", 5000); err != nil {
		return err
	}
	if err := waitProductPolicerCIR(ctx, lab, prefix+"/tx", 10000); err != nil {
		return err
	}

	acctID, err := waitProductAcctSessionID(ctx, lab)
	if err != nil {
		return err
	}
	if err := sendRateCoA(ctx, lab, nas, acctID, "rate:20mbit/8mbit"); err != nil {
		return err
	}
	if err := waitProductPolicerCIR(ctx, lab, prefix+"/rx", 8000); err != nil {
		return err
	}
	if err := waitProductPolicerCIR(ctx, lab, prefix+"/tx", 20000); err != nil {
		return err
	}
	if err := verifySingleTraffic(ctx, check, links[0], sessions[0].Name); err != nil {
		return err
	}
	if err := assertUnchangedVPPPID(ctx, lab, pid1); err != nil {
		return err
	}

	if _, err := query(ctx, lab, clientPeer, "pkill", "-TERM", "-x", pppdCommand); err != nil {
		return err
	}
	if err := waitProductEmpty(ctx, lab, access, namespace); err != nil {
		return err
	}
	if err := productRoutesGone(ctx, lab, links); err != nil {
		return err
	}
	if err := waitProductPolicerAbsent(ctx, lab, prefix); err != nil {
		return err
	}
	return assertUnchangedVPPPID(ctx, lab, pid1)
}

func assertUnchangedVPPPID(ctx context.Context, lab interoplab.CheckerLab, wantPID int) error {
	gotPID, err := waitProductVPPPID(ctx, lab, 0)
	if err != nil {
		return err
	}
	if gotPID != wantPID {
		return fmt.Errorf("VPP PID changed during policer CoA lifecycle: got %d, want %d", gotPID, wantPID)
	}
	return nil
}

func waitProductPolicerCIR(ctx context.Context, lab interoplab.CheckerLab, name string, wantCIR uint64) error {
	_, _, err := interoplab.Wait(ctx, productWait("VPP policer "+name), func(ctx context.Context) (uint64, error) {
		out, err := productCLI(ctx, lab, showCommand, "policer")
		if err != nil {
			return 0, err
		}
		cir, ok := parseProductPolicerCIR(out, name)
		if !ok {
			return 0, fmt.Errorf("policer %q absent in VPP show policer: %s", name, strings.TrimSpace(out))
		}
		return cir, nil
	}, func(got uint64) bool { return got == wantCIR })
	return err
}

func waitProductPolicerAbsent(ctx context.Context, lab interoplab.CheckerLab, prefix string) error {
	_, _, err := interoplab.Wait(ctx, productWait("VPP policer removal "+prefix), func(ctx context.Context) (string, error) {
		return productCLI(ctx, lab, showCommand, "policer")
	}, func(out string) bool { return !strings.Contains(out, prefix) })
	return err
}

func waitProductAcctSessionID(ctx context.Context, lab interoplab.CheckerLab) (string, error) {
	acctID := ""
	_, _, err := interoplab.Wait(ctx, productWait("RADIUS Accounting-Start session id"), func(ctx context.Context) (string, error) {
		text, err := query(ctx, lab, radiusPeer, readFileCommand, radiusDetailPath)
		if err != nil {
			return "", err
		}
		return parseStartAcctSessionID(text), nil
	}, func(got string) bool {
		if got == "" {
			return false
		}
		acctID = got
		return true
	})
	return acctID, err
}

func parseStartAcctSessionID(text string) string {
	status := ""
	sessionID := ""
	for line := range strings.SplitSeq(text+"\n\n", "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), " = ")
		if !found {
			if status == "Start" && sessionID != "" {
				return sessionID
			}
			status, sessionID = "", ""
			continue
		}
		switch name {
		case "Acct-Status-Type":
			status = value
		case "Acct-Session-Id":
			sessionID = strings.Trim(value, "\"")
		}
	}
	return ""
}

func sendRateCoA(ctx context.Context, lab interoplab.CheckerLab, nas, acctSessionID, filterID string) error {
	var body textbuf.Buffer
	body.Str("Acct-Session-Id = ").Quoted(acctSessionID).Byte('\n').
		Str("Event-Timestamp = ").Int(time.Now().Unix()).Byte('\n').
		Str("Message-Authenticator = 0x00\n").
		Str("Filter-Id = ").Quoted(filterID).Byte('\n')
	if _, err := lab.Exec(ctx, radiusPeer, []string{"sh", "-c", "printf '%s' \"$1\" > " + rateCoAReqPath, "coa", body.String()}, nil); err != nil {
		return err
	}
	res, err := lab.Exec(ctx, radiusPeer, []string{"radclient", "-x", "-r", "1", "-t", "5", "-f", rateCoAReqPath, nas + ":3799", "coa", radiusSecret}, nil)
	output := res.Stdout + res.Stderr
	if err != nil {
		return fmt.Errorf("radclient CoA failed: %w: %s", err, output)
	}
	if !strings.Contains(output, "Received CoA-ACK") {
		return fmt.Errorf("radclient did not receive CoA-ACK: %s", output)
	}
	return nil
}
