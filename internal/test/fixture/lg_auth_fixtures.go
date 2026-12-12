// Design: docs/architecture/api/architecture.md -- looking-glass auth-mode, RBAC, SSE revocation, Birdwatcher, and rate-limit functional fixtures.
// Related: register_lg_auth.go -- registers these fixture drivers.
// Related: login_identity_fixtures.go -- shared HTTP, cookie, Basic Auth, and Prometheus helpers.
// Related: login_service_helpers.go -- shared daemon lifecycle, reload, and TCP readiness helpers.

package fixture

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	lgaUserBob     = "bob"
	lgaUserBGPOnly = "bgponly"
	lgaUserLocked  = "locked"

	lgaLabelLG = "looking glass"

	lgaEventsPath          = "/lg/events"
	lgaRFC8522CmdPath      = "/.well-known/looking-glass/v1/cmd"
	lgaRFC8522RoutersPath  = "/.well-known/looking-glass/v1/routers"
	lgaRFC8522BGPSumPath   = "/.well-known/looking-glass/v1/show/bgp/summary"
	lgaRFC8522RoutePath    = "/.well-known/looking-glass/v1/show/route/192.0.2.1"
	lgaRFC8522PingPath     = "/.well-known/looking-glass/v1/ping/192.0.2.1"
	lgaTestPeerAS          = "65001"
	lgaHeaderContentType   = "Content-Type"
	lgaHeaderRetryAfter    = "Retry-After"
	lgaHeaderCacheControl  = "Cache-Control"
	lgaHeaderHXRequest     = headerHXRequest
	lgaCacheNoStore        = "no-store"
	lgaContentTypeJSON     = "application/json"
	lgaRefusedLimitWindow  = 10
	lgaStreamReadTimeout   = 15 * time.Second
	lgaRevokeWaitTimeout   = 5 * time.Second
	lgaSurviveCheckWindow  = 600 * time.Millisecond
	lgaReloadPasswordHash  = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" //nolint:gosec // G101: the bcrypt hash of a synthetic fixture password
	lgaExpectedLimitHits   = 3
	lgaSSEEventPrefix      = "event:"
	lgaSSEDataPrefix       = "data:"
	lgaUnauthorizedMessage = "unauthorized"
)

// lgaHTTPResponse captures full status, auth/rate-limit headers, cookie, and body.
type lgaHTTPResponse struct {
	status       int
	location     string
	wwwAuth      string
	contentType  string
	retryAfter   string
	cacheControl string
	cookie       string
	body         string
}

func lgaDoHTTP(ctx context.Context, client *http.Client, method, endpoint, body string, headers map[string]string) (lgaHTTPResponse, error) {
	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return lgaHTTPResponse{}, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return lgaHTTPResponse{}, err
	}
	defer resp.Body.Close() //nolint:errcheck // body fully read below
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return lgaHTTPResponse{}, err
	}
	var cookie string
	for _, value := range resp.Header.Values(liHeaderSetCookie) {
		if !strings.HasPrefix(value, liLGCookiePrefix) {
			continue
		}
		pair, _, _ := strings.Cut(value, ";")
		if _, tok, ok := strings.Cut(pair, "="); ok {
			cookie = tok
			break
		}
	}
	return lgaHTTPResponse{
		status:       resp.StatusCode,
		location:     resp.Header.Get(liHeaderLocation),
		wwwAuth:      resp.Header.Get(lsHeaderWWWAuth),
		contentType:  resp.Header.Get(lgaHeaderContentType),
		retryAfter:   resp.Header.Get(lgaHeaderRetryAfter),
		cacheControl: resp.Header.Get(lgaHeaderCacheControl),
		cookie:       cookie,
		body:         string(rawBody),
	}, nil
}

func lgaBasicHeader(username, password string) map[string]string {
	raw := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	return map[string]string{headerAuthorization: "Basic " + raw}
}

func lgaAssertJSendStatus(body, wantStatus string) error {
	var env map[string]any
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		return fmt.Errorf("body is not valid JSON (%w): %s", err, body)
	}
	got, _ := env["status"].(string)
	if got != wantStatus {
		return fmt.Errorf("JSend status = %q, want %q (body: %s)", got, wantStatus, body)
	}
	return nil
}

func lgaAssertJSONError(body string) error {
	var env map[string]any
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		return fmt.Errorf("body is not valid JSON (%w): %s", err, body)
	}
	msg, _ := env[fieldError].(string)
	if msg == "" {
		return fmt.Errorf("JSON body missing non-empty error field: %s", body)
	}
	return nil
}

func lgaAssertRateLimitAnswer(resp lgaHTTPResponse, label string) error {
	if resp.status != http.StatusTooManyRequests {
		return fmt.Errorf("%s status = %d, want 429 (body: %s)", label, resp.status, resp.body)
	}
	secs, err := strconv.Atoi(strings.TrimSpace(resp.retryAfter))
	if err != nil {
		return fmt.Errorf("%s Retry-After = %q, want positive integer seconds: %w", label, resp.retryAfter, err)
	}
	if secs <= 0 {
		return fmt.Errorf("%s Retry-After = %q, want positive integer seconds", label, resp.retryAfter)
	}
	if !strings.Contains(strings.ToLower(resp.cacheControl), lgaCacheNoStore) {
		return fmt.Errorf("%s Cache-Control = %q, want %q", label, resp.cacheControl, lgaCacheNoStore)
	}
	return nil
}

// lgaFixtureOpenModeStaysPublic verifies AC-14 (and AC-31 plaintext open mode):
// explicit auth-mode open serves HTML, Birdwatcher JSON, and RFC 8522 JSend
// endpoints without credentials.
func lgaFixtureOpenModeStaysPublic(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/lg-open-mode-stays-public <lg-port>")
	}
	lgPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, lgPort, lgaLabelLG); err != nil {
		return err
	}
	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	peersResp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGPeersPath), "", nil)
	if err != nil {
		return fmt.Errorf("GET %s: %w", liLGPeersPath, err)
	}
	if peersResp.status != http.StatusOK {
		return fmt.Errorf("GET %s status = %d, want 200", liLGPeersPath, peersResp.status)
	}
	if !strings.Contains(peersResp.body, liBGPPeersMarker) {
		return fmt.Errorf("GET %s missing %q", liLGPeersPath, liBGPPeersMarker)
	}
	if strings.Contains(peersResp.body, liErrorBannerMarker) {
		return fmt.Errorf("GET %s rendered error banner: %s", liLGPeersPath, peersResp.body)
	}
	fmt.Fprintln(os.Stderr, "OK: auth-mode open looking glass served /lg/peers HTML without credentials")

	for _, path := range []string{liLGStatusPath, liLGBGPProtocolsPath} {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, path), "", nil)
		if err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		if resp.status != http.StatusOK {
			return fmt.Errorf("GET %s status = %d, want 200 (body: %s)", path, resp.status, resp.body)
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(resp.body), &decoded); err != nil {
			return fmt.Errorf("GET %s invalid JSON (%w): %s", path, err, resp.body)
		}
	}

	rfcResp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, lgaRFC8522CmdPath), "", nil)
	if err != nil {
		return fmt.Errorf("GET %s: %w", lgaRFC8522CmdPath, err)
	}
	if rfcResp.status != http.StatusOK {
		return fmt.Errorf("GET %s status = %d, want 200 (body: %s)", lgaRFC8522CmdPath, rfcResp.status, rfcResp.body)
	}
	if err := lgaAssertJSendStatus(rfcResp.body, "success"); err != nil {
		return fmt.Errorf("GET %s: %w", lgaRFC8522CmdPath, err)
	}
	fmt.Fprintln(os.Stderr, "OK: auth-mode open looking glass served Birdwatcher and RFC 8522 APIs without credentials")
	return nil
}

func lgaBuildReloadConfig(lgPort string, includeAlice bool) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tauthentication {\n")
	if includeAlice {
		tb.Str("\t\tuser ").Str(liUserAlice).Str(" {\n\t\t\tpassword \"").Str(lgaReloadPasswordHash).Str("\"\n\t\t\tprofile [ lg-viewer ]\n\t\t}\n")
	}
	tb.Str("\t\tuser ").Str(lgaUserBob).Str(" {\n\t\t\tpassword \"").Str(lgaReloadPasswordHash).Str("\"\n\t\t\tprofile [ lg-viewer ]\n\t\t}\n")
	tb.Str("\t}\n\tauthorization {\n\t\tprofile lg-viewer {\n\t\t\trun { default-action allow; }\n\t\t\tedit { default-action deny; }\n\t\t}\n\t}\n}\n")
	tb.Str("environment {\n\tlooking-glass {\n\t\tenabled true\n\t\tauth-mode user\n\t\tserver main {\n\t\t\tip 127.0.0.1\n\t\t\tport ").Str(lgPort).Str("\n\t\t\ttls false\n\t\t}\n\t}\n}\n")
	tb.Str("bgp {\n\trouter-id 10.0.0.1\n\tsession {\n\t\tasn { local 65000; }\n\t}\n}\n")
	return tb.String()
}

type lgaSSEStream struct {
	resp   *http.Response
	cancel context.CancelFunc
	done   chan error
}

func lgaDrainSSEBody(body io.ReadCloser, transport *http.Transport, firstReady, done chan<- error) {
	defer body.Close() //nolint:errcheck // SSE teardown
	defer transport.CloseIdleConnections()
	reader := bufio.NewReader(body)
	sawEvent := false
	for {
		line, readErr := reader.ReadString('\n')
		if !sawEvent && (strings.HasPrefix(line, lgaSSEEventPrefix) || strings.HasPrefix(line, lgaSSEDataPrefix)) {
			sawEvent = true
			firstReady <- nil
		}
		if readErr != nil {
			if !sawEvent {
				firstReady <- readErr
			}
			done <- readErr
			return
		}
	}
}

func lgaOpenSSEStream(ctx context.Context, lgPort, cookie string) (*lgaSSEStream, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, liHTTPURL(lgPort, lgaEventsPath), http.NoBody)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set(liHeaderCookie, liLGCookiePrefix+cookie)
	transport := &http.Transport{Proxy: nil}
	client := &http.Client{Transport: transport}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close() //nolint:errcheck // non-200 teardown
		cancel()
		return nil, fmt.Errorf("GET %s status = %d, want 200 (body: %s)", lgaEventsPath, resp.StatusCode, string(body))
	}

	firstReady := make(chan error, 1)
	done := make(chan error, 1)
	go lgaDrainSSEBody(resp.Body, transport, firstReady, done)

	select {
	case err := <-firstReady:
		if err != nil {
			cancel()
			return nil, fmt.Errorf("waiting for initial SSE event: %w", err)
		}
	case <-time.After(lgaStreamReadTimeout):
		cancel()
		return nil, errors.New("timed out waiting for initial SSE event")
	}
	return &lgaSSEStream{resp: resp, cancel: cancel, done: done}, nil
}

// lgaFixtureEventsEndsOnUserRemoval verifies AC-18: removing a local user on
// SIGHUP reload closes that user's open /lg/events SSE stream and invalidates
// their ze-lg-session cookie, while an unaffected local user keeps both.
func lgaFixtureEventsEndsOnUserRemoval(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: reload/lg-events-ends-on-user-removal <lg-port>")
	}
	lgPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp("", "lg-events-revocation-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // fixture scratch dir

	cfgPath := filepath.Join(workDir, "ze.conf")
	if err := lsWriteFile(cfgPath, lgaBuildReloadConfig(lgPort, true)); err != nil {
		return err
	}
	daemon, err := lsStartDaemon(ctx, workDir, cfgPath, nil)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := lsWaitTCPReady(ctx, lgPort, lgaLabelLG); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.logText())
	}

	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	aliceLogin, err := liLGFormLogin(ctx, client, lgPort, liUserAlice, lsTestPassword)
	if err != nil {
		return fmt.Errorf("alice login failed: %w", err)
	}
	if aliceLogin.cookie == "" {
		return fmt.Errorf("alice login issued no cookie (status=%d)", aliceLogin.status)
	}
	bobLogin, err := liLGFormLogin(ctx, client, lgPort, lgaUserBob, lsTestPassword)
	if err != nil {
		return fmt.Errorf("bob login failed: %w", err)
	}
	if bobLogin.cookie == "" {
		return fmt.Errorf("bob login issued no cookie (status=%d)", bobLogin.status)
	}

	aliceStream, err := lgaOpenSSEStream(ctx, lgPort, aliceLogin.cookie)
	if err != nil {
		return fmt.Errorf("open alice SSE stream: %w", err)
	}
	defer aliceStream.cancel()

	bobStream, err := lgaOpenSSEStream(ctx, lgPort, bobLogin.cookie)
	if err != nil {
		return fmt.Errorf("open bob SSE stream: %w", err)
	}
	defer bobStream.cancel()
	fmt.Fprintln(os.Stderr, "OK: pre-reload /lg/events SSE streams opened and delivered initial events to alice and bob")

	if err := lsWriteFile(cfgPath, lgaBuildReloadConfig(lgPort, false)); err != nil {
		return err
	}
	if err := daemon.reloadAndWait(ctx); err != nil {
		return err
	}

	select {
	case readErr := <-aliceStream.done:
		if !errors.Is(readErr, io.EOF) {
			return errors.Join(errors.New("alice SSE stream ended with an unexpected error, want EOF"), readErr)
		}
	case <-time.After(lgaRevokeWaitTimeout):
		return errors.New("alice /lg/events SSE stream did not close after user removal reload")
	}

	aliceAfter, err := liLGCookieRequest(ctx, client, http.MethodGet, lgPort, aliceLogin.cookie, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("post-reload GET /lg/peers for alice: %w", err)
	}
	if err := liAssertRedirectToLGLogin(aliceAfter, false); err != nil {
		return fmt.Errorf("removed user alice cookie was not invalidated: %w", err)
	}
	fmt.Fprintln(os.Stderr, "OK: removing local user alice closed her /lg/events SSE stream and invalidated her cookie")

	select {
	case readErr := <-bobStream.done:
		return errors.Join(errors.New("unaffected user bob SSE stream closed unexpectedly across reload"), readErr)
	case <-time.After(lgaSurviveCheckWindow):
	}
	bobAfter, err := liLGCookieRequest(ctx, client, http.MethodGet, lgPort, bobLogin.cookie, liLGPeersPath)
	if err != nil {
		return fmt.Errorf("post-reload GET /lg/peers for bob: %w", err)
	}
	if bobAfter.status != http.StatusOK {
		return fmt.Errorf("unaffected user bob GET /lg/peers status = %d, want 200", bobAfter.status)
	}
	fmt.Fprintln(os.Stderr, "OK: unaffected local user bob kept his /lg/events SSE stream and session cookie across reload")
	return nil
}

// lgaFixtureUserQueryAuthorization verifies AC-19 (D-4): profile-allowed
// queries return 200, profile-denied queries return HTTP 403 across HTML, HTMX,
// Birdwatcher JSON, and RFC 8522 JSend, and denied `resolve cymru asn-name`
// degrades to bare ASNs without failing the page.
func lgaFixtureUserQueryAuthorization(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/lg-user-query-authorization <lg-port>")
	}
	lgPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, lgPort, lgaLabelLG); err != nil {
		return err
	}
	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	// 1. bgponly user: allowed show bgp, denied resolve cymru asn-name / show route / show ping.
	bgpLogin, err := liLGFormLogin(ctx, client, lgPort, lgaUserBGPOnly, lsTestPassword)
	if err != nil {
		return fmt.Errorf("bgponly login failed: %w", err)
	}
	if bgpLogin.cookie == "" {
		return fmt.Errorf("bgponly login issued no cookie (status=%d)", bgpLogin.status)
	}
	bgpPeers, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGPeersPath), "", map[string]string{
		liHeaderCookie: liLGCookiePrefix + bgpLogin.cookie,
	})
	if err != nil {
		return fmt.Errorf("bgponly GET %s: %w", liLGPeersPath, err)
	}
	if bgpPeers.status != http.StatusOK {
		return fmt.Errorf("bgponly GET %s status = %d, want 200 (body: %s)", liLGPeersPath, bgpPeers.status, bgpPeers.body)
	}
	if !strings.Contains(bgpPeers.body, lgaTestPeerAS) {
		return fmt.Errorf("bgponly GET %s missing peer AS %s", liLGPeersPath, lgaTestPeerAS)
	}
	if strings.Contains(bgpPeers.body, liErrorBannerMarker) {
		return fmt.Errorf("bgponly GET %s rendered error banner despite bare-ASN degradation: %s", liLGPeersPath, bgpPeers.body)
	}

	bgpProto, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGBGPProtocolsPath), "", lgaBasicHeader(lgaUserBGPOnly, lsTestPassword))
	if err != nil {
		return fmt.Errorf("bgponly GET %s: %w", liLGBGPProtocolsPath, err)
	}
	if bgpProto.status != http.StatusOK {
		return fmt.Errorf("bgponly GET %s status = %d, want 200", liLGBGPProtocolsPath, bgpProto.status)
	}

	bgpRFC, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, lgaRFC8522BGPSumPath), "", lgaBasicHeader(lgaUserBGPOnly, lsTestPassword))
	if err != nil {
		return fmt.Errorf("bgponly GET %s: %w", lgaRFC8522BGPSumPath, err)
	}
	if bgpRFC.status != http.StatusOK {
		return fmt.Errorf("bgponly GET %s status = %d, want 200 (body: %s)", lgaRFC8522BGPSumPath, bgpRFC.status, bgpRFC.body)
	}
	if err := lgaAssertJSendStatus(bgpRFC.body, "success"); err != nil {
		return fmt.Errorf("bgponly GET %s: %w", lgaRFC8522BGPSumPath, err)
	}
	fmt.Fprintln(os.Stderr, "OK: bgp-only user received 200 on allowed BGP routes and degraded gracefully without asn-name permission")

	// 2. bgponly denied RFC 8522 commands (show route, show ping) -> 403 JSend error.
	for _, path := range []string{lgaRFC8522RoutePath, lgaRFC8522PingPath} {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, path), "", lgaBasicHeader(lgaUserBGPOnly, lsTestPassword))
		if err != nil {
			return fmt.Errorf("bgponly GET %s: %w", path, err)
		}
		if resp.status != http.StatusForbidden {
			return fmt.Errorf("bgponly GET %s status = %d, want 403 (body: %s)", path, resp.status, resp.body)
		}
		if err := lgaAssertJSendStatus(resp.body, statusError); err != nil {
			return fmt.Errorf("bgponly GET %s: %w", path, err)
		}
	}

	// 3. locked user (all commands denied) -> 403 on HTML, HTMX, Birdwatcher JSON, and RFC 8522 JSend.
	lockedLogin, err := liLGFormLogin(ctx, client, lgPort, lgaUserLocked, lsTestPassword)
	if err != nil {
		return fmt.Errorf("locked login failed: %w", err)
	}
	if lockedLogin.cookie == "" {
		return fmt.Errorf("locked login issued no cookie (status=%d)", lockedLogin.status)
	}
	lockedHTML, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGPeersPath), "", map[string]string{
		liHeaderCookie: liLGCookiePrefix + lockedLogin.cookie,
	})
	if err != nil {
		return fmt.Errorf("locked HTML GET %s: %w", liLGPeersPath, err)
	}
	if lockedHTML.status != http.StatusForbidden {
		return fmt.Errorf("locked HTML GET %s status = %d, want 403", liLGPeersPath, lockedHTML.status)
	}
	if !strings.Contains(lockedHTML.body, "permission denied") {
		return fmt.Errorf("locked HTML GET %s missing permission denied: %s", liLGPeersPath, lockedHTML.body)
	}

	lockedHTMX, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGPeersPath), "", map[string]string{
		liHeaderCookie:     liLGCookiePrefix + lockedLogin.cookie,
		lgaHeaderHXRequest: valueTrue,
	})
	if err != nil {
		return fmt.Errorf("locked HTMX GET %s: %w", liLGPeersPath, err)
	}
	if lockedHTMX.status != http.StatusForbidden {
		return fmt.Errorf("locked HTMX GET %s status = %d, want 403", liLGPeersPath, lockedHTMX.status)
	}
	if !strings.Contains(lockedHTMX.body, "error-fragment") {
		return fmt.Errorf("locked HTMX GET %s missing %q: %s", liLGPeersPath, "error-fragment", lockedHTMX.body)
	}

	lockedAPI, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGBGPProtocolsPath), "", lgaBasicHeader(lgaUserLocked, lsTestPassword))
	if err != nil {
		return fmt.Errorf("locked API GET %s: %w", liLGBGPProtocolsPath, err)
	}
	if lockedAPI.status != http.StatusForbidden {
		return fmt.Errorf("locked API GET %s status = %d, want 403", liLGBGPProtocolsPath, lockedAPI.status)
	}
	if err := lgaAssertJSONError(lockedAPI.body); err != nil {
		return fmt.Errorf("locked API GET %s: %w", liLGBGPProtocolsPath, err)
	}

	lockedRFC, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, lgaRFC8522BGPSumPath), "", lgaBasicHeader(lgaUserLocked, lsTestPassword))
	if err != nil {
		return fmt.Errorf("locked RFC 8522 GET %s: %w", lgaRFC8522BGPSumPath, err)
	}
	if lockedRFC.status != http.StatusForbidden {
		return fmt.Errorf("locked RFC 8522 GET %s status = %d, want 403", lgaRFC8522BGPSumPath, lockedRFC.status)
	}
	if err := lgaAssertJSendStatus(lockedRFC.body, statusError); err != nil {
		return fmt.Errorf("locked RFC 8522 GET %s: %w", lgaRFC8522BGPSumPath, err)
	}
	fmt.Fprintln(os.Stderr, "OK: denied commands returned HTTP 403 on HTML, HTMX, Birdwatcher JSON, and RFC 8522 JSend")
	return nil
}

// lgaFixtureUserModeBirdwatcher verifies AC-20 (D-3, C-5): Birdwatcher and
// RFC 8522 endpoints return 401 with WWW-Authenticate: Basic realm="looking
// glass" and JSON/JSend bodies without redirecting when unauthenticated, and
// return 200 with Basic Auth (setting no cookie) or with a ze-lg-session cookie.
func lgaFixtureUserModeBirdwatcher(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/lg-user-mode-birdwatcher <lg-port>")
	}
	lgPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, lgPort, lgaLabelLG); err != nil {
		return err
	}
	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	// 1. Unauthenticated API paths never redirect; return 401 + Basic challenge + JSON/JSend.
	for _, path := range []string{liLGStatusPath, liLGBGPProtocolsPath} {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, path), "", nil)
		if err != nil {
			return fmt.Errorf("unauthenticated GET %s: %w", path, err)
		}
		if resp.status != http.StatusUnauthorized {
			return fmt.Errorf("unauthenticated GET %s status = %d, want 401", path, resp.status)
		}
		if resp.location != "" {
			return fmt.Errorf("unauthenticated GET %s unexpectedly redirected to %q", path, resp.location)
		}
		if resp.wwwAuth != liBasicChallenge {
			return fmt.Errorf("unauthenticated GET %s WWW-Authenticate = %q, want %q", path, resp.wwwAuth, liBasicChallenge)
		}
		if !strings.Contains(resp.contentType, lgaContentTypeJSON) {
			return fmt.Errorf("unauthenticated GET %s Content-Type = %q, want JSON", path, resp.contentType)
		}
		if err := lgaAssertJSONError(resp.body); err != nil {
			return fmt.Errorf("unauthenticated GET %s: %w", path, err)
		}
	}
	for _, path := range []string{lgaRFC8522RoutersPath, lgaRFC8522CmdPath} {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, path), "", nil)
		if err != nil {
			return fmt.Errorf("unauthenticated GET %s: %w", path, err)
		}
		if resp.status != http.StatusUnauthorized {
			return fmt.Errorf("unauthenticated GET %s status = %d, want 401", path, resp.status)
		}
		if resp.location != "" {
			return fmt.Errorf("unauthenticated GET %s unexpectedly redirected to %q", path, resp.location)
		}
		if resp.wwwAuth != liBasicChallenge {
			return fmt.Errorf("unauthenticated GET %s WWW-Authenticate = %q, want %q", path, resp.wwwAuth, liBasicChallenge)
		}
		if !strings.Contains(resp.body, lgaUnauthorizedMessage) {
			return fmt.Errorf("unauthenticated GET %s body missing %q: %s", path, lgaUnauthorizedMessage, resp.body)
		}
		if err := lgaAssertJSendStatus(resp.body, statusError); err != nil {
			return fmt.Errorf("unauthenticated GET %s: %w", path, err)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: unauthenticated Birdwatcher and RFC 8522 API requests answered 401 with Basic challenge and JSON/JSend bodies")

	// 2. Valid HTTP Basic Auth returns 200 and issues no session cookie.
	basicHeaders := lgaBasicHeader(liUserLG, lsTestPassword)
	for _, path := range []string{liLGStatusPath, liLGBGPProtocolsPath, lgaRFC8522RoutersPath, lgaRFC8522CmdPath} {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, path), "", basicHeaders)
		if err != nil {
			return fmt.Errorf("basic-auth GET %s: %w", path, err)
		}
		if resp.status != http.StatusOK {
			return fmt.Errorf("basic-auth GET %s status = %d, want 200 (body: %s)", path, resp.status, resp.body)
		}
		if resp.cookie != "" {
			return fmt.Errorf("basic-auth GET %s unexpectedly issued a session cookie", path)
		}
		if strings.HasPrefix(path, "/.well-known/") {
			if err := lgaAssertJSendStatus(resp.body, "success"); err != nil {
				return fmt.Errorf("basic-auth GET %s: %w", path, err)
			}
		}
	}
	fmt.Fprintln(os.Stderr, "OK: valid Basic Auth served Birdwatcher and RFC 8522 APIs with 200 and no session cookie")

	// 3. Valid ze-lg-session cookie also serves Birdwatcher and RFC 8522 APIs with 200.
	loginResp, err := liLGFormLogin(ctx, client, lgPort, liUserLG, lsTestPassword)
	if err != nil {
		return fmt.Errorf("form login failed: %w", err)
	}
	if loginResp.cookie == "" {
		return fmt.Errorf("form login issued no cookie (status=%d)", loginResp.status)
	}
	cookieHeaders := map[string]string{liHeaderCookie: liLGCookiePrefix + loginResp.cookie}
	for _, path := range []string{liLGStatusPath, liLGBGPProtocolsPath, lgaRFC8522RoutersPath} {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, path), "", cookieHeaders)
		if err != nil {
			return fmt.Errorf("cookie GET %s: %w", path, err)
		}
		if resp.status != http.StatusOK {
			return fmt.Errorf("cookie GET %s status = %d, want 200 (body: %s)", path, resp.status, resp.body)
		}
		if strings.HasPrefix(path, "/.well-known/") {
			if err := lgaAssertJSendStatus(resp.body, "success"); err != nil {
				return fmt.Errorf("cookie GET %s: %w", path, err)
			}
		}
	}
	fmt.Fprintln(os.Stderr, "OK: valid ze-lg-session cookie served Birdwatcher and RFC 8522 APIs with 200")
	return nil
}

// lgaFixtureRefusedLoginLimit verifies AC-13 and AC-27 (RFC6585-4-1): after 10
// failed logins from one IP within the window, subsequent attempts return HTTP
// 429 with Retry-After and Cache-Control: no-store across API, RFC 8522, and
// form login routes, and Prometheus counts credential=10 and limit>=3.
func lgaFixtureRefusedLoginLimit(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/lg-refused-login-limit <lg-port> <metrics-port>")
	}
	lgPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	metricsPort, err := lsRequirePort(args[1])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, lgPort, lgaLabelLG); err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, metricsPort, "Prometheus"); err != nil {
		return err
	}
	client, closeIdle := liNewPlainHTTPClient()
	defer closeIdle()

	badBasic := lgaBasicHeader(liUserLG, lsWrongPassword)
	for i := range lgaRefusedLimitWindow {
		resp, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGStatusPath), "", badBasic)
		if err != nil {
			return fmt.Errorf("refused attempt %d: %w", i+1, err)
		}
		if resp.status != http.StatusUnauthorized {
			return fmt.Errorf("refused attempt %d status = %d, want 401", i+1, resp.status)
		}
		if resp.wwwAuth != liBasicChallenge {
			return fmt.Errorf("refused attempt %d WWW-Authenticate = %q, want %q", i+1, resp.wwwAuth, liBasicChallenge)
		}
	}

	// 11th attempt on Birdwatcher API -> 429 + Retry-After + Cache-Control: no-store + JSON.
	apiLimited, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, liLGStatusPath), "", badBasic)
	if err != nil {
		return fmt.Errorf("11th attempt on %s: %w", liLGStatusPath, err)
	}
	if err := lgaAssertRateLimitAnswer(apiLimited, liLGStatusPath); err != nil {
		return err
	}
	if err := lgaAssertJSONError(apiLimited.body); err != nil {
		return fmt.Errorf("11th attempt JSON body: %w", err)
	}

	// 12th attempt on RFC 8522 -> 429 + Retry-After + Cache-Control: no-store + JSend.
	rfcLimited, err := lgaDoHTTP(ctx, client, http.MethodGet, liHTTPURL(lgPort, lgaRFC8522RoutersPath), "", badBasic)
	if err != nil {
		return fmt.Errorf("12th attempt on %s: %w", lgaRFC8522RoutersPath, err)
	}
	if err := lgaAssertRateLimitAnswer(rfcLimited, lgaRFC8522RoutersPath); err != nil {
		return err
	}
	if err := lgaAssertJSendStatus(rfcLimited.body, statusError); err != nil {
		return fmt.Errorf("12th attempt JSend body: %w", err)
	}

	// 13th attempt on POST /lg/login -> 429 + Retry-After + Cache-Control: no-store + form HTML.
	formBody := url.Values{
		formFieldUsername: {liUserLG},
		formFieldPassword: {lsWrongPassword},
		"return_to":       {liLGPeersPath},
	}.Encode()
	formLimited, err := lgaDoHTTP(ctx, client, http.MethodPost, liHTTPURL(lgPort, liLGLoginPath), formBody, map[string]string{
		lgaHeaderContentType: liFormContentType,
	})
	if err != nil {
		return fmt.Errorf("13th attempt on POST %s: %w", liLGLoginPath, err)
	}
	if err := lgaAssertRateLimitAnswer(formLimited, "POST "+liLGLoginPath); err != nil {
		return err
	}
	if !strings.Contains(formLimited.body, `name="username"`) {
		return fmt.Errorf("13th attempt POST %s missing login form", liLGLoginPath)
	}
	fmt.Fprintln(os.Stderr, "OK: first 10 refused logins answered 401 and 11th+ answered 429 with Retry-After and Cache-Control: no-store")

	metricsText, err := lsScrapePrometheus(ctx, metricsPort)
	if err != nil {
		return err
	}
	credCount, credFound, err := liMetricValue(metricsText, liLGRefusedMetric, "reason", "credential")
	if err != nil {
		return err
	}
	if !credFound {
		return fmt.Errorf("missing %s{reason=\"credential\"} metric", liLGRefusedMetric)
	}
	if credCount != lgaRefusedLimitWindow {
		return fmt.Errorf("%s{reason=\"credential\"} = %v, want %d", liLGRefusedMetric, credCount, lgaRefusedLimitWindow)
	}
	limitCount, limitFound, err := liMetricValue(metricsText, liLGRefusedMetric, "reason", liReasonLimit)
	if err != nil {
		return err
	}
	if !limitFound {
		return fmt.Errorf("missing %s{reason=\"limit\"} metric", liLGRefusedMetric)
	}
	if limitCount < lgaExpectedLimitHits {
		return fmt.Errorf("%s{reason=\"limit\"} = %v, want >= %d", liLGRefusedMetric, limitCount, lgaExpectedLimitHits)
	}
	fmt.Fprintln(os.Stderr, "OK: Prometheus metrics recorded credential=10 and limit>=3 refusals")
	return nil
}
