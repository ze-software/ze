// Design: docs/architecture/fleet-config.md -- end-to-end hub-to-device command relay verification
// Related: register_managed_fleet_command_relay.go -- registers managed/fleet-command-relay
// Related: misc_fixture_managed_fleet_hold.go -- fleetHoldRunWithHubConfig, fleetHoldScenario
// Related: misc_fixture_managed_fleet_divergence_scope.go -- fleetScopeOperator

package fixture

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	fleetRelayDeniedUser = "relay-denied-op"
	fleetRelayLabel      = "rack=r1"
	fleetRelayMCPToken   = "admin-relay-mcp-token" // #nosec G101 -- test fixture secret for local MCP listener
)

type fleetRelaySurfacePorts struct {
	web  string
	rest string
	grpc string
	mcp  string
}

func buildFleetRelayHubConfig(ports fleetRelaySurfacePorts) func(sshPort, pluginPort, managedPort string) string {
	return func(sshPort, pluginPort, managedPort string) string {
		const password = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" // #nosec G101 -- test fixture bcrypt hash for shared "testpass"
		var b textbuf.Buffer
		b.Str("system {\n    authentication {\n")
		b.Str("        user admin { password \"").Str(password).Str("\"; profile [ admin ]; }\n")
		b.Str("        user ").Str(fleetRelayDeniedUser).Str(" { password \"").Str(password).Str("\"; profile [ read-only ]; }\n")
		b.Str("    }\n    authorization {\n")
		b.Str("        profile admin { run { default-action allow; } edit { default-action allow; } }\n")
		b.Str("    }\n}\n")
		b.Str("environment {\n")
		b.Str("    ssh { enabled true; server main { ip 127.0.0.1; port ").Str(sshPort).Str("; } }\n")
		b.Str("    web { enabled true; server main { ip 127.0.0.1; port ").Str(ports.web).Str("; } }\n")
		b.Str("    api-server {\n")
		b.Str("        rest { enabled true; server main { ip 127.0.0.1; port ").Str(ports.rest).Str("; } }\n")
		b.Str("        grpc { enabled true; server main { ip 127.0.0.1; port ").Str(ports.grpc).Str("; } }\n")
		b.Str("    }\n")
		b.Str("    mcp {\n")
		b.Str("        enabled true;\n        auth-mode secret-list;\n")
		b.Str("        identity admin { secret \"").Str(fleetRelayMCPToken).Str("\"; }\n")
		b.Str("        server main { ip 127.0.0.1; port ").Str(ports.mcp).Str("; }\n")
		b.Str("    }\n}\n")
		b.Str("bus {\n    hub {\n")
		b.Str("        server local { ip 127.0.0.1; port ").Str(pluginPort).Str("; secret \"").Str(caTrustPluginSecret).Str("\"; }\n")
		b.Str("        server remote-fleet { ip 127.0.0.1; port ").Str(managedPort).Str("; secret \"").Str(caTrustHubSecret).Str("\";\n")
		b.Str("            client ").Str(caTrustClientName).Str(" { secret \"").Str(caTrustClientSecret).Str("\"; label rack { value r1; } }\n")
		b.Str("        }\n    }\n}\n")
		b.Str("bgp {\n    session { asn { local 65000; } }\n    router-id 10.0.0.1\n}\n")
		return b.String()
	}
}

type fleetRelayDeviceRow struct {
	Name         string `json:"name"`
	Connected    bool   `json:"connected"`
	RelayGrant   string `json:"relay-grant"`
	RelayProfile string `json:"relay-profile"`
}

// managedFleetCommandRelayDriver exercises hub-to-device command relay end to end
// across real hub and device daemons: relay-grant/profile status (AC-27), no-grant
// refusal (AC-3), live grant and profile switching without reconnect (AC-5, AC-16),
// read parity and outer pipes across SSH/web/REST/gRPC/MCP (AC-1), built-in read-only
// and admin profiles (AC-2, AC-18), hub RBAC denial (AC-4), help and label group read
// (AC-12), inner-line completion over SSH and /cli/complete (AC-26), relayed
// request fleet disable refusal (AC-19), monitor fleet command stream (AC-6, AC-23),
// mid-stream connection loss, and command.relay audit records (AC-8).
func managedFleetCommandRelayDriver(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: managed/fleet-command-relay <hub-ssh-port> <hub-plugin-port> <hub-managed-port>")
	}
	managedNum, err := strconv.Atoi(args[2])
	if err != nil {
		return fmt.Errorf("hub-managed-port %q: %w", args[2], err)
	}
	extraPorts, _, err := runner.ReservePorts(managedNum+10, 4)
	if err != nil {
		return fmt.Errorf("reserve web/rest/grpc/mcp ports: %w", err)
	}
	defer extraPorts.Release()

	surfaces := fleetRelaySurfacePorts{
		web:  strconv.Itoa(extraPorts.Start),
		rest: strconv.Itoa(extraPorts.Start + 1),
		grpc: strconv.Itoa(extraPorts.Start + 2),
		mcp:  strconv.Itoa(extraPorts.Start + 3),
	}
	sshPort := args[0]

	return fleetHoldRunWithHubConfig(ctx, "managed/fleet-command-relay", args, true, buildFleetRelayHubConfig(surfaces),
		func(ctx context.Context, s *fleetHoldScenario) error {
			for _, probe := range []struct {
				port  string
				label string
			}{
				{surfaces.web, "web"},
				{surfaces.rest, "REST"},
				{surfaces.grpc, "gRPC"},
				{surfaces.mcp, "MCP"},
			} {
				if err := lsWaitTCPReady(ctx, probe.port, probe.label); err != nil {
					return err
				}
			}
			err := s.withDevice(ctx, func(dev *cachedBootDaemon) error {
				return s.verifyFullCommandRelay(ctx, dev, sshPort, surfaces)
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "OK: fleet command relay verified finite read, device and hub denials, built-in read-only profile, audit, and live config push, plus five-surface parity, help, label run, completion, profile reload, disable refusal, monitor, and disconnect") //nolint:errcheck // fixture progress line
			return nil
		})
}

func (s *fleetHoldScenario) verifyFullCommandRelay(ctx context.Context, dev *cachedBootDaemon, sshPort string, surfaces fleetRelaySurfacePorts) error {
	if err := s.waitRelayDeviceGrant(ctx, "not-granted", "none"); err != nil {
		return err
	}
	if err := s.verifySingleDeviceDetailGrant(ctx, "not-granted", "none"); err != nil {
		return err
	}

	// AC-3: device connected with no relay-profile refuses with the grant line.
	noGrantOut, noGrantErr := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` run "show fleet"`)
	if noGrantErr == nil {
		return fmt.Errorf("expected refusal when device has no relay-profile, got:\n%s", noGrantOut)
	}
	if !strings.Contains(noGrantOut, "relay-profile") {
		return fmt.Errorf("no-grant refusal missing relay-profile fix:\n%s", noGrantOut)
	}

	// Push configuration adding built-in read-only relay-profile (with no system authorization block: AC-18).
	grantedCfg := strings.Replace(s.config(restoreClientServedRouterID), "source-address auto;", "source-address auto; relay-profile read-only;", 1)
	if err := s.hubImportBytes(ctx, []byte(grantedCfg)); err != nil {
		return fmt.Errorf("push granted relay-profile config: %w", err)
	}
	if err := s.waitRelayDeviceGrant(ctx, "granted", "read-only"); err != nil {
		return err
	}
	if err := s.verifySingleDeviceDetailGrant(ctx, "granted", "read-only"); err != nil {
		return err
	}

	// AC-1 & AC-18: hub relayed read answers identical device state, and hub pipe runs on outer answer.
	relayedRaw, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` run "show fleet" | json compact`)
	if err != nil {
		return fmt.Errorf("relayed read failed: %w\n%s", err, relayedRaw)
	}
	localRaw, err := storageLiveRequest(ctx, s.deviceOperator.env, "show fleet | json compact")
	if err != nil {
		return fmt.Errorf("local device read failed: %w\n%s", err, localRaw)
	}
	var relayedStatus, localStatus map[string]any
	if decErr := fleetDivergenceDecode(relayedRaw, &relayedStatus); decErr != nil {
		return fmt.Errorf("decode relayed show fleet: %w\n%s", decErr, relayedRaw)
	}
	if decErr := fleetDivergenceDecode(localRaw, &localStatus); decErr != nil {
		return fmt.Errorf("decode local show fleet: %w\n%s", decErr, localRaw)
	}
	for _, field := range []string{"managed", "client", "hub-name", "relay-grant", "relay-profile", "active-hash"} {
		if fmt.Sprint(relayedStatus[field]) != fmt.Sprint(localStatus[field]) {
			return fmt.Errorf("relayed %s=%v does not match device %v", field, relayedStatus[field], localStatus[field])
		}
	}
	wantHash := fmt.Sprint(localStatus["active-hash"])

	// Multi-surface finite parity across SSH, Web (/cli/terminal), REST, gRPC, and MCP.
	webClient, webCookie, err := s.verifyMultiSurfaceRelay(ctx, surfaces, wantHash)
	if err != nil {
		return err
	}

	// AC-12: device help and label group read.
	if err := s.verifyHelpAndGroupRead(ctx, wantHash); err != nil {
		return err
	}

	// AC-26: inner-line completion via SSH and Web /cli/complete.
	if err := s.verifyRelayCompletionSurfaces(ctx, webClient, surfaces.web, webCookie); err != nil {
		return err
	}

	// AC-2 & AC-18: built-in read-only profile denies operate changes on device.
	opOut, opErr := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` operate "request reload"`)
	if opErr == nil {
		return fmt.Errorf("expected built-in read-only profile refusal for operate, got:\n%s", opOut)
	}
	if !strings.Contains(opOut, plugin.UnauthorizedMessage) {
		return fmt.Errorf("unexpected operate refusal under read-only profile:\n%s", opOut)
	}

	// AC-4 & AC-23: hub caller without relay permission is denied before reaching device (finite & stream).
	deniedEnv := fleetScopeOperator(s.hubOperator, fleetRelayDeniedUser)
	hubDeniedOut, hubDeniedErr := storageLiveRequest(ctx, deniedEnv, `request fleet command device `+caTrustClientName+` run "show fleet"`)
	if hubDeniedErr == nil {
		return fmt.Errorf("expected hub authorization denial for %s, got:\n%s", fleetRelayDeniedUser, hubDeniedOut)
	}
	if err := verifyGRPCMonitorDenied(ctx, surfaces.grpc); err != nil {
		return err
	}

	// AC-8: hub audit log records command.relay entries without inner command text.
	rows, rawAudit, err := s.waitAuditRows(ctx, " | limit type "+managedhub.FleetAuditCommandRelay, func(got []fleetAuditFixtureRow) bool {
		for i := range got {
			r := &got[i]
			if r.Actor == fleetRelayDeniedUser && r.Outcome == managedhub.FleetAuditOutcomeDenied &&
				r.Device == caTrustClientName && r.Metadata["refusal-kind"] == "authorization" {
				return len(got) >= 3
			}
		}
		return false
	}, "command.relay audit entries including pre-dispatch denial")
	if err != nil {
		return err
	}
	for _, secretText := range []string{"request reload", "show fleet", "monitor event"} {
		if strings.Contains(rawAudit, secretText) {
			return fmt.Errorf("hub audit leaked inner command text %q:\n%s", secretText, rawAudit)
		}
	}
	if rows[0].Metadata["op-id"] == "" {
		return fmt.Errorf("command.relay audit entry missing op-id metadata:\n%s", rawAudit)
	}

	// AC-16 & AC-5: upgrade relay-profile live to admin while changing router-id without restarting device.
	adminCfg := strings.Replace(s.config(fleetHoldChangedRouterID), "source-address auto;", "source-address auto; relay-profile admin;", 1)
	if err := s.hubImportBytes(ctx, []byte(adminCfg)); err != nil {
		return fmt.Errorf("push admin relay-profile config: %w", err)
	}
	if err := s.waitRelayDeviceGrant(ctx, "granted", "admin"); err != nil {
		return err
	}
	pushedHash := managedVersionHash([]byte(adminCfg))
	if err := s.waitRelayedActiveHash(ctx, pushedHash); err != nil {
		return err
	}

	// AC-19: relayed request fleet disable under admin grant is refused while keeping hub session alive.
	disableOut, disableErr := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` operate "request fleet disable"`)
	if disableErr == nil {
		return fmt.Errorf("expected relayed fleet disable refusal under admin grant, got:\n%s", disableOut)
	}
	if !strings.Contains(disableOut, "ze request fleet disable") {
		return fmt.Errorf("relayed fleet disable refusal missing local command fix:\n%s", disableOut)
	}
	if err := s.waitRelayedActiveHash(ctx, pushedHash); err != nil {
		return err
	}

	// AC-6, AC-23 & connection loss: stream monitor event over SSH relay, then kill device mid-stream.
	return s.verifyMonitorAndDisconnect(ctx, dev, sshPort)
}

func (s *fleetHoldScenario) verifyMultiSurfaceRelay(ctx context.Context, surfaces fleetRelaySurfacePorts, wantHash string) (*http.Client, string, error) {
	relayCmd := `request fleet command device ` + caTrustClientName + ` run "show fleet"`

	// REST /api/v1/execute
	restCode, restBody, err := lsRESTExecute(ctx, surfaces.rest, "admin:"+lsTestPassword, relayCmd)
	if err != nil {
		return nil, "", fmt.Errorf("REST execute failed: %w", err)
	}
	if restCode != http.StatusOK {
		return nil, "", fmt.Errorf("REST relay answer code=%d:\n%s", restCode, restBody)
	}
	if !strings.Contains(restBody, wantHash) {
		return nil, "", fmt.Errorf("REST relay answer missing %s:\n%s", wantHash, restBody)
	}

	// gRPC Execute
	grpcConn, err := lsNewGRPCClient(surfaces.grpc)
	if err != nil {
		return nil, "", fmt.Errorf("dial hub gRPC: %w", err)
	}
	defer grpcConn.Close() //nolint:errcheck // fixture connection
	gResp, gCode, gMsg, gErr := relayGRPCExecute(ctx, grpcConn, "admin:"+lsTestPassword, relayCmd)
	if gErr != nil {
		return nil, "", fmt.Errorf("gRPC relay failed (code=%s msg=%s err=%w)", gCode, gMsg, gErr)
	}
	if gCode != codes.OK {
		return nil, "", fmt.Errorf("gRPC relay code=%s msg=%s data=%q", gCode, gMsg, string(gResp.GetData()))
	}
	if !strings.Contains(string(gResp.GetData()), wantHash) {
		return nil, "", fmt.Errorf("gRPC relay data=%q missing %s", string(gResp.GetData()), wantHash)
	}

	// MCP tools/call ze_execute
	mcpCode, mcpBody, err := relayMCPExecute(ctx, surfaces.mcp, fleetRelayMCPToken, relayCmd)
	if err != nil {
		return nil, "", fmt.Errorf("MCP execute failed: %w", err)
	}
	if mcpCode != http.StatusOK {
		return nil, "", fmt.Errorf("MCP relay code=%d:\n%s", mcpCode, mcpBody)
	}
	if !strings.Contains(mcpBody, wantHash) {
		return nil, "", fmt.Errorf("MCP relay missing %s:\n%s", wantHash, mcpBody)
	}

	// Web login + /cli/terminal
	webClient, closeIdle := lsNewHTTPSClient()
	defer closeIdle()
	loginResp, err := lsWebFormLogin(ctx, webClient, surfaces.web, "admin", lsTestPassword)
	if err != nil {
		return nil, "", fmt.Errorf("web login failed (status=%d): %w", loginResp.status, err)
	}
	if loginResp.cookie == "" {
		return nil, "", fmt.Errorf("web login empty session cookie (status=%d)", loginResp.status)
	}
	termCode, termBody, err := relayWebTerminal(ctx, webClient, surfaces.web, loginResp.cookie, relayCmd)
	if err != nil {
		return nil, "", fmt.Errorf("web /cli/terminal failed: %w", err)
	}
	if termCode != http.StatusOK {
		return nil, "", fmt.Errorf("web /cli/terminal code=%d:\n%s", termCode, termBody)
	}
	if !strings.Contains(termBody, wantHash) {
		return nil, "", fmt.Errorf("web /cli/terminal missing %s:\n%s", wantHash, termBody)
	}
	return webClient, loginResp.cookie, nil
}

func (s *fleetHoldScenario) verifyHelpAndGroupRead(ctx context.Context, wantHash string) error {
	helpListOut, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` help | json compact`)
	if err != nil {
		return fmt.Errorf("device help list failed: %w\n%s", err, helpListOut)
	}
	if !strings.Contains(helpListOut, "show fleet") {
		return fmt.Errorf("device help list missing show fleet:\n%s", helpListOut)
	}

	helpCmdOut, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` help "show fleet" | json compact`)
	if err != nil {
		return fmt.Errorf("device help 'show fleet' failed: %w\n%s", err, helpCmdOut)
	}
	if !strings.Contains(helpCmdOut, "show fleet") {
		return fmt.Errorf("device help 'show fleet' unexpected output:\n%s", helpCmdOut)
	}

	groupOut, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command label `+fleetRelayLabel+` run "show fleet" | json compact`)
	if err != nil {
		return fmt.Errorf("label group read failed: %w\n%s", err, groupOut)
	}
	for _, want := range []string{`"label":"` + fleetRelayLabel + `"`, `"device":"` + caTrustClientName + `"`, `"status":"done"`, wantHash} {
		if !strings.Contains(groupOut, want) {
			return fmt.Errorf("label group read missing %s:\n%s", want, groupOut)
		}
	}
	return nil
}

func (s *fleetHoldScenario) verifyRelayCompletionSurfaces(ctx context.Context, _ *http.Client, webPort, cookie string) error {
	devCompOut, err := storageLiveRequest(ctx, s.hubOperator, `system command complete args "request fleet command device" "" | json compact`)
	if err != nil {
		return fmt.Errorf("SSH device complete args failed: %w\n%s", err, devCompOut)
	}
	if !strings.Contains(devCompOut, `"`+caTrustClientName+`"`) {
		return fmt.Errorf("SSH device completion missing %s:\n%s", caTrustClientName, devCompOut)
	}

	sshCompOut, err := storageLiveRequest(ctx, s.hubOperator, `system command complete args "request fleet command device `+caTrustClientName+` run" "show " | json compact`)
	if err != nil {
		return fmt.Errorf("SSH complete args failed: %w\n%s", err, sshCompOut)
	}
	if !strings.Contains(sshCompOut, `"fleet"`) {
		return fmt.Errorf("SSH completion missing 'fleet':\n%s", sshCompOut)
	}

	webClient, closeIdle := lsNewHTTPSClient()
	defer closeIdle()
	q := url.Values{
		fieldInput: {`request fleet command device ` + caTrustClientName + ` run "show `},
		fieldMode:  {commandOutcomeOperationalMode},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lsWebURL(webPort, "/cli/complete?"+q.Encode()), http.NoBody)
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", "ze-session="+cookie)
	resp, err := webClient.Do(req)
	if err != nil {
		return fmt.Errorf("web /cli/complete request failed: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // fixture probe
	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("web /cli/complete returned HTTP %d: %s", resp.StatusCode, string(rawBody))
	}
	bodyText := string(rawBody)
	if !strings.Contains(bodyText, `"insert"`) {
		return fmt.Errorf("web /cli/complete missing insert field: %s", bodyText)
	}
	if !strings.Contains(bodyText, `"before"`) {
		return fmt.Errorf("web /cli/complete missing before field: %s", bodyText)
	}
	if !strings.Contains(bodyText, `fleet`) {
		return fmt.Errorf("web /cli/complete missing fleet candidate: %s", bodyText)
	}
	return nil
}

type relayMonitorReaderResult struct {
	err error
}

func readMonitorStreamLines(r io.Reader, headerReady chan<- string, lineErr chan<- error) {
	scanner := bufio.NewScanner(r)
	sentHeader := false
	for scanner.Scan() {
		if !sentHeader {
			sentHeader = true
			headerReady <- scanner.Text()
		}
	}
	lineErr <- scanner.Err()
}

func waitRelayMonitorSession(sess *ssh.Session, done chan<- relayMonitorReaderResult) {
	done <- relayMonitorReaderResult{err: sess.Wait()}
}

func (s *fleetHoldScenario) verifyMonitorAndDisconnect(ctx context.Context, dev *cachedBootDaemon, sshPort string) error {
	cfg := &ssh.ClientConfig{
		User:            "admin",
		Auth:            []ssh.AuthMethod{ssh.Password(lsTestPassword)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // loopback fixture
		Timeout:         10 * time.Second,
	}
	conn, err := ssh.Dial("tcp", "127.0.0.1:"+sshPort, cfg)
	if err != nil {
		return fmt.Errorf("dial hub SSH for monitor: %w", err)
	}
	defer conn.Close() //nolint:errcheck // fixture cleanup

	sess, err := conn.NewSession()
	if err != nil {
		return fmt.Errorf("open monitor SSH session: %w", err)
	}
	defer sess.Close() //nolint:errcheck // fixture cleanup

	stdout, err := sess.StdoutPipe()
	if err != nil {
		return err
	}
	var stderrBuf bytes.Buffer
	sess.Stderr = &stderrBuf

	if err := sess.Start(`monitor fleet command device ` + caTrustClientName + ` run "monitor event"`); err != nil {
		return fmt.Errorf("start monitor fleet command: %w", err)
	}

	headerReady := make(chan string, 1)
	scanErr := make(chan error, 1)
	waitDone := make(chan relayMonitorReaderResult, 1)
	go readMonitorStreamLines(stdout, headerReady, scanErr)
	go waitRelayMonitorSession(sess, waitDone)

	select {
	case <-headerReady:
	case <-time.After(15 * time.Second):
		return fmt.Errorf("monitor fleet command did not emit header line in time; stderr=%s", stderrBuf.String())
	case res := <-waitDone:
		return fmt.Errorf("monitor fleet command exited early (%w): stderr=%s", res.err, stderrBuf.String())
	case <-ctx.Done():
		return ctx.Err()
	}

	// Kill the device mid-stream to exercise immediate connection loss during output;
	// leave dev.done unconsumed for s.withDevice's deferred stopManagedProcess reap.
	if dev.command.Process != nil {
		_ = syscall.Kill(-dev.command.Process.Pid, syscall.SIGKILL)
	}

	select {
	case res := <-waitDone:
		errText := strings.ToLower(stderrBuf.String())
		if res.err != nil {
			errText += " " + strings.ToLower(res.err.Error())
		}
		if res.err == nil && !strings.Contains(errText, "disconnected") && !strings.Contains(errText, "lost") {
			return fmt.Errorf("expected disconnect failure after device stopped, got stderr=%q", stderrBuf.String())
		}
	case <-time.After(15 * time.Second):
		return fmt.Errorf("monitor fleet command did not stop after device disconnected; stderr=%s", stderrBuf.String())
	case <-ctx.Done():
		return ctx.Err()
	}

	if err := s.waitRelayDeviceOffline(ctx); err != nil {
		return err
	}
	return nil
}

func (s *fleetHoldScenario) waitRelayDeviceOffline(ctx context.Context) error {
	var last string
	ok := Poll(ctx, fleetHoldFollowAttempts, fleetStatusPollDelay, func() bool {
		raw, err := storageLiveRequest(ctx, s.hubOperator, "show fleet devices | json compact")
		if err != nil {
			last = err.Error() + ": " + raw
			return false
		}
		var rows []fleetRelayDeviceRow
		if err := fleetDivergenceDecode(raw, &rows); err != nil {
			last = raw
			return false
		}
		last = raw
		return len(rows) == 1 && !rows[0].Connected
	})
	if !ok {
		return fmt.Errorf("hub did not mark %s disconnected after device stop: %s", caTrustClientName, last)
	}
	return nil
}

func (s *fleetHoldScenario) verifySingleDeviceDetailGrant(ctx context.Context, wantGrant, wantProfile string) error {
	raw, err := storageLiveRequest(ctx, s.hubOperator, "show fleet device | limit name "+caTrustClientName+" | json compact")
	if err != nil {
		return fmt.Errorf("show fleet device failed: %w\n%s", err, raw)
	}
	var doc fleetRelayDeviceRow
	if err := fleetDivergenceDecode(raw, &doc); err != nil {
		return fmt.Errorf("decode show fleet device: %w\n%s", err, raw)
	}
	if doc.RelayGrant != wantGrant {
		return fmt.Errorf("show fleet device relay-grant=%q, want %q\n%s", doc.RelayGrant, wantGrant, raw)
	}
	if doc.RelayProfile != wantProfile {
		return fmt.Errorf("show fleet device relay-profile=%q, want %q\n%s", doc.RelayProfile, wantProfile, raw)
	}
	return nil
}

func verifyGRPCMonitorDenied(ctx context.Context, grpcPort string) error {
	conn, err := lsNewGRPCClient(grpcPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture cleanup
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reqCtx = metadata.AppendToOutgoingContext(reqCtx, "authorization", "Bearer "+fleetRelayDeniedUser+":"+lsTestPassword)
	client := zepb.NewZeServiceClient(conn)
	stream, err := client.Stream(reqCtx, &zepb.CommandRequest{
		Command: `monitor fleet command device ` + caTrustClientName + ` run "monitor event"`,
	})
	if err == nil {
		_, err = stream.Recv()
	}
	if err == nil {
		return fmt.Errorf("expected gRPC monitor permission denial for %s", fleetRelayDeniedUser)
	}
	if st, ok := status.FromError(err); ok && st.Code() == codes.OK {
		return fmt.Errorf("expected non-OK gRPC status for denied monitor user, got OK")
	}
	return nil
}

func relayGRPCExecute(ctx context.Context, conn *grpc.ClientConn, bearerValue, cmd string) (*zepb.CommandResponse, codes.Code, string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reqCtx = metadata.AppendToOutgoingContext(reqCtx, "authorization", "Bearer "+bearerValue)
	client := zepb.NewZeServiceClient(conn)
	resp, err := client.Execute(reqCtx, &zepb.CommandRequest{Command: cmd})
	if err != nil {
		st := status.Convert(err)
		return nil, st.Code(), st.Message(), err
	}
	return resp, codes.OK, "", nil
}

type relayMCPClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type relayMCPMeta struct {
	ProtocolVersion    string             `json:"io.modelcontextprotocol/protocolVersion"`
	ClientCapabilities struct{}           `json:"io.modelcontextprotocol/clientCapabilities"`
	ClientInfo         relayMCPClientInfo `json:"io.modelcontextprotocol/clientInfo"`
}

type relayMCPCallParams struct {
	Meta      relayMCPMeta      `json:"_meta"`
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments"`
}

type relayMCPCallRequest struct {
	JSONRPC string             `json:"jsonrpc"`
	ID      int                `json:"id"`
	Method  string             `json:"method"`
	Params  relayMCPCallParams `json:"params"`
}

const (
	fleetRelayJSONRPCVersion = "2.0"
	fleetRelayMCPToolsCall   = "tools/call"
)

func relayMCPExecute(ctx context.Context, port, token, cmd string) (int, string, error) {
	bodyObj := relayMCPCallRequest{
		JSONRPC: fleetRelayJSONRPCVersion,
		ID:      1,
		Method:  fleetRelayMCPToolsCall,
		Params: relayMCPCallParams{
			Meta: relayMCPMeta{
				ProtocolVersion: lsMCPVersion,
				ClientInfo: relayMCPClientInfo{
					Name:    "ze-relay-fixture",
					Version: "1.0",
				},
			},
			Name:      diagToolExecute,
			Arguments: map[string]string{fieldCommand: cmd},
		},
	}
	encoded, err := json.Marshal(bodyObj)
	if err != nil {
		return 0, "", err
	}
	endpoint := "http://127.0.0.1:" + port + "/mcp"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", lsMCPVersion)
	req.Header.Set("Mcp-Method", fleetRelayMCPToolsCall)
	req.Header.Set("Mcp-Name", diagToolExecute)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close() //nolint:errcheck // fixture probe
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(raw), nil
}

func relayWebTerminal(ctx context.Context, client *http.Client, webPort, cookie, cmd string) (int, string, error) {
	form := url.Values{fieldCommand: {cmd}, fieldMode: {commandOutcomeOperationalMode}}
	base := "https://127.0.0.1:" + webPort
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/cli/terminal", strings.NewReader(form.Encode()))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Cookie", "ze-session="+cookie)
	req.Header.Set("Origin", base)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close() //nolint:errcheck // fixture probe
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(raw), nil
}

func (s *fleetHoldScenario) waitRelayedActiveHash(ctx context.Context, wantHash string) error {
	var last string
	ok := Poll(ctx, fleetHoldFollowAttempts, fleetStatusPollDelay, func() bool {
		raw, err := storageLiveRequest(ctx, s.hubOperator, `request fleet command device `+caTrustClientName+` run "show fleet" | json compact`)
		if err != nil {
			last = err.Error() + ": " + raw
			return false
		}
		var doc map[string]any
		if jsonErr := json.Unmarshal([]byte(raw[max(0, strings.IndexByte(raw, '{')):]), &doc); jsonErr != nil {
			last = raw
			return false
		}
		last = raw
		return fmt.Sprint(doc["active-hash"]) == wantHash
	})
	if !ok {
		return fmt.Errorf("device did not apply config push with active-hash %s: %s", wantHash, last)
	}
	return nil
}

func (s *fleetHoldScenario) waitRelayDeviceGrant(ctx context.Context, wantGrant, wantProfile string) error {
	var last string
	ok := Poll(ctx, fleetHoldFollowAttempts, fleetStatusPollDelay, func() bool {
		raw, err := storageLiveRequest(ctx, s.hubOperator, "show fleet devices | json compact")
		if err != nil {
			last = err.Error() + ": " + raw
			return false
		}
		var rows []fleetRelayDeviceRow
		if err := fleetDivergenceDecode(raw, &rows); err != nil {
			last = raw
			return false
		}
		last = raw
		if len(rows) != 1 {
			return false
		}
		return rows[0].Name == caTrustClientName && rows[0].Connected &&
			rows[0].RelayGrant == wantGrant && rows[0].RelayProfile == wantProfile
	})
	if !ok {
		return fmt.Errorf("hub did not report %s connected relay-grant=%s relay-profile=%s: %s",
			caTrustClientName, wantGrant, wantProfile, last)
	}
	return nil
}
