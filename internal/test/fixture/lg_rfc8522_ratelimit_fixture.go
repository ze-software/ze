// Design: docs/guide/looking-glass.md -- RFC 8522 request-rate limit returns HTTP 400
// Related: register_lg_rfc8522_ratelimit.go -- registers plugin/lg-rfc8522-rate-limit-status
// Related: lg_pki_fixture.go -- shared PKI chain and looking-glass daemon startup helpers

// This driver answers one question on a running Ze daemon: when a client
// exceeds the default per-IP request rate (60/min) on the RFC 8522 Looking
// Glass API over TLS, does the live daemon answer the first 60 requests with
// HTTP 200 JSend success and the 61st with HTTP 400 JSend error? A unit test
// configures LGConfig.RFC8522RateLimitPerMin directly in memory; only a live
// daemon exercises hub wiring, TLS serving, and the default limiter budget
// end to end.

package fixture

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// lgRFC8522DefaultRateLimit matches defaultRFC8522RateLimitPerMin in
	// internal/component/lg/handler_rfc8522.go.
	lgRFC8522DefaultRateLimit = 60

	// lgRFC8522RoutersPath is the organizational endpoint queried to exercise
	// the request-rate limiter without dispatching backend router commands.
	lgRFC8522RoutersPath = "/.well-known/looking-glass/v1/routers"

	// lgRFC8522JSONContentType is the media type RFC 8522 requires on every response.
	lgRFC8522JSONContentType = "application/json"

	// lgRFC8522MaxBodyBytes caps one response body read.
	lgRFC8522MaxBodyBytes = 64 << 10
)

// lgRFC8522RateLimitStatus is `plugin/lg-rfc8522-rate-limit-status` (AC-25).
func lgRFC8522RateLimitStatus(ctx context.Context, _ []string) error {
	root, err := os.MkdirTemp("", "ze-lg-rfc8522-ratelimit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root) //nolint:errcheck // fixture cleanup

	const leafCN = "ze looking glass rfc8522 rate limit leaf"
	chain, err := newLGPKIChain(false, leafCN)
	if err != nil {
		return err
	}
	port, err := availablePort09()
	if err != nil {
		return err
	}

	config := lgPKIConfig(chain, []string{"lg-rfc8522"}, "lg-rfc8522", "", port)
	daemon, err := startLGPKIDaemon(ctx, filepath.Join(root, fileHubConf), config, port)
	if err != nil {
		return err
	}
	defer daemon.stop()

	transport := &http.Transport{
		Proxy: nil,
		TLSClientConfig: &tls.Config{
			RootCAs:    chain.RootPool,
			ServerName: lgPKIServerName,
			MinVersion: tls.VersionTLS12,
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var urlBuf textbuf.Buffer
	endpoint := urlBuf.Str("https://127.0.0.1:").Int(int64(port)).Str(lgRFC8522RoutersPath).String()

	for i := range lgRFC8522DefaultRateLimit {
		status, contentType, body, reqErr := lgRFC8522Get(ctx, client, endpoint)
		if reqErr != nil {
			return fmt.Errorf("request %d/%d: %w\n%s", i+1, lgRFC8522DefaultRateLimit, reqErr, daemon.output.String())
		}
		if status != http.StatusOK {
			return fmt.Errorf("request %d/%d status = %d, want 200 (body=%v)", i+1, lgRFC8522DefaultRateLimit, status, body)
		}
		if contentType != lgRFC8522JSONContentType {
			return fmt.Errorf("request %d/%d Content-Type = %q, want %q", i+1, lgRFC8522DefaultRateLimit, contentType, lgRFC8522JSONContentType)
		}
		if body["status"] != "success" {
			return fmt.Errorf("request %d/%d JSend status = %v, want success (body=%v)", i+1, lgRFC8522DefaultRateLimit, body["status"], body)
		}
	}

	overStatus, overContentType, overBody, err := lgRFC8522Get(ctx, client, endpoint)
	if err != nil {
		return fmt.Errorf("rate-limited request: %w\n%s", err, daemon.output.String())
	}
	if overStatus != http.StatusBadRequest {
		return fmt.Errorf("61st request status = %d, want 400 (body=%v)", overStatus, overBody)
	}
	if overContentType != lgRFC8522JSONContentType {
		return fmt.Errorf("61st request Content-Type = %q, want %q", overContentType, lgRFC8522JSONContentType)
	}
	if overBody["status"] != statusError {
		return fmt.Errorf("61st request JSend status = %v, want error (body=%v)", overBody["status"], overBody)
	}
	msg, _ := overBody["message"].(string)
	if !strings.Contains(strings.ToLower(msg), "rate limit") {
		return fmt.Errorf("61st request JSend message = %q, want message naming rate limit", msg)
	}

	fmt.Fprintln(os.Stderr, "OK: RFC 8522 request-rate limit answered 200 within budget and 400 JSend error when exceeded")
	return nil
}

// lgRFC8522Get issues one HTTPS GET and returns its HTTP status, Content-Type,
// and decoded JSON object.
func lgRFC8522Get(ctx context.Context, client *http.Client, endpoint string) (int, string, map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return 0, "", nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // fixture response cleanup

	raw, err := io.ReadAll(io.LimitReader(resp.Body, lgRFC8522MaxBodyBytes))
	if err != nil {
		return resp.StatusCode, resp.Header.Get("Content-Type"), nil, fmt.Errorf("read response body: %w", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return resp.StatusCode, resp.Header.Get("Content-Type"), nil, fmt.Errorf("decode JSON body %q: %w", string(raw), err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), payload, nil
}
