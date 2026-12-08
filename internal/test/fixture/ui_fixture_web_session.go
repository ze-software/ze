// Design: docs/architecture/web-interface.md -- Per-User Editor: what a browser session reaches
// Related: ui_fixture_web_recovery_session_survives_commit.go -- webRecoveryClient, the authenticated HTTP client
// Related: ui_fixture_web_window_timeout.go -- reads the /events stream these helpers open
// Related: ui_fixture_web_resume_after_restart.go -- stages and resumes browser intent
// Related: ui_fixture_web_recover_change_file.go -- recovers a planted change file

package fixture

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The form fields and paths the web session fixtures use, as the browser's
// own forms name them (component_graphical_actions.templ).
const (
	webSessionFieldAction  = "action"
	webSessionFieldPath    = "path"
	webSessionFieldSeconds = "seconds"
	webSessionActionPath   = "/config/action"
	webSessionShowPath     = "/show/"
	webSessionDiffPath     = "/config/diff"
	webSessionChangesPath  = "/config/changes"
	webSessionRunning      = "show config running"
)

// webSessionLogin logs user in through the real login form, retrying until the
// web listener answers, and answers the session cookie's value.
func webSessionLogin(client *webRecoveryClient, user string) (string, error) {
	token := client.waitForLogin(user, valueTestPassword)
	if token == nil {
		return "", fmt.Errorf("%s could not log in through the browser login form", user)
	}
	return *token, nil
}

// webSessionHeaders are the headers of an htmx request from token's session.
func webSessionHeaders(token string) map[string]string {
	return map[string]string{headerCookie: webDiscardCookiePrefix + token, headerHXRequest: valueTrue}
}

// webSessionSet saves one leaf through the inline field's own endpoint, as the
// browser's auto-save does, and refuses any answer but HTTP 200.
func webSessionSet(client *webRecoveryClient, token, path, leaf, value string) error {
	response := client.post("/config/set/"+path+"/", []webRecoveryField{
		{name: fieldLeaf, value: leaf}, {name: fieldValue, value: value},
	}, webSessionHeaders(token))
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("set %s %s %s: HTTP %s: %s", path, leaf, value, webRecoveryStatusText(response.status), response.body)
	}
	return nil
}

// webSessionAction posts one Configuration actions form at the root, as its
// button does, and answers the response. extra carries the form's own fields.
func webSessionAction(client *webRecoveryClient, token, action string, extra ...webRecoveryField) webRecoveryResponse {
	fields := append([]webRecoveryField{
		{name: webSessionFieldAction, value: action}, {name: webSessionFieldPath, value: ""},
	}, extra...)
	return client.post(webSessionActionPath, fields, webSessionHeaders(token))
}

// get is post's GET: one request from token's session, a full page (no htmx
// header), redirects not followed. A transport failure answers a nil status
// and the failure as the body, so the caller's refusal names it.
func (client *webRecoveryClient) get(path, token string) webRecoveryResponse {
	requestContext, cancel := context.WithTimeout(client.ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodGet, client.baseURL+path, http.NoBody)
	if err != nil {
		return webRecoveryResponse{body: err.Error()}
	}
	request.Header.Set(headerCookie, webDiscardCookiePrefix+token)
	httpClient, transport := webRecoveryHTTPClient()
	defer transport.CloseIdleConnections()
	response, err := httpClient.Do(request)
	if err != nil {
		return webRecoveryResponse{body: err.Error()}
	}
	defer response.Body.Close() //nolint:errcheck // the body is read below
	contents, err := io.ReadAll(response.Body)
	if err != nil {
		return webRecoveryResponse{body: err.Error()}
	}
	status := response.StatusCode
	return webRecoveryResponse{status: &status, header: response.Header, body: string(contents)}
}

// webSessionPageCount checks that the editable page's commit bar shows count
// pending changes, the count the operator reads without opening the review.
// It reads the bar as the browser does: the page renders its bar empty and
// refreshCommitBar (assets/cli.js) swaps in the answer of /config/changes on
// every page load, so the count is that route's answer once the page opened.
// No pending change shows an empty counter (pendingChangeLabel).
func webSessionPageCount(client *webRecoveryClient, token string, count int) error {
	response := client.get(webSessionShowPath, token)
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("open %s: HTTP %s: %s", webSessionShowPath, webRecoveryStatusText(response.status), response.body)
	}
	response = client.get(webSessionChangesPath, token)
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("open %s: HTTP %s: %s", webSessionChangesPath, webRecoveryStatusText(response.status), response.body)
	}
	var text textbuf.Buffer
	text.Str(`class="commit-count">`)
	if count > 0 {
		text.Int(int64(count)).Str(" pending change")
	}
	if count > 1 {
		text.Byte('s')
	}
	// String empties the buffer, so it is read once and the result kept.
	label := text.Byte('<').String()
	if !strings.Contains(response.body, label) {
		return fmt.Errorf("the commit bar of %s does not show %q: %s", webSessionShowPath, label, response.body)
	}
	return nil
}

// webSessionReviewHolds checks that token's review lists every one of values.
func webSessionReviewHolds(client *webRecoveryClient, token string, values ...string) error {
	response := client.get(webSessionDiffPath, token)
	if !webRecoveryStatusIs(response.status, http.StatusOK) {
		return fmt.Errorf("open %s: HTTP %s: %s", webSessionDiffPath, webRecoveryStatusText(response.status), response.body)
	}
	for _, value := range values {
		if !strings.Contains(response.body, value) {
			return fmt.Errorf("the review does not list %q: %s", value, response.body)
		}
	}
	return nil
}

// webSessionRunningIs polls `ze cli -c "show config running"` until every
// value of holds is in the daemon's running configuration and every value of
// lacks is not: the daemon's state, not what a page says about it.
func webSessionRunningIs(ctx context.Context, env, holds, lacks []string) error {
	for _, value := range holds {
		if err := sessionEditorPoll(ctx, env, webSessionRunning, value, true); err != nil {
			return fmt.Errorf("running configuration: %w", err)
		}
	}
	for _, value := range lacks {
		if err := sessionEditorPoll(ctx, env, webSessionRunning, value, false); err != nil {
			return fmt.Errorf("running configuration: %w", err)
		}
	}
	return nil
}

// webSessionStopDaemon stops the daemon with `ze signal stop`, as an operator
// does, so the .ci can start a second daemon on the store this one leaves.
func webSessionStopDaemon(ctx context.Context, env []string) error {
	if output, err := runCommandProcess04(ctx, env, nil, "signal", ownedRunnerStop); err != nil {
		return fmt.Errorf("ze signal stop: %w: %s", err, output)
	}
	return nil
}

// webEventStream is one authenticated /events stream: the live-update stream
// a page holds, whose config-change events the page swaps into its
// notification bar. One reader drains it into received, so the broker's
// bounded client buffer never drops an event while the fixture does other
// work.
//
// Lifecycle: openEvents starts the reader; Close MUST be called once, and
// returns after the reader has exited. Safe for concurrent use.
type webEventStream struct {
	mu       sync.Mutex
	received strings.Builder
	// ended is set, with readErr, once the reader stopped.
	ended   bool
	readErr error
	done    chan struct{}
	cancel  context.CancelFunc
	body    io.ReadCloser
	release func()
}

// webEventPollAttempts and webEventPollDelay bound one waitFor to a minute,
// inside the .ci's own timeout.
const (
	webEventPollAttempts = 240
	webEventPollDelay    = 250 * time.Millisecond
)

// openEvents opens token's /events stream and starts its reader. The caller
// MUST Close the result.
func (client *webRecoveryClient) openEvents(token string) (*webEventStream, error) {
	streamContext, cancel := context.WithCancel(client.ctx)
	request, err := http.NewRequestWithContext(streamContext, http.MethodGet, client.baseURL+"/events", http.NoBody)
	if err != nil {
		cancel()
		return nil, err
	}
	request.Header.Set(headerCookie, webDiscardCookiePrefix+token)
	request.Header.Set("Accept", "text/event-stream")
	httpClient, transport := webRecoveryHTTPClient()
	response, err := httpClient.Do(request)
	if err != nil {
		cancel()
		transport.CloseIdleConnections()
		return nil, fmt.Errorf("open /events: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body) //nolint:errcheck // the status is the refusal; the body only explains it
		_ = response.Body.Close()            //nolint:errcheck // fixture teardown of a refused stream
		cancel()
		transport.CloseIdleConnections()
		return nil, fmt.Errorf("open /events: HTTP %d: %s", response.StatusCode, body)
	}
	stream := &webEventStream{done: make(chan struct{}), cancel: cancel, body: response.Body, release: transport.CloseIdleConnections}
	go stream.read()
	return stream, nil
}

// read appends what the stream sends until it ends or Close cancels it.
func (stream *webEventStream) read() {
	defer close(stream.done)
	chunk := make([]byte, 4096)
	for {
		n, err := stream.body.Read(chunk)
		stream.mu.Lock()
		stream.received.Write(chunk[:n])
		if err != nil {
			stream.ended = true
			stream.readErr = err
		}
		stream.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// Close cancels the stream and waits for its reader. It MUST be called once.
func (stream *webEventStream) Close() {
	stream.cancel()
	_ = stream.body.Close() //nolint:errcheck // fixture teardown: the cancel already ended the stream
	<-stream.done
	stream.release()
}

// waitFor waits until the stream has carried needle and answers where it
// first appears. A stream that ended without it fails at once.
func (stream *webEventStream) waitFor(ctx context.Context, needle string) (int, error) {
	at := -1
	var ended bool
	var readErr error
	var seen string
	Poll(ctx, webEventPollAttempts, webEventPollDelay, func() bool {
		stream.mu.Lock()
		defer stream.mu.Unlock()
		seen = stream.received.String()
		at = strings.Index(seen, needle)
		ended, readErr = stream.ended, stream.readErr
		return at >= 0 || ended
	})
	if at >= 0 {
		return at, nil
	}
	if ended {
		return -1, fmt.Errorf("the /events stream ended before it carried %q: %w; it carried:\n%s", needle, readErr, seen)
	}
	return -1, fmt.Errorf("the /events stream never carried %q; it carried:\n%s", needle, seen)
}
