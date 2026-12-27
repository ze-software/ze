// Design: docs/architecture/api/architecture.md -- Phase 4 gNMI auth, RBAC, stream revocation, and rate-limit functional fixtures.
// Related: register_gnmi_auth.go -- registers these fixture drivers.
// Related: login_identity_fixtures.go -- shared gNMI client and audit helpers.
// Related: login_service_helpers.go -- shared SSH, Prometheus, and managed daemon helpers.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	gaUserAllowed  = "gnmiuser"
	gaUserExcluded = "nognmi"
	gaUserNoRead   = "noread"
	gaUserBob      = "bob"

	//nolint:gosec // G101: a synthetic shared secret for this fixture's own router
	gaSharedSecret         = "phase4-shared-s3cret"
	gaWrongSharedSecret    = "wrong-shared-s3cret-must-not-leak"
	gaGNMIRefusedMetric    = "ze_gnmi_login_refused_total"
	gaCmdShowGNMIJSON      = "show gnmi | json"
	gaRouterIDSecretSet    = "5.5.5.5"
	gaRouterIDStream1      = "1.2.3.5"
	gaRouterIDStream2      = "1.2.3.6"
	gaLabelPrometheus      = "Prometheus"
	gaAuthModeUser         = config.GNMIAuthModeUser
	gaAuthModeSecret       = config.GNMIAuthModeSecret
	gaReasonCredential     = "credential"
	gaReasonLimit          = "limit"
	gaFieldAuthMode        = "auth-mode"
	gaFieldSecretSet       = "secret-set"
	gaFieldTokenSet        = "token-set"
	gaFieldEnabled         = "enabled"
	gaFieldListeners       = "listeners"
	gaFieldListenAddress   = "listen-address"
	gaFieldListenerName    = "name"
	gaFieldListenerAddress = "address"
	gaFieldListenerInst    = "network-instance"
	gaFieldListenerState   = "state"
)

func gaGNMISecretContext(ctx context.Context, secret string) (context.Context, context.CancelFunc) {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	if secret != "" {
		var tb textbuf.Buffer
		tb.Str(lsBearerPrefix).Str(secret)
		reqCtx = metadata.AppendToOutgoingContext(reqCtx, "authorization", tb.String())
	}
	return reqCtx, cancel
}

func gaGNMISubscribeOnce(reqCtx context.Context, client gpb.GNMIClient) error {
	stream, err := client.Subscribe(reqCtx)
	if err != nil {
		return err
	}
	if sendErr := stream.Send(&gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{
				Encoding: gpb.Encoding_JSON_IETF,
				Mode:     gpb.SubscriptionList_ONCE,
				Subscription: []*gpb.Subscription{{
					Path: liBGPRouterIDPath(),
				}},
			},
		},
	}); sendErr != nil && !errors.Is(sendErr, io.EOF) {
		return sendErr
	}
	// Send answers io.EOF when the server ended the stream before the request
	// was sent, as a refused login does. Recv then answers the refusal itself.
	for {
		resp, recvErr := stream.Recv()
		if recvErr != nil {
			return recvErr
		}
		if resp.GetSyncResponse() {
			return nil
		}
	}
}

func gaCheckShowGNMI(sshPort, wantMode string, wantSecretSet bool) error {
	out, err := lsExecSSHPassword(sshPort, liUserAdmin, lsTestPassword, gaCmdShowGNMIJSON)
	if err != nil {
		return fmt.Errorf("run %q: %w\n%s", gaCmdShowGNMIJSON, err, out)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &decoded); err != nil {
		return fmt.Errorf("decode %q: %w\n%s", gaCmdShowGNMIJSON, err, out)
	}
	if _, hasLegacy := decoded[gaFieldTokenSet]; hasLegacy {
		return fmt.Errorf("show gnmi output still contains legacy %q field: %s", gaFieldTokenSet, out)
	}
	enabled, enabledOK := decoded[gaFieldEnabled].(bool)
	if !enabledOK {
		return fmt.Errorf("show gnmi enabled = %v, want bool true: %s", decoded[gaFieldEnabled], out)
	}
	if !enabled {
		return fmt.Errorf("show gnmi enabled = false, want true: %s", out)
	}
	mode, modeOK := decoded[gaFieldAuthMode].(string)
	if !modeOK {
		return fmt.Errorf("show gnmi auth-mode = %v, want string %q: %s", decoded[gaFieldAuthMode], wantMode, out)
	}
	if mode != wantMode {
		return fmt.Errorf("show gnmi auth-mode = %q, want %q: %s", mode, wantMode, out)
	}
	secretSet, secretOK := decoded[gaFieldSecretSet].(bool)
	if !secretOK {
		return fmt.Errorf("show gnmi secret-set = %v, want bool %v: %s", decoded[gaFieldSecretSet], wantSecretSet, out)
	}
	if secretSet != wantSecretSet {
		return fmt.Errorf("show gnmi secret-set = %v, want %v: %s", secretSet, wantSecretSet, out)
	}
	if _, hasLegacyAddr := decoded[gaFieldListenAddress]; hasLegacyAddr {
		return fmt.Errorf("show gnmi output still contains legacy %q field: %s", gaFieldListenAddress, out)
	}
	listeners, ok := decoded[gaFieldListeners].([]any)
	if !ok {
		return fmt.Errorf("show gnmi listeners missing: %s", out)
	}
	if len(listeners) == 0 {
		return fmt.Errorf("show gnmi listeners empty: %s", out)
	}
	for i, raw := range listeners {
		entry, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("show gnmi listeners[%d] is not an object: %s", i, out)
		}
		for _, field := range []string{gaFieldListenerName, gaFieldListenerAddress, gaFieldListenerInst, gaFieldListenerState} {
			val, _ := entry[field].(string)
			if val == "" {
				return fmt.Errorf("show gnmi listeners[%d].%s missing or empty: %s", i, field, out)
			}
		}
	}
	return nil
}

// gaFixtureGNMILoginSetExcludes verifies AC-10 and AC-22 on gNMI: a user whose
// login-service set includes gnmi succeeds, a user excluded from gnmi receives
// the identical Unauthenticated refusal as a wrong password, Prometheus exposes
// ze_aaa_login_service_refused_total{service="gnmi"} and
// ze_gnmi_login_refused_total{reason="credential"}, and show gnmi reports
// auth-mode "user" and secret-set false (with no token-set).
func gaFixtureGNMILoginSetExcludes(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: plugin/gnmi-login-set-excludes <gnmi-port> <ssh-port> <metrics-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	sshPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	metricsPort, err := lsRequirePort(args[2])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, sshPort, liLabelSSH); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, metricsPort, gaLabelPrometheus); err != nil {
		return err
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	routerID, err := liGNMIGetRouterID(ctx, client, gaUserAllowed, lsTestPassword)
	if err != nil {
		return fmt.Errorf("allowed user gNMI Get failed: %w", err)
	}
	if routerID != liRouterIDInitial {
		return fmt.Errorf("allowed user gNMI Get router-id = %q, want %q", routerID, liRouterIDInitial)
	}

	_, wrongErr := liGNMIGetRouterID(ctx, client, gaUserAllowed, lsWrongPassword)
	if status.Code(wrongErr) != codes.Unauthenticated {
		return fmt.Errorf("wrong-password Get code = %s, want Unauthenticated: %w", status.Code(wrongErr), wrongErr)
	}
	_, excludedErr := liGNMIGetRouterID(ctx, client, gaUserExcluded, lsTestPassword)
	if status.Code(excludedErr) != codes.Unauthenticated {
		return fmt.Errorf("excluded-user Get code = %s, want Unauthenticated: %w", status.Code(excludedErr), excludedErr)
	}
	if status.Convert(excludedErr).Message() != status.Convert(wrongErr).Message() {
		return fmt.Errorf("excluded-user message %q != wrong-password message %q",
			status.Convert(excludedErr).Message(), status.Convert(wrongErr).Message())
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI login-service allowed included user and returned uniform Unauthenticated for excluded user")

	metricsText, err := lsScrapePrometheus(ctx, metricsPort)
	if err != nil {
		return fmt.Errorf("scrape Prometheus: %w", err)
	}
	aaaRefused, foundAAA, err := lsRefusedCounterValue(metricsText, audit.GNMI)
	if err != nil {
		return err
	}
	if !foundAAA {
		return fmt.Errorf("ze_aaa_login_service_refused_total{service=\"gnmi\"} missing from metrics")
	}
	if aaaRefused < 1 {
		return fmt.Errorf("ze_aaa_login_service_refused_total{service=\"gnmi\"} = %v, want >= 1", aaaRefused)
	}
	gnmiRefused, foundGNMI, err := liMetricValue(metricsText, gaGNMIRefusedMetric, "reason", gaReasonCredential)
	if err != nil {
		return err
	}
	if !foundGNMI {
		return fmt.Errorf("ze_gnmi_login_refused_total{reason=\"credential\"} missing from metrics")
	}
	if gnmiRefused < 2 {
		return fmt.Errorf("ze_gnmi_login_refused_total{reason=\"credential\"} = %v, want >= 2", gnmiRefused)
	}
	if err := gaCheckShowGNMI(sshPort, gaAuthModeUser, false); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI login-service refusal metrics and show gnmi auth-mode user verified")
	return nil
}

// gaFixtureGNMISecretMode verifies AC-6 and AC-22: auth-mode secret accepts
// authorization: Bearer <secret> as aaa.ReservedSharedAPIUsername, refuses
// wrong/missing secrets and username/password metadata alone, audits commits
// under ReservedSharedAPIUsername (never "gnmi"), and reports auth-mode secret
// and secret-set true on show gnmi.
func gaFixtureGNMISecretMode(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gnmi-token-mode <gnmi-port> <ssh-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	sshPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, sshPort, liLabelSSH); err != nil {
		return err
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	// Valid bearer secret succeeds for Capabilities, Get, and Set.
	goodCtx, goodCancel := gaGNMISecretContext(ctx, gaSharedSecret)
	_, capErr := client.Capabilities(goodCtx, &gpb.CapabilityRequest{})
	goodCancel()
	if capErr != nil {
		return fmt.Errorf("secret-mode Capabilities failed: %w", capErr)
	}

	getCtx, getCancel := gaGNMISecretContext(ctx, gaSharedSecret)
	getResp, getErr := client.Get(getCtx, &gpb.GetRequest{
		Encoding: gpb.Encoding_JSON_IETF,
		Path:     []*gpb.Path{liBGPRouterIDPath()},
	})
	getCancel()
	if getErr != nil {
		return fmt.Errorf("secret-mode Get failed: %w", getErr)
	}
	if got := getResp.GetNotification()[0].GetUpdate()[0].GetVal().GetStringVal(); got != liRouterIDInitial {
		return fmt.Errorf("secret-mode Get router-id = %q, want %q", got, liRouterIDInitial)
	}

	setCtx, setCancel := gaGNMISecretContext(ctx, gaSharedSecret)
	_, setErr := client.Set(setCtx, &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: liBGPRouterIDPath(),
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: gaRouterIDSecretSet}},
		}},
	})
	setCancel()
	if setErr != nil {
		return fmt.Errorf("secret-mode Set failed: %w", setErr)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI auth-mode secret succeeded for valid bearer secret")

	// Missing secret, wrong secret, and username/password metadata alone are refused.
	missingCtx, missingCancel := gaGNMISecretContext(ctx, "")
	_, missingErr := client.Capabilities(missingCtx, &gpb.CapabilityRequest{})
	missingCancel()
	if status.Code(missingErr) != codes.Unauthenticated {
		return fmt.Errorf("missing-secret Capabilities code = %s, want Unauthenticated", status.Code(missingErr))
	}

	wrongCtx, wrongCancel := gaGNMISecretContext(ctx, gaWrongSharedSecret)
	_, wrongErr := client.Capabilities(wrongCtx, &gpb.CapabilityRequest{})
	wrongCancel()
	if status.Code(wrongErr) != codes.Unauthenticated {
		return fmt.Errorf("wrong-secret Capabilities code = %s, want Unauthenticated", status.Code(wrongErr))
	}

	userOnlyCtx, userOnlyCancel := liGNMIUserContext(ctx, liUserAdmin, lsTestPassword)
	_, userOnlyErr := client.Capabilities(userOnlyCtx, &gpb.CapabilityRequest{})
	userOnlyCancel()
	if status.Code(userOnlyErr) != codes.Unauthenticated {
		return fmt.Errorf("username/password alone in secret mode code = %s, want Unauthenticated", status.Code(userOnlyErr))
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI auth-mode secret refused missing secret, wrong secret, and user metadata alone")

	commits, err := liQueryAuditJSON(sshPort, audit.ActionConfigCommit, audit.GNMI)
	if err != nil {
		return err
	}
	foundShared := false
	for _, entry := range commits {
		if entry.Actor == liGNMIActorConstant {
			return fmt.Errorf("secret-mode commit recorded legacy actor %q: %+v", liGNMIActorConstant, entry)
		}
		if entry.Actor == aaa.ReservedSharedAPIUsername && entry.Outcome == audit.OutcomeSuccess {
			foundShared = true
		}
	}
	if !foundShared {
		return fmt.Errorf("secret-mode commit missing ReservedSharedAPIUsername actor: %+v", commits)
	}

	authFails, err := liQueryAuditJSON(sshPort, audit.ActionAuthFail, audit.GNMI)
	if err != nil {
		return err
	}
	if len(authFails) < 3 {
		return fmt.Errorf("expected at least 3 auth-fail audit entries, got %d", len(authFails))
	}
	if err := liAssertNoPasswordInAudit(authFails, gaSharedSecret, gaWrongSharedSecret); err != nil {
		return err
	}
	if err := gaCheckShowGNMI(sshPort, gaAuthModeSecret, true); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI auth-mode secret audit actor and show gnmi verified")
	return nil
}

// gaFixtureGNMINoLoginRefused verifies that gNMI on loopback serves nobody who
// did not log in: with no credential, Capabilities, Get, Subscribe ONCE and Set
// are each Unauthenticated, while a user who logs in still reads the unchanged
// running config.
func gaFixtureGNMINoLoginRefused(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gnmi-none-mode-read-only <gnmi-port> <ssh-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	sshPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, sshPort, liLabelSSH); err != nil {
		return err
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	capCtx, capCancel := context.WithTimeout(ctx, 5*time.Second)
	_, capErr := client.Capabilities(capCtx, &gpb.CapabilityRequest{})
	capCancel()
	if status.Code(capErr) != codes.Unauthenticated {
		return fmt.Errorf("no-login Capabilities code = %s, want Unauthenticated: %w", status.Code(capErr), capErr)
	}
	if _, getErr := liGNMIGetRouterID(ctx, client, "", ""); status.Code(getErr) != codes.Unauthenticated {
		return fmt.Errorf("no-login Get code = %s, want Unauthenticated: %w", status.Code(getErr), getErr)
	}
	subCtx, subCancel := context.WithTimeout(ctx, 5*time.Second)
	subErr := gaGNMISubscribeOnce(subCtx, client)
	subCancel()
	if status.Code(subErr) != codes.Unauthenticated {
		return fmt.Errorf("no-login Subscribe ONCE code = %s, want Unauthenticated: %w", status.Code(subErr), subErr)
	}
	if setErr := liGNMISetRouterID(ctx, client, "", "", liRouterIDDenied); status.Code(setErr) != codes.Unauthenticated {
		return fmt.Errorf("no-login Set code = %s, want Unauthenticated: %w", status.Code(setErr), setErr)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI refused Capabilities, Get, Subscribe ONCE and Set without credentials")

	routerID, err := liGNMIGetRouterID(ctx, client, liUserAdmin, lsTestPassword)
	if err != nil {
		return fmt.Errorf("gNMI Get as %s failed: %w", liUserAdmin, err)
	}
	if routerID != liRouterIDInitial {
		return fmt.Errorf("gNMI Get as %s router-id = %q, want %q", liUserAdmin, routerID, liRouterIDInitial)
	}
	if err := gaCheckShowGNMI(sshPort, gaAuthModeUser, false); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI served the user who logged in and kept config unchanged")
	return nil
}

// gaFixtureGNMIUserReadDenied verifies AC-4: a user whose authorization profile
// denies show config running succeeds on Capabilities, gets PermissionDenied on
// Get, Subscribe ONCE, and Subscribe STREAM, while an authorized user reads
// running configuration cleanly.
func gaFixtureGNMIUserReadDenied(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/gnmi-user-read-denied <gnmi-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return err
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	// Capabilities remains accessible to any authenticated caller.
	capCtx, capCancel := liGNMIUserContext(ctx, gaUserNoRead, lsTestPassword)
	_, capErr := client.Capabilities(capCtx, &gpb.CapabilityRequest{})
	capCancel()
	if capErr != nil {
		return fmt.Errorf("noread Capabilities failed: %w", capErr)
	}

	if _, getErr := liGNMIGetRouterID(ctx, client, gaUserNoRead, lsTestPassword); status.Code(getErr) != codes.PermissionDenied {
		return fmt.Errorf("noread Get code = %s, want PermissionDenied: %w", status.Code(getErr), getErr)
	}

	onceCtx, onceCancel := liGNMIUserContext(ctx, gaUserNoRead, lsTestPassword)
	onceErr := gaGNMISubscribeOnce(onceCtx, client)
	onceCancel()
	if status.Code(onceErr) != codes.PermissionDenied {
		return fmt.Errorf("noread Subscribe ONCE code = %s, want PermissionDenied: %w", status.Code(onceErr), onceErr)
	}

	streamCtx, streamCancel := liGNMIUserContext(ctx, gaUserNoRead, lsTestPassword)
	liveStream, err := client.Subscribe(streamCtx)
	if err != nil {
		streamCancel()
		return fmt.Errorf("noread open Subscribe STREAM failed: %w", err)
	}
	if sendErr := liveStream.Send(&gpb.SubscribeRequest{
		Request: &gpb.SubscribeRequest_Subscribe{
			Subscribe: &gpb.SubscriptionList{Encoding: gpb.Encoding_JSON_IETF, Mode: gpb.SubscriptionList_STREAM},
		},
	}); sendErr != nil {
		streamCancel()
		return fmt.Errorf("noread send Subscribe STREAM failed: %w", sendErr)
	}
	_, streamErr := liveStream.Recv()
	streamCancel()
	if status.Code(streamErr) != codes.PermissionDenied {
		return fmt.Errorf("noread Subscribe STREAM code = %s, want PermissionDenied: %w", status.Code(streamErr), streamErr)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI denied Get and Subscribe for profile denying show config running while allowing Capabilities")

	// Authorized admin reads cleanly.
	gotRouterID, err := liGNMIGetRouterID(ctx, client, liUserAdmin, lsTestPassword)
	if err != nil {
		return fmt.Errorf("admin Get failed: %w", err)
	}
	if gotRouterID != liRouterIDInitial {
		return fmt.Errorf("admin Get router-id = %q, want %q", gotRouterID, liRouterIDInitial)
	}
	adminSubCtx, adminSubCancel := liGNMIUserContext(ctx, liUserAdmin, lsTestPassword)
	adminSubErr := gaGNMISubscribeOnce(adminSubCtx, client)
	adminSubCancel()
	if adminSubErr != nil {
		return fmt.Errorf("admin Subscribe ONCE failed: %w", adminSubErr)
	}
	fmt.Fprintln(os.Stderr, "OK: authorized gNMI user read running configuration cleanly")
	return nil
}

func gaBuildReloadConfig(gnmiPort string, includeAlice bool) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tauthentication {\n")
	tb.Str("\t\tuser admin { password \"").Str(lsTestPasswordHash).Str("\"; profile [ admin ]; }\n")
	if includeAlice {
		tb.Str("\t\tuser alice { password \"").Str(lsTestPasswordHash).Str("\"; profile [ viewer ]; }\n")
	}
	tb.Str("\t\tuser bob { password \"").Str(lsTestPasswordHash).Str("\"; profile [ viewer ]; }\n")
	tb.Str("\t}\n\tauthorization {\n")
	tb.Str("\t\tprofile admin { run { default-action allow; } edit { default-action allow; } }\n")
	tb.Str("\t\tprofile viewer { run { default-action allow; } edit { default-action deny; } }\n")
	tb.Str("\t}\n}\n")
	tb.Str("environment {\n\tgnmi {\n\t\tenabled true\n\t\tauth-mode user\n")
	tb.Str("\t\tserver main { ip 127.0.0.1; port ").Str(gnmiPort).Str("; }\n\t}\n}\n")
	tb.Str("bgp {\n\trouter-id ").Str(liRouterIDInitial).Str("\n\tsession { asn { local 65000; } }\n}\n")
	return tb.String()
}

// gaFixtureGNMIStreamEndsOnUserRemoval verifies AC-9: removing a local user on
// SIGHUP reload promptly ends that user's open gNMI STREAM subscription with
// codes.Unauthenticated without delivering post-reload notifications, while an
// unaffected user's open STREAM keeps receiving notifications.
func gaFixtureGNMIStreamEndsOnUserRemoval(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: reload/gnmi-stream-ends-on-user-removal <gnmi-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp("", "gnmi-stream-revocation-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture scratch dir

	cfgPath := filepath.Join(workDir, "ze.conf")
	if err := lsWriteFile(cfgPath, gaBuildReloadConfig(gnmiPort, true)); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.logText())
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	openStream := func(username string) (gpb.GNMI_SubscribeClient, context.CancelFunc, error) {
		streamCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		streamCtx = metadata.AppendToOutgoingContext(streamCtx, liMetaUsername, username, liMetaPassword, lsTestPassword)
		stream, openErr := client.Subscribe(streamCtx)
		if openErr != nil {
			cancel()
			return nil, nil, openErr
		}
		if sendErr := stream.Send(&gpb.SubscribeRequest{
			Request: &gpb.SubscribeRequest_Subscribe{
				Subscribe: &gpb.SubscriptionList{Encoding: gpb.Encoding_JSON_IETF, Mode: gpb.SubscriptionList_STREAM},
			},
		}); sendErr != nil {
			cancel()
			return nil, nil, sendErr
		}
		return stream, cancel, nil
	}

	aliceStream, aliceCancel, err := openStream(liUserAlice)
	if err != nil {
		return fmt.Errorf("open alice STREAM: %w", err)
	}
	defer aliceCancel()

	bobStream, bobCancel, err := openStream(gaUserBob)
	if err != nil {
		return fmt.Errorf("open bob STREAM: %w", err)
	}
	defer bobCancel()

	// Confirm both streams are registered and receive the Set update (draining
	// any preceding "config-reload" notification from Commit->ReloadAfterCommit)
	// before triggering the user-removal reload.
	if err := liGNMISetRouterID(ctx, client, liUserAdmin, lsTestPassword, gaRouterIDStream1); err != nil {
		return fmt.Errorf("pre-reload admin Set failed: %w", err)
	}
	if err := gaRecvUntilRouterID(aliceStream, gaRouterIDStream1); err != nil {
		return fmt.Errorf("alice pre-reload stream Recv failed: %w", err)
	}
	if err := gaRecvUntilRouterID(bobStream, gaRouterIDStream1); err != nil {
		return fmt.Errorf("bob pre-reload stream Recv failed: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: pre-reload gNMI STREAM subscriptions delivered live updates to alice and bob")

	// Rewrite config removing alice while keeping bob unchanged, then SIGHUP reload.
	if err := lsWriteFile(cfgPath, gaBuildReloadConfig(gnmiPort, false)); err != nil {
		return err
	}
	if err := daemon.reloadAndWait(ctx); err != nil {
		return err
	}

	// Alice's stream MUST end with Unauthenticated without receiving any post-reload update.
	aliceDone := make(chan error, 1)
	go gaRecvStreamErr(aliceStream, aliceDone)
	select {
	case recvErr := <-aliceDone:
		if status.Code(recvErr) != codes.Unauthenticated {
			return errors.Join(fmt.Errorf("alice stream after removal ended with %s, want Unauthenticated", status.Code(recvErr)), recvErr)
		}
	case <-time.After(5 * time.Second):
		return errors.New("alice stream did not terminate after user removal reload")
	}
	fmt.Fprintln(os.Stderr, "OK: removed local user gNMI STREAM ended promptly with Unauthenticated")

	// Bob's stream MUST remain alive and receive a subsequent Set update.
	if err := liGNMISetRouterID(ctx, client, liUserAdmin, lsTestPassword, gaRouterIDStream2); err != nil {
		return fmt.Errorf("post-reload admin Set failed: %w", err)
	}
	if err := gaRecvUntilRouterID(bobStream, gaRouterIDStream2); err != nil {
		return fmt.Errorf("unaffected bob stream Recv after reload failed: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: unaffected local user gNMI STREAM stayed alive across reload")
	return nil
}

func gaRecvUntilRouterID(stream gpb.GNMI_SubscribeClient, want string) error {
	for range 4 {
		msg, err := stream.Recv()
		if err != nil {
			return err
		}
		for _, upd := range msg.GetUpdate().GetUpdate() {
			if upd.GetVal().GetStringVal() == want {
				return nil
			}
		}
	}
	return fmt.Errorf("did not observe router-id update %q within 4 stream messages", want)
}

func gaRecvStreamErr(stream gpb.GNMI_SubscribeClient, done chan<- error) {
	_, err := stream.Recv()
	done <- err
}

// gaFixtureGNMIDeletedUserRefused verifies AC-9: after a SIGHUP reload deletes
// a local user from system authentication, new gNMI RPCs from that deleted user
// are refused with codes.Unauthenticated while surviving users continue working.
func gaFixtureGNMIDeletedUserRefused(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: reload/gnmi-deleted-user-refused <gnmi-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp("", "gnmi-deleted-user-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture scratch dir

	cfgPath := filepath.Join(workDir, "ze.conf")
	if err := lsWriteFile(cfgPath, gaBuildReloadConfig(gnmiPort, true)); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.logText())
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	if _, err := liGNMIGetRouterID(ctx, client, liUserAlice, lsTestPassword); err != nil {
		return fmt.Errorf("pre-reload alice Get failed: %w", err)
	}
	if _, err := liGNMIGetRouterID(ctx, client, gaUserBob, lsTestPassword); err != nil {
		return fmt.Errorf("pre-reload bob Get failed: %w", err)
	}

	// Remove alice on reload.
	if err := lsWriteFile(cfgPath, gaBuildReloadConfig(gnmiPort, false)); err != nil {
		return err
	}
	if err := daemon.reloadAndWait(ctx); err != nil {
		return err
	}

	if _, err := liGNMIGetRouterID(ctx, client, liUserAlice, lsTestPassword); status.Code(err) != codes.Unauthenticated {
		return fmt.Errorf("deleted alice Get code = %s, want Unauthenticated: %w", status.Code(err), err)
	}
	if _, err := liGNMIGetRouterID(ctx, client, gaUserBob, lsTestPassword); err != nil {
		return fmt.Errorf("surviving bob Get after reload failed: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: deleted local user refused on gNMI after reload while surviving user succeeded")
	return nil
}

// gaFixtureGNMIRefusedLoginLimit verifies AC-13 and AC-22: 10 refused logins
// from one IP return Unauthenticated, the 11th returns ResourceExhausted, and
// Prometheus exposes ze_gnmi_login_refused_total{reason="credential"} == 10 and
// ze_gnmi_login_refused_total{reason="limit"} >= 1.
func gaFixtureGNMIRefusedLoginLimit(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gnmi-refused-login-limit <gnmi-port> <metrics-port>")
	}
	gnmiPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	metricsPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, gnmiPort, liLabelGNMI); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, metricsPort, gaLabelPrometheus); err != nil {
		return err
	}

	conn, client, err := liNewGNMIClient(gnmiPort)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown

	// Valid login before brute-force succeeds and does not consume failure budget.
	if _, err := liGNMIGetRouterID(ctx, client, liUserAlice, lsTestPassword); err != nil {
		return fmt.Errorf("initial valid login failed: %w", err)
	}

	for attempt := 1; attempt <= authlimit.DefaultMaxFailures; attempt++ {
		_, failErr := liGNMIGetRouterID(ctx, client, liUserAlice, lsWrongPassword)
		if status.Code(failErr) != codes.Unauthenticated {
			return fmt.Errorf("refused attempt %d code = %s, want Unauthenticated: %w", attempt, status.Code(failErr), failErr)
		}
	}

	// 11th attempt must be rejected with ResourceExhausted.
	_, limitErr := liGNMIGetRouterID(ctx, client, liUserAlice, lsWrongPassword)
	if status.Code(limitErr) != codes.ResourceExhausted {
		return fmt.Errorf("11th attempt code = %s, want ResourceExhausted: %w", status.Code(limitErr), limitErr)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI refused-login rate limit returned ResourceExhausted on 11th failure")

	metricsText, err := lsScrapePrometheus(ctx, metricsPort)
	if err != nil {
		return fmt.Errorf("scrape Prometheus: %w", err)
	}
	credCount, foundCred, err := liMetricValue(metricsText, gaGNMIRefusedMetric, "reason", gaReasonCredential)
	if err != nil {
		return err
	}
	if !foundCred {
		return fmt.Errorf("ze_gnmi_login_refused_total{reason=\"credential\"} missing from metrics")
	}
	if credCount < float64(authlimit.DefaultMaxFailures) {
		return fmt.Errorf("ze_gnmi_login_refused_total{reason=\"credential\"} = %v, want >= %d",
			credCount, authlimit.DefaultMaxFailures)
	}
	limitCount, foundLimit, err := liMetricValue(metricsText, gaGNMIRefusedMetric, "reason", gaReasonLimit)
	if err != nil {
		return err
	}
	if !foundLimit {
		return fmt.Errorf("ze_gnmi_login_refused_total{reason=\"limit\"} missing from metrics")
	}
	if limitCount < 1 {
		return fmt.Errorf("ze_gnmi_login_refused_total{reason=\"limit\"} = %v, want >= 1", limitCount)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI login refusal Prometheus counters recorded credential and limit reasons")
	return nil
}
