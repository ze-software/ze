// Design: docs/architecture/ai-assistant.md -- reverse SSH AI relay
package sshclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Wire constants shared between the laptop SSH client relay and the router SSH
// session handshake. API keys and base URLs are never placed in SSH env
// requests; only these non-secret session hints cross to the router.
const (
	EnvAIForward            = "ZE_AI_FORWARD"
	EnvAIProvider           = "ZE_AI_PROVIDER"
	EnvAIModel              = "ZE_AI_MODEL"
	AIForwardEnabled        = "1"
	AIProviderOpenAICompat  = "openai-compatible"
	AIProviderAnthropic     = "anthropic"
	AIProviderOpenAI        = "openai"
	ChannelTypeAIForward    = "ze-ai-forward@ze-software.com"
	MaxAIConcurrentChannels = 4
	MaxAIModelBytes         = 128
)

const (
	aiStreamChunkBytes      = 32 * 1024
	aiMaxRedirects          = 10
	aiResponseHeaderTimeout = 60 * time.Second
	aiRefusalReasonPrefix   = "AI relay refused request: "
	aiAuthorizationHeader   = "Authorization"
	aiXAPIKeyHeader         = "X-Api-Key" //nolint:gosec // HTTP header name, not a credential.
	aiContentLengthHeader   = "Content-Length"
)

// IsSupportedAIProvider reports whether provider names a supported SSH AI
// forwarding backend.
func IsSupportedAIProvider(provider string) bool {
	switch provider {
	case AIProviderOpenAICompat, AIProviderAnthropic, AIProviderOpenAI:
		return true
	default:
		return false
	}
}

var (
	// errAICrossOriginRedirect marks an upstream redirect targeting a different
	// scheme, hostname, or effective port than the configured BaseURL.
	errAICrossOriginRedirect = errors.New("cross-origin redirect refused")

	// aiHopByHopHeaders are stripped on both inbound relay requests and
	// outbound relayed responses in addition to headers named by Connection.
	aiHopByHopHeaders = []string{
		"Connection",
		"Keep-Alive",
		"Proxy-Authenticate",
		"Te",
		"Trailers",
		"Transfer-Encoding",
		"Upgrade",
	}

	// aiStrippedRequestHeaders are unconditionally removed from router
	// requests before forwarding so router-supplied credentials never reach
	// the upstream LLM endpoint.
	aiStrippedRequestHeaders = []string{
		aiAuthorizationHeader,
		aiXAPIKeyHeader,
		"Proxy-Authorization",
		"Host",
	}
)

type aiCrossOriginRedirectError struct {
	target string
}

func (e *aiCrossOriginRedirectError) Error() string {
	return "cross-origin redirect to " + e.target + " refused"
}

func (e *aiCrossOriginRedirectError) Is(target error) bool {
	return target == errAICrossOriginRedirect
}

// AIForwardConfig holds a validated laptop AI forwarding profile.
//
// Provider, Model, and BaseURL must be validated before dialing. APIKeyEnv
// names an optional laptop environment variable holding the API key to inject
// into upstream requests (X-Api-Key for anthropic, Authorization: Bearer for
// openai and openai-compatible); it is never sent to the router.
type AIForwardConfig struct {
	Provider              string
	BaseURL               *url.URL
	Model                 string
	APIKeyEnv             string
	MaxConcurrentChannels int
	HTTPClient            *http.Client // Optional override for deterministic tests.
}

// RegisterAIRelay registers a reverse SSH channel handler for
// ChannelTypeAIForward on client and starts a long-lived worker draining
// server-initiated channel open requests until ctx is canceled or cleanup runs.
//
// Caller MUST call the returned cleanup function when the SSH session ends.
// Cleanup cancels all active upstream HTTP requests and waits for every relay
// goroutine to exit before returning.
func RegisterAIRelay(ctx context.Context, client *gossh.Client, cfg *AIForwardConfig) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return nil, errors.New("register AI relay: SSH client is nil")
	}
	if cfg == nil {
		return nil, errors.New("register AI relay: AI config is nil")
	}
	if cfg.BaseURL == nil {
		return nil, errors.New("register AI relay: base URL is nil")
	}
	if err := checkAIBaseURLSchemeAndHost(cfg.BaseURL); err != nil {
		return nil, err
	}

	limit := cfg.MaxConcurrentChannels
	if limit <= 0 {
		limit = MaxAIConcurrentChannels
	}

	channels := client.HandleChannelOpen(ChannelTypeAIForward)
	if channels == nil {
		return nil, fmt.Errorf("register AI relay channel handler %q: already registered", ChannelTypeAIForward)
	}

	baseURLCopy := *cfg.BaseURL
	httpClient := buildAIRelayHTTPClient(&baseURLCopy, cfg.HTTPClient)
	relayCfg := &AIForwardConfig{
		Provider:              cfg.Provider,
		BaseURL:               &baseURLCopy,
		Model:                 cfg.Model,
		APIKeyEnv:             cfg.APIKeyEnv,
		MaxConcurrentChannels: limit,
	}

	relayCtx, cancel := context.WithCancel(ctx)
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup

	wg.Add(1)
	go acceptAIChannels(relayCtx, channels, sem, &wg, relayCfg, httpClient)

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			cancel()
			wg.Wait()
		})
	}
	return cleanup, nil
}

// acceptAIChannels is the single long-lived worker per SSH session draining
// server-initiated AI relay channel opens. Excess channels above sem's
// capacity are rejected immediately with gossh.ResourceShortage.
func acceptAIChannels(
	relayCtx context.Context,
	channels <-chan gossh.NewChannel,
	sem chan struct{},
	wg *sync.WaitGroup,
	cfg *AIForwardConfig,
	httpClient *http.Client,
) {
	defer wg.Done()
	// This loop lives until the SSH connection closes channels or relayCtx ends.
	for {
		select {
		case <-relayCtx.Done():
			return
		case newChan, ok := <-channels:
			if !ok {
				return
			}
			select {
			case sem <- struct{}{}:
			default:
				newChan.Reject(gossh.ResourceShortage, "max concurrent AI relay channels reached") //nolint:errcheck // best-effort SSH reject
				continue
			}
			ch, reqs, err := newChan.Accept()
			if err != nil {
				<-sem
				continue
			}
			wg.Add(2)
			go discardAIChannelRequests(wg, reqs)
			go serveAIChannel(relayCtx, wg, sem, ch, cfg, httpClient)
		}
	}
}

// discardAIChannelRequests drains SSH channel requests until ch closes.
func discardAIChannelRequests(wg *sync.WaitGroup, reqs <-chan *gossh.Request) {
	defer wg.Done()
	gossh.DiscardRequests(reqs)
}

// serveAIChannel owns one accepted reverse AI channel, releases its semaphore
// slot, and closes the channel before signaling wg.
func serveAIChannel(
	relayCtx context.Context,
	wg *sync.WaitGroup,
	sem chan struct{},
	ch gossh.Channel,
	cfg *AIForwardConfig,
	httpClient *http.Client,
) {
	defer wg.Done()
	defer func() { <-sem }()
	defer ch.Close() //nolint:errcheck // owned channel cleanup
	handleAIChannel(relayCtx, ch, cfg, httpClient)
}

func checkAIBaseURLSchemeAndHost(u *url.URL) error {
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" {
		if scheme != "https" {
			return fmt.Errorf("register AI relay: unsupported base URL scheme %q (want http or https)", u.Scheme)
		}
	}
	if u.Hostname() == "" {
		return fmt.Errorf("register AI relay: base URL %q has no host", u.String())
	}
	return nil
}

// buildAIRelayHTTPClient clones caller-supplied transport/timeout settings
// without mutating the caller's client and always installs the same-origin
// redirect guard.
func buildAIRelayHTTPClient(baseURL *url.URL, override *http.Client) *http.Client {
	client := &http.Client{
		Transport: newAIRelayTransport(),
	}
	if override != nil {
		client.Transport = override.Transport
		if client.Transport == nil {
			client.Transport = newAIRelayTransport()
		}
		client.Timeout = override.Timeout
		client.Jar = override.Jar
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= aiMaxRedirects {
			return errors.New("stopped after too many redirects")
		}
		if !sameAIOrigin(baseURL, req.URL) {
			return &aiCrossOriginRedirectError{target: req.URL.String()}
		}
		// Preserve laptop-injected credentials across same-origin redirects.
		if auth := via[0].Header.Get(aiAuthorizationHeader); auth != "" {
			if req.Header.Get(aiAuthorizationHeader) == "" {
				req.Header.Set(aiAuthorizationHeader, auth) //nolint:gosec // sameAIOrigin(baseURL, req.URL) above verifies the redirect stays on the configured backend origin.
			}
		}
		if apiKey := via[0].Header.Get(aiXAPIKeyHeader); apiKey != "" {
			if req.Header.Get(aiXAPIKeyHeader) == "" {
				req.Header.Set(aiXAPIKeyHeader, apiKey) //nolint:gosec // sameAIOrigin(baseURL, req.URL) above verifies the redirect stays on the configured backend origin.
			}
		}
		return nil
	}
	return client
}

func newAIRelayTransport() http.RoundTripper {
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := def.Clone()
		cloned.ResponseHeaderTimeout = aiResponseHeaderTimeout
		return cloned
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		ResponseHeaderTimeout: aiResponseHeaderTimeout,
	}
}

func handleAIChannel(relayCtx context.Context, ch gossh.Channel, cfg *AIForwardConfig, httpClient *http.Client) {
	reqCtx, cancelReq := context.WithCancel(relayCtx)
	defer cancelReq()

	stopClose := context.AfterFunc(reqCtx, func() {
		ch.Close() //nolint:errcheck // unblock pending read/write on cancellation
	})
	defer stopClose()

	br := bufio.NewReader(ch)
	inReq, err := http.ReadRequest(br)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return
		}
		writeAIRefusal(ch, http.StatusBadRequest, aiRefusalReasonPrefix+"invalid HTTP request")
		return
	}
	defer inReq.Body.Close() //nolint:errcheck // inbound body cleanup

	targetURL, rejected, err := rewriteAIRelayURL(cfg.BaseURL, cfg.Provider, inReq)
	if err != nil {
		writeAIRefusal(ch, http.StatusBadRequest, aiRefusalReasonPrefix+"rejected path or URL "+rejected+": "+err.Error())
		return
	}

	outBody := io.ReadCloser(http.NoBody)
	outLen := int64(0)
	if inReq.Body != nil {
		if inReq.ContentLength != 0 {
			outBody = inReq.Body
			outLen = inReq.ContentLength
		}
	}

	outReq, err := http.NewRequestWithContext(reqCtx, inReq.Method, targetURL.String(), outBody)
	if err != nil {
		writeAIRefusal(ch, http.StatusBadRequest, aiRefusalReasonPrefix+"failed to construct upstream request")
		return
	}
	outReq.ContentLength = outLen
	outReq.Host = targetURL.Host
	copySanitizedAIHeaders(outReq.Header, inReq.Header)
	injectAIAPIKey(outReq.Header, cfg.Provider, cfg.APIKeyEnv)

	resp, err := httpClient.Do(outReq)
	if err != nil {
		if reqCtx.Err() != nil {
			return
		}
		if redirectErr, ok := errors.AsType[*aiCrossOriginRedirectError](err); ok {
			writeAIRefusal(ch, http.StatusForbidden, aiRefusalReasonPrefix+redirectErr.Error())
			return
		}
		writeAIRefusal(ch, http.StatusBadGateway, aiRefusalReasonPrefix+"upstream request failed: "+err.Error())
		return
	}
	defer resp.Body.Close() //nolint:errcheck // upstream body cleanup

	streamAIResponse(ch, inReq.Method, resp)
}

func rewriteAIRelayURL(baseURL *url.URL, provider string, req *http.Request) (*url.URL, string, error) {
	rejected := req.RequestURI
	if rejected == "" {
		rejected = req.URL.String()
	}
	if req.URL.Scheme != "" {
		return nil, rejected, errors.New("absolute URLs are not allowed")
	}
	if req.URL.Host != "" {
		return nil, rejected, errors.New("absolute URLs with host are not allowed")
	}
	if req.URL.Opaque != "" {
		return nil, rejected, errors.New("opaque URLs are not allowed")
	}
	if strings.Contains(req.RequestURI, "://") {
		return nil, rejected, errors.New("absolute URLs are not allowed")
	}
	reqPath := req.URL.Path
	if !strings.HasPrefix(reqPath, "/") {
		return nil, rejected, errors.New("request path must be relative and start with /")
	}
	if strings.HasPrefix(reqPath, "//") {
		return nil, rejected, errors.New("scheme-relative URLs are not allowed")
	}
	if strings.ContainsAny(reqPath, "\\\x00") {
		return nil, rejected, errors.New("invalid path character")
	}
	if hasParentTraversal(reqPath) {
		return nil, rejected, errors.New("path traversal (..) is not allowed")
	}
	if rawPath := req.URL.RawPath; rawPath != "" {
		if err := validateAIRawPath(rawPath); err != nil {
			return nil, rejected, err
		}
	}

	cleanedRel := path.Clean(reqPath)
	basePath := strings.TrimRight(baseURL.Path, "/")
	if shouldStripLeadingV1(basePath, provider, cleanedRel) {
		cleanedRel = strings.TrimPrefix(cleanedRel, "/v1")
	}
	joinedPath := basePath + cleanedRel
	if cleanedRel == "/" {
		if basePath == "" {
			joinedPath = "/"
		} else {
			joinedPath = basePath + "/"
		}
	}
	if basePath != "" {
		if joinedPath != basePath && !strings.HasPrefix(joinedPath, basePath+"/") {
			return nil, rejected, errors.New("resolved path escapes configured base URL")
		}
	}

	target := *baseURL
	target.Path = joinedPath
	target.RawPath = ""
	target.RawQuery = req.URL.RawQuery
	target.ForceQuery = req.URL.ForceQuery
	target.Fragment = ""

	if !sameAIOrigin(baseURL, &target) {
		return nil, rejected, errors.New("resolved target does not match configured base URL origin")
	}
	return &target, "", nil
}

func shouldStripLeadingV1(basePath, provider, cleanedRel string) bool {
	if !strings.HasPrefix(cleanedRel, "/v1/") {
		return false
	}
	switch provider {
	case AIProviderOpenAI, AIProviderOpenAICompat:
		// The router's OpenAI and openai-compatible providers always prepend a
		// synthetic /v1 (via relayOpenAIBaseURL). When the laptop profile
		// specifies a base-url path such as /v1, /openai/v1, or Google
		// Gemini's /v1beta/openai, strip that single synthetic /v1 so the
		// request path appends directly to the configured base path.
		return basePath != ""
	default:
		// Native anthropic-sdk-go requests carry /v1/messages themselves; only
		// deduplicate when the configured proxy base URL already ends in /v1.
		return strings.HasSuffix(basePath, "/v1")
	}
}

func validateAIRawPath(rawPath string) error {
	if strings.HasPrefix(rawPath, "//") {
		return errors.New("scheme-relative URLs are not allowed")
	}
	if strings.ContainsAny(rawPath, "\\\x00") {
		return errors.New("invalid path character")
	}
	lower := strings.ToLower(rawPath)
	if strings.Contains(lower, "%2f") {
		return errors.New("encoded slash in path is not allowed")
	}
	if strings.Contains(lower, "%5c") {
		return errors.New("encoded backslash in path is not allowed")
	}
	if hasParentTraversal(lower) {
		return errors.New("path traversal (..) is not allowed")
	}
	if strings.Contains(lower, "%2e%2e") {
		return errors.New("encoded path traversal is not allowed")
	}
	if strings.Contains(lower, ".%2e") {
		return errors.New("encoded path traversal is not allowed")
	}
	if strings.Contains(lower, "%2e.") {
		return errors.New("encoded path traversal is not allowed")
	}
	return nil
}

func hasParentTraversal(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func copySanitizedAIHeaders(dst, src http.Header) {
	skip := connectionHeaderNames(src)
	for key, vals := range src {
		canonical := http.CanonicalHeaderKey(key)
		if shouldStripAIRequestHeader(canonical, skip) {
			continue
		}
		for _, v := range vals {
			dst.Add(canonical, v)
		}
	}
}

func shouldStripAIRequestHeader(canonical string, connSkip map[string]struct{}) bool {
	if _, listed := connSkip[canonical]; listed {
		return true
	}
	if slices.Contains(aiStrippedRequestHeaders, canonical) {
		return true
	}
	return slices.Contains(aiHopByHopHeaders, canonical) || canonical == aiContentLengthHeader
}

func connectionHeaderNames(hdr http.Header) map[string]struct{} {
	skip := make(map[string]struct{})
	for _, raw := range hdr.Values("Connection") {
		for token := range strings.SplitSeq(raw, ",") {
			name := strings.TrimSpace(token)
			if name != "" {
				skip[http.CanonicalHeaderKey(name)] = struct{}{}
			}
		}
	}
	return skip
}

func injectAIAPIKey(hdr http.Header, provider, apiKeyEnv string) {
	if apiKeyEnv == "" {
		return
	}
	// api-key-env is an arbitrary user-named laptop environment variable
	// (such as OPENAI_API_KEY or ANTHROPIC_API_KEY) that cannot be
	// pre-registered in internal/core/env.
	token, ok := os.LookupEnv(apiKeyEnv)
	if !ok {
		return
	}
	if token == "" {
		return
	}
	switch provider {
	case AIProviderAnthropic:
		hdr.Set(aiXAPIKeyHeader, token)
	case AIProviderOpenAI, AIProviderOpenAICompat:
		hdr.Set(aiAuthorizationHeader, "Bearer "+token)
	default:
		// Never guess an auth header scheme for an unrecognized provider.
		return
	}
}

func sameAIOrigin(a, b *url.URL) bool {
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	if !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	return effectiveAIPort(a) == effectiveAIPort(b)
}

func effectiveAIPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	if strings.EqualFold(u.Scheme, "http") {
		return "80"
	}
	return ""
}

func streamAIResponse(ch gossh.Channel, reqMethod string, resp *http.Response) {
	defer ch.CloseWrite() //nolint:errcheck // signal EOF to SSH peer

	noBody := isBodylessResponse(reqMethod, resp.StatusCode)
	var head textbuf.Buffer
	head.Str("HTTP/1.1 ").Int(int64(resp.StatusCode)).Byte(' ')
	if text := http.StatusText(resp.StatusCode); text == "" {
		head.Str("Status")
	} else {
		head.Str(text)
	}
	head.Str("\r\n")

	skip := connectionHeaderNames(resp.Header)
	for key, vals := range resp.Header {
		canonical := http.CanonicalHeaderKey(key)
		if shouldStripAIResponseHeader(canonical, skip) {
			continue
		}
		for _, v := range vals {
			head.Str(canonical).Str(": ").Str(v).Str("\r\n")
		}
	}

	chunked := false
	switch {
	case noBody:
		// Bodyless responses omit Content-Length and Transfer-Encoding.
	case resp.ContentLength >= 0:
		head.Str("Content-Length: ").Int(resp.ContentLength).Str("\r\n")
	default:
		chunked = true
		head.Str("Transfer-Encoding: chunked\r\n")
	}
	head.Str("Connection: close\r\n\r\n")

	if _, err := ch.Write(head.Bytes()); err != nil {
		return
	}
	if noBody {
		return
	}

	copyAIResponseBody(ch, resp.Body, chunked)
}

func isBodylessResponse(reqMethod string, statusCode int) bool {
	if reqMethod == http.MethodHead {
		return true
	}
	if statusCode == http.StatusNoContent {
		return true
	}
	if statusCode == http.StatusNotModified {
		return true
	}
	return statusCode >= 100 && statusCode < 200
}

func copyAIResponseBody(ch gossh.Channel, body io.Reader, chunked bool) {
	buf := make([]byte, aiStreamChunkBytes)
	var chunkHead [32]byte
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			if err := writeAIResponseChunk(ch, buf[:n], chunked, chunkHead[:0]); err != nil {
				return
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) && chunked {
				ch.Write([]byte("0\r\n\r\n")) //nolint:errcheck // closing chunk after upstream EOF
			}
			return
		}
	}
}

func writeAIResponseChunk(w io.Writer, data []byte, chunked bool, scratch []byte) error {
	if !chunked {
		_, err := w.Write(data)
		return err
	}
	prefix := strconv.AppendInt(scratch, int64(len(data)), 16)
	prefix = append(prefix, '\r', '\n')
	if _, err := w.Write(prefix); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	_, err := w.Write([]byte("\r\n"))
	return err
}

func shouldStripAIResponseHeader(canonical string, connSkip map[string]struct{}) bool {
	if _, listed := connSkip[canonical]; listed {
		return true
	}
	return slices.Contains(aiHopByHopHeaders, canonical) || canonical == aiContentLengthHeader
}

func writeAIRefusal(w io.Writer, status int, message string) {
	bodyLen := int64(len(message) + 1)
	var tb textbuf.Buffer
	tb.Str("HTTP/1.1 ").Int(int64(status)).Byte(' ').Str(http.StatusText(status)).Str("\r\n")
	tb.Str("Content-Type: text/plain; charset=utf-8\r\n")
	tb.Str("Content-Length: ").Int(bodyLen).Str("\r\n")
	tb.Str("Connection: close\r\n\r\n")
	tb.Str(message).Byte('\n')
	w.Write(tb.Bytes()) //nolint:errcheck // best-effort refusal over closing SSH channel
}
