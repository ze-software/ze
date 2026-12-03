// Design: docs/architecture/api/architecture.md -- gNMI and looking-glass login identity functional fixtures.
// Related: register_login_identity.go -- registers these fixture drivers.
// Related: login_service_helpers.go -- shared SSH, Prometheus, and TCP readiness helpers.

package fixture

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	liUserAdmin    = "admin"
	liUserAlice    = "alice"
	liUserViewer   = "viewer"
	liUserNoCommit = "nocommit"
	liUserNoDelete = "nodelete"
	liUserGhost    = "ghost"
	liUserLG       = "lguser"
	liUserNoLG     = "nolg"

	liMetaUsername = "username"
	liMetaPassword = "password"

	liRouterIDInitial = "1.2.3.4"
	liRouterIDDenied  = "9.9.9.9"
	liRouterIDAllowed = "5.6.7.8"
	liRouterIDAudited = "10.10.10.10"
	liOpenRouterID    = "10.0.0.1"

	liLGPeersPath        = "/lg/peers"
	liLGLoginPath        = "/lg/login"
	liLGLogoutPath       = "/lg/logout"
	liLGStatusPath       = "/api/looking-glass/status"
	liLGBGPProtocolsPath = "/api/looking-glass/protocols/bgp"

	liHeaderLocation  = "Location"
	liHeaderSetCookie = "Set-Cookie"
	liHeaderCookie    = "Cookie"
	liFormContentType = "application/x-www-form-urlencoded"
	liLGCookiePrefix  = "ze-lg-session="
	liBasicChallenge  = `Basic realm="looking glass"`

	liSurfaceLookingGlass = "looking-glass"
	liLGRefusedMetric     = "ze_lg_login_refused_total"
	liErrorBannerMarker   = "error-banner"
	liBGPPeersMarker      = "BGP Peers"
	liGNMIActorConstant   = "gnmi"
	liLabelGNMI           = "gNMI"
	liLabelSSH            = "SSH"
)

// liAuditResponse decodes the JSON output of `show audit ... | json`.
type liAuditResponse struct {
	Count   int           `json:"count"`
	Entries []audit.Entry `json:"entries"`
}

// liHTTPResponse captures HTTP status, headers, cookie, and body from one
// looking-glass request without following redirects.
type liHTTPResponse struct {
	status          int
	location        string
	wwwAuth         string
	body            string
	cookie          string
	setCookieHeader string
}

func liNewPlainHTTPClient() (*http.Client, func()) {
	transport := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client, transport.CloseIdleConnections
}

func liHTTPURL(port, path string) string {
	var tb textbuf.Buffer
	return tb.Str("http://").Str(lsLoopbackHost).Byte(':').Str(port).Str(path).String()
}

func liDoHTTP(ctx context.Context, client *http.Client, method, endpoint, body string, headers map[string]string) (liHTTPResponse, error) {
	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return liHTTPResponse{}, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return liHTTPResponse{}, err
	}
	defer resp.Body.Close() //nolint:errcheck // body fully read below
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return liHTTPResponse{}, err
	}
	var cookie string
	var setCookieHeader string
	for _, value := range resp.Header.Values(liHeaderSetCookie) {
		if !strings.HasPrefix(value, liLGCookiePrefix) {
			continue
		}
		setCookieHeader = value
		pair, _, _ := strings.Cut(value, ";")
		if _, tok, ok := strings.Cut(pair, "="); ok {
			cookie = tok
			break
		}
	}
	return liHTTPResponse{
		status:          resp.StatusCode,
		location:        resp.Header.Get(liHeaderLocation),
		wwwAuth:         resp.Header.Get(lsHeaderWWWAuth),
		body:            string(rawBody),
		cookie:          cookie,
		setCookieHeader: setCookieHeader,
	}, nil
}

func liLGFormLogin(ctx context.Context, client *http.Client, port, username, password, returnTo string) (liHTTPResponse, error) {
	var tb textbuf.Buffer
	tb.Str("username=").Str(url.QueryEscape(username)).
		Str("&password=").Str(url.QueryEscape(password))
	if returnTo != "" {
		tb.Str("&return_to=").Str(url.QueryEscape(returnTo))
	}
	headers := map[string]string{lsHeaderCT: liFormContentType}
	return liDoHTTP(ctx, client, http.MethodPost, liHTTPURL(port, liLGLoginPath), tb.String(), headers)
}

func liLGBasicGet(ctx context.Context, client *http.Client, port, username, password, path string) (liHTTPResponse, error) {
	var credBuf textbuf.Buffer
	credBuf.Str(username).Byte(':').Str(password)
	encoded := base64.StdEncoding.EncodeToString([]byte(credBuf.String()))
	var authBuf textbuf.Buffer
	authBuf.Str("Basic ").Str(encoded)
	headers := map[string]string{lsHeaderAuth: authBuf.String()}
	return liDoHTTP(ctx, client, http.MethodGet, liHTTPURL(port, path), "", headers)
}

func liLGCookieRequest(ctx context.Context, client *http.Client, method, port, cookie, path string) (liHTTPResponse, error) {
	var cookieBuf textbuf.Buffer
	cookieBuf.Str(liLGCookiePrefix).Str(cookie)
	headers := map[string]string{liHeaderCookie: cookieBuf.String()}
	return liDoHTTP(ctx, client, method, liHTTPURL(port, path), "", headers)
}

func liAssertRedirectToLGLogin(resp liHTTPResponse, wantReturnTo string, wantFailed bool) error {
	if resp.status != http.StatusSeeOther {
		return fmt.Errorf("expected HTTP 303 redirect to %s, got %d (location=%q)", liLGLoginPath, resp.status, resp.location)
	}
	if resp.location == "" {
		return errors.New("expected non-empty Location header on 303 redirect")
	}
	parsed, err := url.Parse(resp.location)
	if err != nil {
		return fmt.Errorf("parse Location %q: %w", resp.location, err)
	}
	if parsed.Path != liLGLoginPath {
		return fmt.Errorf("redirect path = %q, want %q (location=%q)", parsed.Path, liLGLoginPath, resp.location)
	}
	gotReturnTo := parsed.Query().Get("return_to")
	if gotReturnTo != wantReturnTo {
		return fmt.Errorf("redirect return_to = %q, want %q (location=%q)", gotReturnTo, wantReturnTo, resp.location)
	}
	gotFailed := parsed.Query().Get("failed")
	if wantFailed {
		if gotFailed != "1" {
			return fmt.Errorf("redirect failed param = %q, want %q (location=%q)", gotFailed, "1", resp.location)
		}
		return nil
	}
	if gotFailed != "" {
		return fmt.Errorf("unexpected failed param %q on unauthenticated redirect (location=%q)", gotFailed, resp.location)
	}
	return nil
}

func liMetricValue(metricsText, metricName, labelKey, labelVal string) (float64, bool, error) {
	var tb textbuf.Buffer
	prefix := tb.Str(metricName).Byte('{').Str(labelKey).Str(`="`).Str(labelVal).Str(`"} `).String()
	for line := range strings.SplitSeq(metricsText, "\n") {
		rest, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		val, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
		if err != nil {
			return 0, false, fmt.Errorf("parse metric %q: %w", line, err)
		}
		return val, true, nil
	}
	return 0, false, nil
}

func liNewGNMIClient(port string) (*grpc.ClientConn, gpb.GNMIClient, error) {
	conn, err := grpc.NewClient(lsHostPort(port), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, err
	}
	return conn, gpb.NewGNMIClient(conn), nil
}

func liGNMIUserContext(ctx context.Context, username, password string) (context.Context, context.CancelFunc) {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	var pairs []string
	if username != "" {
		pairs = append(pairs, liMetaUsername, username)
	}
	if password != "" {
		pairs = append(pairs, liMetaPassword, password)
	}
	if len(pairs) > 0 {
		reqCtx = metadata.AppendToOutgoingContext(reqCtx, pairs...)
	}
	return reqCtx, cancel
}

func liBGPRouterIDPath() *gpb.Path {
	return &gpb.Path{Elem: []*gpb.PathElem{
		{Name: "bgp"},
		{Name: "router-id"},
	}}
}

func liGNMIGetRouterID(ctx context.Context, client gpb.GNMIClient, username, password string) (string, error) {
	reqCtx, cancel := liGNMIUserContext(ctx, username, password)
	defer cancel()
	resp, err := client.Get(reqCtx, &gpb.GetRequest{
		Encoding: gpb.Encoding_JSON_IETF,
		Path:     []*gpb.Path{liBGPRouterIDPath()},
	})
	if err != nil {
		return "", err
	}
	if len(resp.GetNotification()) != 1 {
		return "", fmt.Errorf("gNMI Get returned %d notifications, want 1", len(resp.GetNotification()))
	}
	updates := resp.GetNotification()[0].GetUpdate()
	if len(updates) != 1 {
		return "", fmt.Errorf("gNMI Get returned %d updates, want 1", len(updates))
	}
	val := updates[0].GetVal().GetStringVal()
	if val == "" {
		return "", fmt.Errorf("gNMI Get /bgp/router-id returned empty string value: %v", updates[0].GetVal())
	}
	return val, nil
}

func liGNMISetRouterID(ctx context.Context, client gpb.GNMIClient, username, password, value string) error {
	reqCtx, cancel := liGNMIUserContext(ctx, username, password)
	defer cancel()
	_, err := client.Set(reqCtx, &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: liBGPRouterIDPath(),
			Val:  &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: value}},
		}},
	})
	return err
}

func liGNMIDeleteRouterID(ctx context.Context, client gpb.GNMIClient, username, password string) error {
	reqCtx, cancel := liGNMIUserContext(ctx, username, password)
	defer cancel()
	_, err := client.Set(reqCtx, &gpb.SetRequest{
		Delete: []*gpb.Path{liBGPRouterIDPath()},
	})
	return err
}

func liQueryAuditJSON(sshPort, action, surface string) ([]audit.Entry, error) {
	var tb textbuf.Buffer
	cmd := tb.Str("show audit action ").Str(action).Str(" surface ").Str(surface).Str(" | json").String()
	out, err := lsExecSSHPassword(sshPort, liUserAdmin, lsTestPassword, cmd)
	if err != nil {
		return nil, fmt.Errorf("run %q: %w\n%s", cmd, err, out)
	}
	var decoded liAuditResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &decoded); err != nil {
		return nil, fmt.Errorf("decode %q output: %w\n%s", cmd, err, out)
	}
	return decoded.Entries, nil
}

func liAssertNoPasswordInAudit(entries []audit.Entry, secrets ...string) error {
	for _, entry := range entries {
		for _, secret := range secrets {
			if strings.Contains(entry.Actor, secret) {
				return fmt.Errorf("audit entry leaked secret in actor: %+v", entry)
			}
			if strings.Contains(entry.Detail, secret) {
				return fmt.Errorf("audit entry leaked secret in detail: %+v", entry)
			}
		}
	}
	return nil
}

func liAuditHasActor(entries []audit.Entry, actor, surface, action string) bool {
	for _, entry := range entries {
		if entry.Actor != actor {
			continue
		}
		if entry.Surface != surface {
			continue
		}
		if entry.Action != action {
			continue
		}
		return true
	}
	return false
}

// liFixtureGNMIUserLogin verifies AC-1 and AC-2 on a live daemon with gNMI
// auth-mode user: valid username/password metadata succeeds for Capabilities
// and Get, while wrong password, unknown user, and missing metadata return
// identical codes.Unauthenticated errors and record audit.ActionAuthFail under
// audit.GNMI without logging password bytes.
func liFixtureGNMIUserLogin(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gnmi-user-login <gnmi-port> <ssh-port>")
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

	// Valid user credentials succeed for Capabilities and Get.
	capCtx, capCancel := liGNMIUserContext(ctx, liUserAlice, lsTestPassword)
	capResp, err := client.Capabilities(capCtx, &gpb.CapabilityRequest{})
	capCancel()
	if err != nil {
		return fmt.Errorf("gNMI Capabilities as %s failed: %w", liUserAlice, err)
	}
	if len(capResp.GetSupportedEncodings()) == 0 {
		return errors.New("gNMI Capabilities returned no supported encodings")
	}
	routerID, err := liGNMIGetRouterID(ctx, client, liUserAlice, lsTestPassword)
	if err != nil {
		return fmt.Errorf("gNMI Get as %s failed: %w", liUserAlice, err)
	}
	if routerID != liRouterIDInitial {
		return fmt.Errorf("gNMI Get /bgp/router-id = %q, want %q", routerID, liRouterIDInitial)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI user-mode Capabilities and Get succeeded for valid user")

	// Wrong password returns codes.Unauthenticated.
	wrongCapCtx, wrongCapCancel := liGNMIUserContext(ctx, liUserAlice, lsWrongPassword)
	_, wrongCapErr := client.Capabilities(wrongCapCtx, &gpb.CapabilityRequest{})
	wrongCapCancel()
	if status.Code(wrongCapErr) != codes.Unauthenticated {
		return fmt.Errorf("wrong-password Capabilities code = %s, want Unauthenticated: %w", status.Code(wrongCapErr), wrongCapErr)
	}
	wrongMsg := status.Convert(wrongCapErr).Message()

	_, wrongGetErr := liGNMIGetRouterID(ctx, client, liUserAlice, lsWrongPassword)
	if status.Code(wrongGetErr) != codes.Unauthenticated {
		return fmt.Errorf("wrong-password Get code = %s, want Unauthenticated: %w", status.Code(wrongGetErr), wrongGetErr)
	}
	if status.Convert(wrongGetErr).Message() != wrongMsg {
		return fmt.Errorf("wrong-password Get message %q != Capabilities message %q", status.Convert(wrongGetErr).Message(), wrongMsg)
	}

	// Unknown user returns identical Unauthenticated status and message (no user enumeration).
	unknownCapCtx, unknownCapCancel := liGNMIUserContext(ctx, liUserGhost, lsWrongPassword)
	_, unknownCapErr := client.Capabilities(unknownCapCtx, &gpb.CapabilityRequest{})
	unknownCapCancel()
	if status.Code(unknownCapErr) != codes.Unauthenticated {
		return fmt.Errorf("unknown-user Capabilities code = %s, want Unauthenticated: %w", status.Code(unknownCapErr), unknownCapErr)
	}
	if status.Convert(unknownCapErr).Message() != wrongMsg {
		return fmt.Errorf("unknown-user Capabilities message %q != wrong-password message %q", status.Convert(unknownCapErr).Message(), wrongMsg)
	}
	_, unknownGetErr := liGNMIGetRouterID(ctx, client, liUserGhost, lsWrongPassword)
	if status.Code(unknownGetErr) != codes.Unauthenticated {
		return fmt.Errorf("unknown-user Get code = %s, want Unauthenticated: %w", status.Code(unknownGetErr), unknownGetErr)
	}
	if status.Convert(unknownGetErr).Message() != wrongMsg {
		return fmt.Errorf("unknown-user Get message %q != wrong-password message %q", status.Convert(unknownGetErr).Message(), wrongMsg)
	}

	// Missing metadata returns identical Unauthenticated status and message.
	missingCtx, missingCancel := liGNMIUserContext(ctx, "", "")
	_, missingErr := client.Capabilities(missingCtx, &gpb.CapabilityRequest{})
	missingCancel()
	if status.Code(missingErr) != codes.Unauthenticated {
		return fmt.Errorf("missing-metadata Capabilities code = %s, want Unauthenticated: %w", status.Code(missingErr), missingErr)
	}
	if status.Convert(missingErr).Message() != wrongMsg {
		return fmt.Errorf("missing-metadata Capabilities message %q != wrong-password message %q", status.Convert(missingErr).Message(), wrongMsg)
	}
	fmt.Fprintln(os.Stderr, "OK: wrong password, unknown user, and missing metadata returned identical Unauthenticated")

	// Audit log records auth-fail under gnmi for both wrong password and unknown user, with no password bytes.
	entries, err := liQueryAuditJSON(sshPort, audit.ActionAuthFail, audit.GNMI)
	if err != nil {
		return err
	}
	if !liAuditHasActor(entries, liUserAlice, audit.GNMI, audit.ActionAuthFail) {
		return fmt.Errorf("show audit missing gnmi auth-fail for actor %q: %+v", liUserAlice, entries)
	}
	if !liAuditHasActor(entries, liUserGhost, audit.GNMI, audit.ActionAuthFail) {
		return fmt.Errorf("show audit missing gnmi auth-fail for actor %q: %+v", liUserGhost, entries)
	}
	if err := liAssertNoPasswordInAudit(entries, lsWrongPassword, lsTestPassword); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI auth-fail audit entries recorded under surface gnmi without password bytes")
	return nil
}

// liFixtureGNMIUserSetDenied verifies AC-3 on a live daemon with gNMI
// auth-mode user: profiles denying config set, config delete, or config commit
// receive codes.PermissionDenied and leave running config unchanged, while an
// authorized admin user's Set commits and updates running config.
func liFixtureGNMIUserSetDenied(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gnmi-user-set-denied <gnmi-port> <ssh-port>")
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

	beforeCfg, err := lsExecSSHPassword(sshPort, liUserAdmin, lsTestPassword, lsCmdShowConfig)
	if err != nil {
		return fmt.Errorf("baseline show config running failed: %w", err)
	}

	// Read-only viewer (edit default-action deny) is refused on Set Update.
	if setErr := liGNMISetRouterID(ctx, client, liUserViewer, lsTestPassword, liRouterIDDenied); status.Code(setErr) != codes.PermissionDenied {
		return fmt.Errorf("viewer Set update code = %s, want PermissionDenied: %w", status.Code(setErr), setErr)
	}
	// Profile denying config commit is refused on Set Update before session open/commit.
	if commitErr := liGNMISetRouterID(ctx, client, liUserNoCommit, lsTestPassword, liRouterIDDenied); status.Code(commitErr) != codes.PermissionDenied {
		return fmt.Errorf("nocommit Set update code = %s, want PermissionDenied: %w", status.Code(commitErr), commitErr)
	}
	// Profile denying config delete is refused on Set Delete before session open/commit.
	if delErr := liGNMIDeleteRouterID(ctx, client, liUserNoDelete, lsTestPassword); status.Code(delErr) != codes.PermissionDenied {
		return fmt.Errorf("nodelete Set delete code = %s, want PermissionDenied: %w", status.Code(delErr), delErr)
	}

	// Running configuration must remain completely unchanged after all three denied Sets.
	gotAfterDeny, err := liGNMIGetRouterID(ctx, client, liUserAdmin, lsTestPassword)
	if err != nil {
		return fmt.Errorf("gNMI Get after denied Sets failed: %w", err)
	}
	if gotAfterDeny != liRouterIDInitial {
		return fmt.Errorf("router-id changed after denied Sets: got %q, want %q", gotAfterDeny, liRouterIDInitial)
	}
	afterDenyCfg, err := lsExecSSHPassword(sshPort, liUserAdmin, lsTestPassword, lsCmdShowConfig)
	if err != nil {
		return fmt.Errorf("post-deny show config running failed: %w", err)
	}
	if afterDenyCfg != beforeCfg {
		return errors.New("denied gNMI Set modified running configuration")
	}
	fmt.Fprintln(os.Stderr, "OK: unauthorized gNMI Set update/delete/commit refused with PermissionDenied and running config unchanged")

	// Authorized admin user succeeds and updates running configuration.
	if err := liGNMISetRouterID(ctx, client, liUserAdmin, lsTestPassword, liRouterIDAllowed); err != nil {
		return fmt.Errorf("authorized admin gNMI Set failed: %w", err)
	}
	gotAfterAllow, err := liGNMIGetRouterID(ctx, client, liUserAdmin, lsTestPassword)
	if err != nil {
		return fmt.Errorf("gNMI Get after authorized Set failed: %w", err)
	}
	if gotAfterAllow != liRouterIDAllowed {
		return fmt.Errorf("router-id after authorized Set = %q, want %q", gotAfterAllow, liRouterIDAllowed)
	}
	fmt.Fprintln(os.Stderr, "OK: authorized gNMI Set succeeded and updated running configuration")
	return nil
}

// liFixtureGNMIUserCommitAudited verifies AC-5 on a live daemon with gNMI
// auth-mode user: a committed gNMI Set records audit.ActionConfigCommit under
// audit.GNMI with Actor equal to the authenticated username and never the
// deleted constant "gnmi".
func liFixtureGNMIUserCommitAudited(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gnmi-user-commit-audited <gnmi-port> <ssh-port>")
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

	if err := liGNMISetRouterID(ctx, client, liUserAlice, lsTestPassword, liRouterIDAudited); err != nil {
		return fmt.Errorf("gNMI Set as %s failed: %w", liUserAlice, err)
	}
	gotRouterID, err := liGNMIGetRouterID(ctx, client, liUserAlice, lsTestPassword)
	if err != nil {
		return fmt.Errorf("gNMI Get after commit failed: %w", err)
	}
	if gotRouterID != liRouterIDAudited {
		return fmt.Errorf("committed router-id = %q, want %q", gotRouterID, liRouterIDAudited)
	}

	entries, err := liQueryAuditJSON(sshPort, audit.ActionConfigCommit, audit.GNMI)
	if err != nil {
		return err
	}
	foundAlice := false
	for _, entry := range entries {
		if entry.Actor == liGNMIActorConstant {
			return fmt.Errorf("gNMI commit audit recorded hardcoded actor %q: %+v", liGNMIActorConstant, entry)
		}
		if entry.Actor != liUserAlice {
			continue
		}
		if entry.Surface != audit.GNMI {
			continue
		}
		if entry.Action != audit.ActionConfigCommit {
			continue
		}
		if entry.Outcome != audit.OutcomeSuccess {
			continue
		}
		foundAlice = true
	}
	if !foundAlice {
		return fmt.Errorf("show audit missing config-commit for actor=%q surface=%q: %+v", liUserAlice, audit.GNMI, entries)
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI commit recorded config-commit audit under surface gnmi with authenticated actor alice")
	return nil
}

// liFixtureLGOpenWithProfiles verifies AC-14 (and settles A-6): an explicit
// auth-mode open looking glass serves both HTML and Birdwatcher API routes
// without credentials even when restrictive system authorization profiles are
// active.
func liFixtureLGOpenWithProfiles(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/lg-open-mode-with-authorization-profiles <lg-port>")
	}
	lgPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, lgPort, "looking glass"); err != nil {
		return err
	}
	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	// HTML route /lg/peers must render without credentials and without an auth error banner.
	peersResp, err := liDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGPeersPath), "", nil)
	if err != nil {
		return fmt.Errorf("GET %s failed: %w", liLGPeersPath, err)
	}
	if peersResp.status != http.StatusOK {
		return fmt.Errorf("GET %s returned HTTP %d, want 200: %s", liLGPeersPath, peersResp.status, peersResp.body)
	}
	if !strings.Contains(peersResp.body, liBGPPeersMarker) {
		return fmt.Errorf("GET %s missing %q in HTML body", liLGPeersPath, liBGPPeersMarker)
	}
	if strings.Contains(peersResp.body, liErrorBannerMarker) {
		return fmt.Errorf("GET %s rendered error banner under authorization profiles: %s", liLGPeersPath, peersResp.body)
	}
	fmt.Fprintln(os.Stderr, "OK: auth-mode open looking glass served /lg/peers HTML under authorization profiles")

	// Birdwatcher status API must succeed and carry the configured BGP router-id from show bgp.
	statusResp, err := liDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGStatusPath), "", nil)
	if err != nil {
		return fmt.Errorf("GET %s failed: %w", liLGStatusPath, err)
	}
	if statusResp.status != http.StatusOK {
		return fmt.Errorf("GET %s returned HTTP %d, want 200: %s", liLGStatusPath, statusResp.status, statusResp.body)
	}
	if !strings.Contains(statusResp.body, liOpenRouterID) {
		return fmt.Errorf("GET %s missing configured router-id %q: %s", liLGStatusPath, liOpenRouterID, statusResp.body)
	}

	// Birdwatcher protocols/bgp API must succeed and return JSON protocols object.
	protoResp, err := liDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGBGPProtocolsPath), "", nil)
	if err != nil {
		return fmt.Errorf("GET %s failed: %w", liLGBGPProtocolsPath, err)
	}
	if protoResp.status != http.StatusOK {
		return fmt.Errorf("GET %s returned HTTP %d, want 200: %s", liLGBGPProtocolsPath, protoResp.status, protoResp.body)
	}
	if !strings.Contains(protoResp.body, `"protocols"`) {
		return fmt.Errorf("GET %s missing protocols JSON field: %s", liLGBGPProtocolsPath, protoResp.body)
	}
	fmt.Fprintln(os.Stderr, "OK: auth-mode open looking glass served Birdwatcher API routes under authorization profiles")
	return nil
}

func liCheckLGUserFormRefusals(ctx context.Context, client *http.Client, lgPort string) error {
	wrongResp, err := liLGFormLogin(ctx, client, lgPort, liUserLG, lsWrongPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("form wrong-password POST failed: %w", err)
	}
	if err := liAssertRedirectToLGLogin(wrongResp, liLGPeersPath, true); err != nil {
		return fmt.Errorf("wrong-password form redirect: %w", err)
	}
	if wrongResp.cookie != "" {
		return errors.New("wrong-password form login issued a ze-lg-session cookie")
	}

	unknownResp, err := liLGFormLogin(ctx, client, lgPort, liUserGhost, lsWrongPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("form unknown-user POST failed: %w", err)
	}
	if unknownResp.status != wrongResp.status {
		return fmt.Errorf("unknown-user form status %d != wrong-password status %d", unknownResp.status, wrongResp.status)
	}
	if unknownResp.location != wrongResp.location {
		return fmt.Errorf("unknown-user form location %q != wrong-password location %q", unknownResp.location, wrongResp.location)
	}
	if unknownResp.cookie != "" {
		return errors.New("unknown-user form login issued a ze-lg-session cookie")
	}

	excludedResp, err := liLGFormLogin(ctx, client, lgPort, liUserNoLG, lsTestPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("form excluded-user POST failed: %w", err)
	}
	if excludedResp.status != wrongResp.status {
		return fmt.Errorf("excluded-user form status %d != wrong-password status %d", excludedResp.status, wrongResp.status)
	}
	if excludedResp.location != wrongResp.location {
		return fmt.Errorf("excluded-user form location %q != wrong-password location %q", excludedResp.location, wrongResp.location)
	}
	if excludedResp.cookie != "" {
		return errors.New("excluded-user form login issued a ze-lg-session cookie")
	}
	return nil
}

func liCheckLGUserBasicRefusals(ctx context.Context, client *http.Client, lgPort string) error {
	wrongBasic, err := liLGBasicGet(ctx, client, lgPort, liUserLG, lsWrongPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("basic wrong-password GET failed: %w", err)
	}
	if wrongBasic.status != http.StatusUnauthorized {
		return fmt.Errorf("basic wrong-password status = %d, want 401", wrongBasic.status)
	}
	if wrongBasic.wwwAuth != liBasicChallenge {
		return fmt.Errorf("basic wrong-password WWW-Authenticate = %q, want %q", wrongBasic.wwwAuth, liBasicChallenge)
	}
	if wrongBasic.cookie != "" {
		return errors.New("basic wrong-password issued a ze-lg-session cookie")
	}

	unknownBasic, err := liLGBasicGet(ctx, client, lgPort, liUserGhost, lsWrongPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("basic unknown-user GET failed: %w", err)
	}
	if unknownBasic.status != wrongBasic.status {
		return fmt.Errorf("basic unknown-user status %d != wrong-password status %d", unknownBasic.status, wrongBasic.status)
	}
	if unknownBasic.wwwAuth != wrongBasic.wwwAuth {
		return fmt.Errorf("basic unknown-user WWW-Authenticate %q != %q", unknownBasic.wwwAuth, wrongBasic.wwwAuth)
	}
	if unknownBasic.body != wrongBasic.body {
		return errors.New("basic unknown-user body differs from wrong-password body")
	}

	excludedBasic, err := liLGBasicGet(ctx, client, lgPort, liUserNoLG, lsTestPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("basic excluded-user GET failed: %w", err)
	}
	if excludedBasic.status != wrongBasic.status {
		return fmt.Errorf("basic excluded-user status %d != wrong-password status %d", excludedBasic.status, wrongBasic.status)
	}
	if excludedBasic.wwwAuth != wrongBasic.wwwAuth {
		return fmt.Errorf("basic excluded-user WWW-Authenticate %q != %q", excludedBasic.wwwAuth, wrongBasic.wwwAuth)
	}
	if excludedBasic.body != wrongBasic.body {
		return errors.New("basic excluded-user body differs from wrong-password body")
	}
	return nil
}

// liFixtureLGUserLogin verifies AC-10, AC-16, and AC-22 on a live daemon with
// looking-glass auth-mode user: unauthenticated browser redirect to /lg/login,
// GET /lg/login 200 form, POST /lg/login session cookie issuance and page
// serving, uniform form and Basic Auth refusals across wrong password, unknown
// user, and looking-glass-excluded accounts, audit.LookingGlass auth-fail
// records, Prometheus refusal counters, and POST /lg/logout cookie revocation.
func liFixtureLGUserLogin(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: plugin/lg-user-login <lg-port> <ssh-port> <metrics-port>")
	}
	lgPort, err := lsRequirePort(args[0])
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
	if err := lsWaitTCPReady(ctx, lgPort, "looking glass"); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, sshPort, liLabelSSH); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, metricsPort, "Prometheus"); err != nil {
		return err
	}
	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	// 1. Unauthenticated browser GET /lg/peers -> 303 to /lg/login?return_to=/lg/peers (never 401).
	unauthResp, err := liDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGPeersPath), "", nil)
	if err != nil {
		return fmt.Errorf("unauthenticated GET %s failed: %w", liLGPeersPath, err)
	}
	if err := liAssertRedirectToLGLogin(unauthResp, liLGPeersPath, false); err != nil {
		return fmt.Errorf("unauthenticated %s redirect: %w", liLGPeersPath, err)
	}
	if unauthResp.cookie != "" {
		return errors.New("unauthenticated GET /lg/peers set a session cookie")
	}

	// 2. Follow the redirect to GET /lg/login -> 200 form with no Location and no cookie.
	formResp, err := liDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, unauthResp.location), "", nil)
	if err != nil {
		return fmt.Errorf("GET %s failed: %w", unauthResp.location, err)
	}
	if formResp.status != http.StatusOK {
		return fmt.Errorf("GET %s returned HTTP %d, want 200", unauthResp.location, formResp.status)
	}
	if formResp.location != "" {
		return fmt.Errorf("GET %s unexpectedly redirected to %q", unauthResp.location, formResp.location)
	}
	if !strings.Contains(formResp.body, `name="username"`) {
		return fmt.Errorf("GET %s body missing username input field", unauthResp.location)
	}
	if !strings.Contains(formResp.body, `name="password"`) {
		return fmt.Errorf("GET %s body missing password input field", unauthResp.location)
	}
	fmt.Fprintln(os.Stderr, "OK: unauthenticated /lg/peers redirected 303 to /lg/login and served login form")

	// 3. Refused form logins (wrong password, unknown user, excluded account) return identical 303 failed=1.
	if err := liCheckLGUserFormRefusals(ctx, client, lgPort); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: wrong password, unknown user, and excluded account returned identical 303 form refusals")

	// 4. Refused Authorization: Basic requests return identical 401 with WWW-Authenticate: Basic realm="looking glass".
	if err := liCheckLGUserBasicRefusals(ctx, client, lgPort); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: refused Authorization: Basic returned identical 401 with Basic challenge")

	// 5. Valid POST /lg/login sets ze-lg-session cookie (HttpOnly, SameSite=Strict) and serves /lg/peers.
	okLogin, err := liLGFormLogin(ctx, client, lgPort, liUserLG, lsTestPassword, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("valid POST %s failed: %w", liLGLoginPath, err)
	}
	if okLogin.status != http.StatusSeeOther {
		return fmt.Errorf("valid POST %s status = %d, want 303", liLGLoginPath, okLogin.status)
	}
	if okLogin.location != liLGPeersPath {
		return fmt.Errorf("valid POST %s Location = %q, want %q", liLGLoginPath, okLogin.location, liLGPeersPath)
	}
	if okLogin.cookie == "" {
		return errors.New("valid POST /lg/login issued no ze-lg-session cookie")
	}
	lowerCookie := strings.ToLower(okLogin.setCookieHeader)
	if !strings.Contains(lowerCookie, "httponly") {
		return fmt.Errorf("ze-lg-session cookie missing HttpOnly: %q", okLogin.setCookieHeader)
	}
	if !strings.Contains(lowerCookie, "samesite=strict") {
		return fmt.Errorf("ze-lg-session cookie missing SameSite=Strict: %q", okLogin.setCookieHeader)
	}

	authedPeers, err := liLGCookieRequest(ctx, client, http.MethodGet, lgPort, okLogin.cookie, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("authenticated GET %s failed: %w", liLGPeersPath, err)
	}
	if authedPeers.status != http.StatusOK {
		return fmt.Errorf("authenticated GET %s status = %d, want 200", liLGPeersPath, authedPeers.status)
	}
	if !strings.Contains(authedPeers.body, liBGPPeersMarker) {
		return fmt.Errorf("authenticated GET %s missing %q", liLGPeersPath, liBGPPeersMarker)
	}
	if strings.Contains(authedPeers.body, liErrorBannerMarker) {
		return fmt.Errorf("authenticated GET %s rendered error banner: %s", liLGPeersPath, authedPeers.body)
	}
	fmt.Fprintln(os.Stderr, "OK: POST /lg/login set ze-lg-session cookie and served /lg/peers")

	// 6. POST /lg/logout revokes the session cookie.
	logoutResp, err := liLGCookieRequest(ctx, client, http.MethodPost, lgPort, okLogin.cookie, liLGLogoutPath)
	if err != nil {
		return fmt.Errorf("POST %s failed: %w", liLGLogoutPath, err)
	}
	if logoutResp.status != http.StatusSeeOther {
		return fmt.Errorf("POST %s status = %d, want 303", liLGLogoutPath, logoutResp.status)
	}
	afterLogout, err := liLGCookieRequest(ctx, client, http.MethodGet, lgPort, okLogin.cookie, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("post-logout GET %s failed: %w", liLGPeersPath, err)
	}
	if err := liAssertRedirectToLGLogin(afterLogout, liLGPeersPath, false); err != nil {
		return fmt.Errorf("post-logout cookie was not revoked: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: POST /lg/logout revoked ze-lg-session cookie")

	// 7. Audit log records looking-glass auth-fail for all three refused actors without password bytes.
	entries, err := liQueryAuditJSON(sshPort, audit.ActionAuthFail, liSurfaceLookingGlass)
	if err != nil {
		return err
	}
	for _, actor := range []string{liUserLG, liUserGhost, liUserNoLG} {
		if !liAuditHasActor(entries, actor, liSurfaceLookingGlass, audit.ActionAuthFail) {
			return fmt.Errorf("show audit missing %s auth-fail for actor %q: %+v", liSurfaceLookingGlass, actor, entries)
		}
	}
	if err := liAssertNoPasswordInAudit(entries, lsWrongPassword, lsTestPassword); err != nil {
		return err
	}

	// 8. Prometheus metrics record both login-service refusal and LG credential refusal counters.
	metricsText, err := lsScrapePrometheus(ctx, metricsPort)
	if err != nil {
		return err
	}
	lsCount, lsFound, err := lsRefusedCounterValue(metricsText, liSurfaceLookingGlass)
	if err != nil {
		return err
	}
	if !lsFound {
		return fmt.Errorf("missing %s{service=%q} metric", lsRefusedMetric, liSurfaceLookingGlass)
	}
	if lsCount < 2 {
		return fmt.Errorf("%s{service=%q} = %v, want >= 2", lsRefusedMetric, liSurfaceLookingGlass, lsCount)
	}
	lgCount, lgFound, err := liMetricValue(metricsText, liLGRefusedMetric, "reason", "credential")
	if err != nil {
		return err
	}
	if !lgFound {
		return fmt.Errorf("missing %s{reason=\"credential\"} metric", liLGRefusedMetric)
	}
	if lgCount < 6 {
		return fmt.Errorf("%s{reason=\"credential\"} = %v, want >= 6", liLGRefusedMetric, lgCount)
	}
	fmt.Fprintln(os.Stderr, "OK: looking-glass audit records and refusal metrics verified")
	return nil
}
