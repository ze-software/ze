// Design: docs/architecture/web-interface.md -- functional fixture drivers for web UI and REST RFC 7235 challenge and GET /login contract (AC-23, AC-24, AC-26).
// Related: register_web_rest_challenge.go -- registers these fixture drivers.
// Related: login_service_helpers.go -- shared HTTPS/HTTP client and TCP readiness helpers.

package fixture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	wrcWebChallenge  = `Basic realm="ze web"`
	wrcRESTChallenge = `Bearer realm="ze api"`
	wrcNoticeFailed  = "Invalid username or password."
)

type wrcHTTPResp struct {
	status     int
	location   string
	hxRedirect string
	wwwAuth    string
	setCookies []string
	cookie     string
	body       string
}

func wrcDo(ctx context.Context, client *http.Client, method, targetURL string, headers map[string]string, body io.Reader) (wrcHTTPResp, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return wrcHTTPResp{}, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return wrcHTTPResp{}, err
	}
	defer resp.Body.Close() //nolint:errcheck // body fully read below
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return wrcHTTPResp{}, err
	}
	var sessionTok string
	setCookies := resp.Header.Values("Set-Cookie")
	for _, value := range setCookies {
		if !strings.HasPrefix(value, lsCookiePrefix) {
			continue
		}
		pair, _, _ := strings.Cut(value, ";")
		if _, tok, ok := strings.Cut(pair, "="); ok {
			sessionTok = tok
			break
		}
	}
	return wrcHTTPResp{
		status:     resp.StatusCode,
		location:   resp.Header.Get("Location"),
		hxRedirect: resp.Header.Get("HX-Redirect"),
		wwwAuth:    resp.Header.Get(lsHeaderWWWAuth),
		setCookies: setCookies,
		cookie:     sessionTok,
		body:       string(rawBody),
	}, nil
}

func wrcFormBody(username, password, returnTo string) string {
	var tb textbuf.Buffer
	tb.Str("username=").Str(url.QueryEscape(username)).
		Str("&password=").Str(url.QueryEscape(password))
	if returnTo != "" {
		tb.Str("&return_to=").Str(url.QueryEscape(returnTo))
	}
	return tb.String()
}

func wrcExpectLoginPage200(label string, resp wrcHTTPResp, wantReturnTo string) error {
	if resp.status != http.StatusOK {
		return fmt.Errorf("%s status=%d, want 200", label, resp.status)
	}
	if resp.location != "" {
		return fmt.Errorf("%s location=%q, want empty", label, resp.location)
	}
	if len(resp.setCookies) != 0 {
		return fmt.Errorf("%s set-cookies=%d, want 0", label, len(resp.setCookies))
	}
	if !strings.Contains(resp.body, `<form method="POST" action="/login">`) {
		return fmt.Errorf("%s missing login form in body", label)
	}
	wantInput := `name="return_to" value="` + wantReturnTo + `"`
	if !strings.Contains(resp.body, wantInput) {
		return fmt.Errorf("%s missing %s in body", label, wantInput)
	}
	return nil
}

func wrcFixtureWebUnauthenticatedChallenge(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/web-unauthenticated-challenge <web-port>")
	}
	webPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, webPort, "Web"); err != nil {
		return err
	}

	client, closeIdle := lsNewHTTPSClient()
	defer closeIdle()

	if err := wrcCheckWebBrowserRedirectAndLoginPage(ctx, client, webPort); err != nil {
		return err
	}
	if err := wrcCheckWebBasicChallengeAndFormLogin(ctx, client, webPort); err != nil {
		return err
	}
	if err := wrcCheckWebHTMXRedirect(ctx, client, webPort); err != nil {
		return err
	}
	return nil
}

func wrcCheckWebBrowserRedirectAndLoginPage(ctx context.Context, client *http.Client, webPort string) error {
	// AC-23 / AC-26: unauthenticated GET /show/ redirects 303 to /login?return_to=%2Fshow%2F with no WWW-Authenticate.
	redir, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, "/show/"), nil, http.NoBody)
	if err != nil {
		return fmt.Errorf("GET /show/ without credentials: %w", err)
	}
	if redir.status != http.StatusSeeOther {
		return fmt.Errorf("GET /show/ unauthenticated status=%d, want 303", redir.status)
	}
	if redir.location != "/login?return_to=%2Fshow%2F" {
		return fmt.Errorf("GET /show/ unauthenticated location=%q, want /login?return_to=%%2Fshow%%2F", redir.location)
	}
	if redir.wwwAuth != "" {
		return fmt.Errorf("GET /show/ unauthenticated www-auth=%q, want empty", redir.wwwAuth)
	}

	// AC-26: follow Location with no credential -> 200 form, no Location, no Set-Cookie, preserves return_to.
	loginPage, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, redir.location), nil, http.NoBody)
	if err != nil {
		return fmt.Errorf("GET %s without credentials: %w", redir.location, err)
	}
	if err := wrcExpectLoginPage200("GET "+redir.location, loginPage, "/show/"); err != nil {
		return err
	}
	if strings.Contains(loginPage.body, wrcNoticeFailed) {
		return fmt.Errorf("GET %s unexpectedly rendered failed-login notice", redir.location)
	}

	// AC-26: direct GET /login with no credential answers 200 with return_to="/".
	direct, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, lsWebLoginPath), nil, http.NoBody)
	if err != nil {
		return fmt.Errorf("direct GET /login: %w", err)
	}
	if err := wrcExpectLoginPage200("direct GET /login", direct, "/"); err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "OK: unauthenticated web request redirected to GET /login in two hops with no loop")
	return nil
}

func wrcCheckWebBasicChallengeAndFormLogin(ctx context.Context, client *http.Client, webPort string) error {
	// AC-23: wrong Basic Auth answers 401 with WWW-Authenticate: Basic realm="ze web".
	wrongBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte(lsUserAdmin+":"+lsWrongPassword))
	basicResp, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, "/show/"), map[string]string{
		lsHeaderAuth: wrongBasic,
	}, http.NoBody)
	if err != nil {
		return fmt.Errorf("GET /show/ wrong Basic Auth: %w", err)
	}
	if basicResp.status != http.StatusUnauthorized {
		return fmt.Errorf("wrong Basic Auth status=%d, want 401", basicResp.status)
	}
	if basicResp.wwwAuth != wrcWebChallenge {
		return fmt.Errorf("wrong Basic Auth www-auth=%q, want %q", basicResp.wwwAuth, wrcWebChallenge)
	}
	fmt.Fprintln(os.Stderr, "OK: wrong Basic Auth answered 401 with WWW-Authenticate Basic challenge")

	// AC-23: refused POST /login redirects 303 to /login?return_to=%2Fshow%2F&failed=1 with no cookie.
	formHdr := map[string]string{lsHeaderCT: "application/x-www-form-urlencoded"}
	badPost, err := wrcDo(ctx, client, http.MethodPost, lsWebURL(webPort, lsWebLoginPath), formHdr,
		strings.NewReader(wrcFormBody(lsUserAdmin, lsWrongPassword, "/show/")))
	if err != nil {
		return fmt.Errorf("POST /login wrong password: %w", err)
	}
	if badPost.status != http.StatusSeeOther {
		return fmt.Errorf("refused POST /login status=%d, want 303", badPost.status)
	}
	if badPost.location != "/login?return_to=%2Fshow%2F&failed=1" {
		return fmt.Errorf("refused POST /login location=%q, want /login?return_to=%%2Fshow%%2F&failed=1", badPost.location)
	}
	if badPost.cookie != "" {
		return errors.New("refused POST /login unexpectedly set ze-session cookie")
	}

	// Follow failed=1 redirect and verify fixed notice is shown.
	failedPage, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, badPost.location), nil, http.NoBody)
	if err != nil {
		return fmt.Errorf("GET %s: %w", badPost.location, err)
	}
	if err := wrcExpectLoginPage200("GET "+badPost.location, failedPage, "/show/"); err != nil {
		return err
	}
	if !strings.Contains(failedPage.body, wrcNoticeFailed) {
		return fmt.Errorf("GET %s missing fixed failure notice in body", badPost.location)
	}

	// AC-26: valid POST /login with return_to=/show/ sets ze-session and redirects to /show/.
	goodPost, err := wrcDo(ctx, client, http.MethodPost, lsWebURL(webPort, lsWebLoginPath), formHdr,
		strings.NewReader(wrcFormBody(lsUserAdmin, lsTestPassword, "/show/")))
	if err != nil {
		return fmt.Errorf("POST /login valid credentials: %w", err)
	}
	if goodPost.status != http.StatusSeeOther {
		return fmt.Errorf("valid POST /login status=%d, want 303", goodPost.status)
	}
	if goodPost.location != "/show/" {
		return fmt.Errorf("valid POST /login location=%q, want /show/", goodPost.location)
	}
	if goodPost.cookie == "" {
		return errors.New("valid POST /login did not issue ze-session cookie")
	}
	authed, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, goodPost.location), map[string]string{
		headerCookie: lsCookiePrefix + goodPost.cookie,
	}, http.NoBody)
	if err != nil {
		return fmt.Errorf("authenticated GET /show/: %w", err)
	}
	if authed.status != http.StatusOK {
		return fmt.Errorf("authenticated GET /show/ = %d, want 200", authed.status)
	}
	fmt.Fprintln(os.Stderr, "OK: refused form login redirected with failed=1 and valid login landed on return_to")
	return nil
}

func wrcCheckWebHTMXRedirect(ctx context.Context, client *http.Client, webPort string) error {
	// AC-26: HTMX fragment request with HX-Current-URL returns 200 + HX-Redirect using HX-Current-URL path, never fragment URL.
	currentURL := lsWebURL(webPort, "/show/environment/")
	hxResp, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, "/fragment/detail?path=environment"), map[string]string{
		headerHXRequest:  valueTrue,
		"HX-Current-URL": currentURL,
	}, http.NoBody)
	if err != nil {
		return fmt.Errorf("HTMX GET /fragment/detail without credentials: %w", err)
	}
	wantRedirect := "/login?return_to=%2Fshow%2Fenvironment%2F"
	if hxResp.status != http.StatusOK {
		return fmt.Errorf("HTMX unauthenticated status=%d, want 200", hxResp.status)
	}
	if hxResp.hxRedirect != wantRedirect {
		return fmt.Errorf("HTMX unauthenticated HX-Redirect=%q, want %q", hxResp.hxRedirect, wantRedirect)
	}
	if hxResp.location != "" {
		return fmt.Errorf("HTMX unauthenticated location=%q, want empty", hxResp.location)
	}
	if hxResp.wwwAuth != "" {
		return fmt.Errorf("HTMX unauthenticated www-auth=%q, want empty", hxResp.wwwAuth)
	}

	// Follow HX-Redirect -> form preserves return_to=/show/environment/.
	formPage, err := wrcDo(ctx, client, http.MethodGet, lsWebURL(webPort, hxResp.hxRedirect), nil, http.NoBody)
	if err != nil {
		return fmt.Errorf("GET %s: %w", hxResp.hxRedirect, err)
	}
	if err := wrcExpectLoginPage200("GET "+hxResp.hxRedirect, formPage, "/show/environment/"); err != nil {
		return err
	}

	// Valid POST /login with that return_to lands on /show/environment/, not /fragment/detail.
	loginPost, err := wrcDo(ctx, client, http.MethodPost, lsWebURL(webPort, lsWebLoginPath), map[string]string{
		lsHeaderCT: "application/x-www-form-urlencoded",
	}, strings.NewReader(wrcFormBody(lsUserAdmin, lsTestPassword, "/show/environment/")))
	if err != nil {
		return fmt.Errorf("POST /login after HTMX redirect: %w", err)
	}
	if loginPost.status != http.StatusSeeOther {
		return fmt.Errorf("POST /login after HTMX redirect status=%d, want 303", loginPost.status)
	}
	if loginPost.location != "/show/environment/" {
		return fmt.Errorf("POST /login after HTMX redirect location=%q, want /show/environment/", loginPost.location)
	}
	if loginPost.cookie == "" {
		return errors.New("POST /login after HTMX redirect did not issue ze-session cookie")
	}
	fmt.Fprintln(os.Stderr, "OK: HTMX fragment request answered 200 HX-Redirect from HX-Current-URL and login landed on page")
	return nil
}

func wrcFixtureRESTUnauthorizedChallenge(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/rest-unauthorized-challenge <rest-port>")
	}
	restPort, err := lsRequirePort(args[0])
	if err != nil {
		return err
	}
	if err := lsWaitTCPReady(ctx, restPort, serviceREST); err != nil {
		return err
	}

	payload, err := json.Marshal(map[string]string{fieldCommand: lsCmdShowVersion})
	if err != nil {
		return err
	}
	target := lsRESTURL(restPort, lsRESTExecutePath)
	client := &http.Client{Timeout: 5 * time.Second}

	// AC-24: missing and wrong Authorization headers both get 401 + Bearer realm="ze api" + JSON error body.
	for _, tc := range []struct {
		label string
		auth  string
	}{
		{"missing credential", ""},
		{"wrong credential", lsBearerPrefix + lsUserAdmin + ":" + lsWrongPassword},
	} {
		hdrs := map[string]string{lsHeaderCT: mediaTypeJSON}
		if tc.auth != "" {
			hdrs[lsHeaderAuth] = tc.auth
		}
		resp, err := wrcDo(ctx, client, http.MethodPost, target, hdrs, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("REST execute (%s): %w", tc.label, err)
		}
		if resp.status != http.StatusUnauthorized {
			return fmt.Errorf("REST execute (%s) status=%d, want 401", tc.label, resp.status)
		}
		if resp.wwwAuth != wrcRESTChallenge {
			return fmt.Errorf("REST execute (%s) www-auth=%q, want %q", tc.label, resp.wwwAuth, wrcRESTChallenge)
		}
		var parsed struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if err := json.Unmarshal([]byte(resp.body), &parsed); err != nil {
			return fmt.Errorf("REST execute (%s) body not valid JSON: %w (body=%q)", tc.label, err, resp.body)
		}
		if parsed.Status != statusError {
			return fmt.Errorf("REST execute (%s) body status=%q, want error", tc.label, parsed.Status)
		}
		if parsed.Error != "unauthorized" {
			return fmt.Errorf("REST execute (%s) body error=%q, want unauthorized", tc.label, parsed.Error)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: REST 401 refusals carried WWW-Authenticate Bearer realm=\"ze api\" and JSON error body")

	// AC-24: valid credential still succeeds with 200.
	okResp, err := wrcDo(ctx, client, http.MethodPost, target, map[string]string{
		lsHeaderCT:   mediaTypeJSON,
		lsHeaderAuth: lsBearerPrefix + lsUserAdmin + ":" + lsTestPassword,
	}, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("REST execute (valid credential): %w", err)
	}
	if okResp.status != http.StatusOK {
		return fmt.Errorf("REST execute (valid credential) = %d, want 200 (body=%q)", okResp.status, okResp.body)
	}
	fmt.Fprintln(os.Stderr, "OK: REST accepted valid Bearer credential with 200")
	return nil
}
