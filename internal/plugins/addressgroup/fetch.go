// Design: docs/architecture/address-group-owner.md -- hardened HTTP/HTTPS fetcher using shared network HTTP transport
// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: parse_list.go -- parses complete 200 OK bodies
// Related: owner.go -- invokes fetchURL on the schedule worker

package addressgroup

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/certpath"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// Request and transport sub-timeouts bounded inside one 30-second fetch budget.
	fetchRequestTimeout        = 30 * time.Second
	rirFetchTimeout            = 60 * time.Second
	fetchDialTimeout           = 10 * time.Second
	fetchTLSHandshakeTimeout   = 10 * time.Second
	fetchResponseHeaderTimeout = 10 * time.Second
)

// Refresh outcome labels reported in metrics, show output, and logs.
const (
	outcomeUpdated            = "updated"
	outcomeUnchanged          = "unchanged"
	outcomeRevalidateMismatch = "revalidate-mismatch"
	outcomeFailedTransport    = "failed-transport"
	outcomeFailedStatus       = "failed-status"
	outcomeFailedRedirect     = "failed-redirect"
	outcomeFailedTruncated    = "failed-truncated"
	outcomeFailedEncoding     = "failed-encoding"
	outcomeFailedEmpty        = "failed-empty"
	outcomeFailedOversize     = "failed-oversize"
	outcomeFailedChecksum     = "failed-checksum"
	outcomeFailedParse        = "failed-parse"
	outcomeFailedStore        = "failed-store"
	outcomeNXDomain           = "nxdomain"
	outcomePanic              = "panic"
)

var (
	errRedirectRefused     = errors.New("address-group: HTTP redirects are refused")
	errUnexpectedEncoding  = errors.New("address-group: unexpected Content-Encoding header")
	errBodyTruncated       = errors.New("address-group: response body reached the 64 MiB cap")
	errUnconditionalNotMod = errors.New("address-group: server returned 304 Not Modified to an unconditional GET")
)

// storedValidators carries the opaque HTTP validators from the currently stored
// pointer for the same source identity.
type storedValidators struct {
	hasDataset   bool
	etag         string
	lastModified string
}

// fetchResponse is the classified outcome of one URL fetch attempt (including
// the single unconditional retry after a 304 validator mismatch).
type fetchResponse struct {
	outcome            string
	notModified        bool
	revalidateMismatch bool
	etag               string
	lastModified       string
	body               []byte
	err                error
}

// urlFetcher performs hardened HTTP/HTTPS GETs for URL-sourced address groups.
// Safe for concurrent use once constructed.
type urlFetcher struct {
	tlsConfig *tls.Config
	transport *http.Transport
	client    *http.Client

	mu       sync.Mutex
	bySource map[network.SourceAddress]*http.Client
}

// listServerTLS is the TLS configuration of the production fetcher: the system
// roots, and the RFC 5280 path rules crypto/x509 leaves out.
func listServerTLS() *tls.Config {
	return certpath.Enforce(&tls.Config{MinVersion: tls.VersionTLS12})
}

// newFetchTransport builds one hardened HTTP transport bound to src through
// network.NewHTTPTransport so hostnames resolve exclusively via
// network.LookupHost and sockets bind src with fetchDialTimeout.
func newFetchTransport(src network.SourceAddress, tlsConfig *tls.Config) (*http.Transport, error) {
	tr, err := network.NewHTTPTransport(
		network.WithDialSource(src),
		network.WithDialTimeout(fetchDialTimeout),
	)
	if err != nil {
		return nil, err
	}
	// Never read HTTP_PROXY/HTTPS_PROXY environment variables so an
	// environment variable cannot redirect or downgrade list fetches.
	tr.Proxy = nil
	// Disable transparent gzip decompression so a compressed response
	// cannot expand past the 64 MiB cap as a decompression bomb.
	tr.DisableCompression = true
	tr.TLSHandshakeTimeout = fetchTLSHandshakeTimeout
	tr.ResponseHeaderTimeout = fetchResponseHeaderTimeout
	if tlsConfig != nil {
		tr.TLSClientConfig = tlsConfig.Clone()
	}
	return tr, nil
}

// newURLFetcher builds a urlFetcher whose HTTP transport disables environment
// proxies, disables automatic transparent decompression, refuses redirects,
// enforces separate dial/TLS/header timeouts inside the 30s request context,
// and resolves non-IP URL hostnames strictly through Ze's shared lookup
// (never net.DefaultResolver or /etc/resolv.conf).
func newURLFetcher(tlsConfig *tls.Config) *urlFetcher {
	tr, err := newFetchTransport(network.SourceAddressAuto(), tlsConfig)
	if err != nil {
		panic("BUG: address-group: build default HTTP transport: " + err.Error())
	}
	f := &urlFetcher{
		tlsConfig: tlsConfig,
		transport: tr,
		bySource:  make(map[network.SourceAddress]*http.Client),
	}
	f.client = &http.Client{
		Transport: f.transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errRedirectRefused
		},
	}
	return f
}

// clientForSource returns an HTTP client whose transport binds src via
// network.NewHTTPTransport. Each concrete source owns its own Transport so
// pooled keep-alive connections never cross source addresses.
func (f *urlFetcher) clientForSource(src network.SourceAddress) (*http.Client, error) {
	if src.IsAuto() {
		return f.client, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.bySource[src]; ok {
		return existing, nil
	}
	var tlsCfg *tls.Config
	if f.transport != nil && f.transport.TLSClientConfig != nil {
		tlsCfg = f.transport.TLSClientConfig
	} else if f.tlsConfig != nil {
		tlsCfg = f.tlsConfig
	}
	tr, err := newFetchTransport(src, tlsCfg)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errRedirectRefused
		},
	}
	f.bySource[src] = client
	return client, nil
}

// closeIdleConnections releases idle pooled HTTP connections on shutdown.
func (f *urlFetcher) closeIdleConnections() {
	if f == nil {
		return
	}
	if f.transport != nil {
		f.transport.CloseIdleConnections()
	}
	f.mu.Lock()
	clients := make([]*http.Client, 0, len(f.bySource))
	for _, c := range f.bySource {
		clients = append(clients, c)
	}
	f.mu.Unlock()
	for _, c := range clients {
		if tr, ok := c.Transport.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
}

// fetchURL is a convenience entry point calling f.fetch without conditional validators.
func fetchURL(ctx context.Context, f *urlFetcher, rawURL string, src network.SourceAddress) fetchResponse {
	return f.fetch(ctx, rawURL, src, storedValidators{})
}

// fetch downloads rawURL using conditional validators when vals.hasDataset is
// true, binding outbound sockets to src. On a 304 validator mismatch (RFC 9111
// Section 4.3.4), it records revalidateMismatch and performs one immediate
// unconditional GET without preconditions.
func (f *urlFetcher) fetch(ctx context.Context, rawURL string, src network.SourceAddress, vals storedValidators) fetchResponse {
	if err := validateURL(rawURL); err != nil {
		return fetchResponse{outcome: outcomeFailedTransport, err: err}
	}
	client, err := f.clientForSource(src)
	if err != nil {
		return fetchResponse{outcome: outcomeFailedTransport, err: err}
	}
	if err := network.CheckSourceFamily(src, urlTargetHost(rawURL)); err != nil {
		return fetchResponse{outcome: outcomeFailedTransport, err: err}
	}
	reqCtx, cancel := context.WithTimeout(ctx, fetchRequestTimeout)
	defer cancel()

	conditional := vals.hasDataset && (vals.etag != "" || vals.lastModified != "")
	resp := f.doOneGET(reqCtx, client, rawURL, vals, conditional)
	if !resp.revalidateMismatch {
		return resp
	}
	// RFC 9111 Section 4.3.4: a 304 whose validators do not identify the stored
	// response must not update stored headers or data; perform one immediate
	// unconditional GET without preconditions.
	retry := f.doOneGET(reqCtx, client, rawURL, storedValidators{}, false)
	retry.revalidateMismatch = true
	if errors.Is(retry.err, errUnconditionalNotMod) {
		retry.outcome = outcomeRevalidateMismatch
	}
	return retry
}

func (f *urlFetcher) doOneGET(ctx context.Context, client *http.Client, rawURL string, vals storedValidators, conditional bool) fetchResponse {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return fetchResponse{outcome: outcomeFailedTransport, err: err}
	}
	if conditional {
		// RFC 9110 Section 13.1.2 / RFC 9111 Section 4.3.1:
		// "A cache MUST send the relevant entity tags (using If-Match,
		// If-None-Match, or If-Range) if the entity-tag header field was
		// present in the stored response."
		if vals.etag != "" {
			req.Header.Set("If-None-Match", vals.etag)
		}
		// RFC 9111 Section 4.3.1:
		// "A cache SHOULD send the Last-Modified value (using
		// If-Modified-Since) if it was present in the stored response."
		if vals.lastModified != "" {
			req.Header.Set("If-Modified-Since", vals.lastModified)
		}
	}

	httpResp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errRedirectRefused) {
			return fetchResponse{outcome: outcomeFailedRedirect, err: errRedirectRefused}
		}
		return fetchResponse{outcome: outcomeFailedTransport, err: err}
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode == http.StatusNotModified {
		if !conditional {
			return fetchResponse{outcome: outcomeFailedStatus, err: errUnconditionalNotMod}
		}
		respETag := httpResp.Header.Get("ETag")
		respLastMod := httpResp.Header.Get("Last-Modified")
		if !notModifiedMatchesStored(vals.etag, vals.lastModified, respETag, respLastMod) {
			return fetchResponse{
				outcome:            outcomeRevalidateMismatch,
				revalidateMismatch: true,
			}
		}
		// RFC 9111 Section 4.3.4:
		// "For each stored response identified, the cache MUST update its
		// header fields with the header fields provided in the 304
		// (Not Modified) response."
		mergedETag := vals.etag
		if respETag != "" {
			mergedETag = respETag
		}
		mergedLastMod := vals.lastModified
		if respLastMod != "" {
			mergedLastMod = respLastMod
		}
		return fetchResponse{
			outcome:      outcomeUnchanged,
			notModified:  true,
			etag:         mergedETag,
			lastModified: mergedLastMod,
		}
	}

	if httpResp.StatusCode != http.StatusOK {
		var tb textbuf.Buffer
		tb.Str("address-group: HTTP status ").Int(int64(httpResp.StatusCode))
		return fetchResponse{outcome: outcomeFailedStatus, err: errors.New(tb.String())}
	}

	enc := strings.TrimSpace(httpResp.Header.Get("Content-Encoding"))
	if enc != "" && !strings.EqualFold(enc, "identity") {
		var tb textbuf.Buffer
		tb.Str("address-group: unsupported Content-Encoding ").Quoted(enc)
		return fetchResponse{
			outcome: outcomeFailedEncoding,
			err:     errors.Join(errUnexpectedEncoding, errors.New(tb.String())),
		}
	}

	capBytes := int64(maxBodyBytes)
	body, readErr := io.ReadAll(io.LimitReader(httpResp.Body, capBytes+1))
	if readErr != nil {
		return fetchResponse{outcome: outcomeFailedTransport, err: readErr}
	}
	if int64(len(body)) > capBytes {
		return fetchResponse{outcome: outcomeFailedTruncated, err: errBodyTruncated}
	}
	// Reject a truncated response when Content-Length was declared and does not match.
	if httpResp.ContentLength >= 0 && int64(len(body)) != httpResp.ContentLength {
		var tb textbuf.Buffer
		tb.Str("address-group: partial response body (read ").Int(int64(len(body)))
		tb.Str(" bytes, Content-Length ").Int(httpResp.ContentLength).Byte(')')
		return fetchResponse{outcome: outcomeFailedTransport, err: errors.New(tb.String())}
	}

	return fetchResponse{
		outcome:      outcomeUpdated,
		etag:         httpResp.Header.Get("ETag"),
		lastModified: httpResp.Header.Get("Last-Modified"),
		body:         body,
	}
}

// fetchBounded downloads one unconditional HTTP/HTTPS resource through f's
// hardened transport bound to src (hub-DNS DialContext, no env proxy, redirect
// refusal, identity encoding only, Content-Length check, and maxBytes read cap).
func (f *urlFetcher) fetchBounded(ctx context.Context, rawURL string, src network.SourceAddress, maxBytes int, timeout time.Duration) (body []byte, outcome string, err error) {
	client, err := f.clientForSource(src)
	if err != nil {
		return nil, outcomeFailedTransport, err
	}
	if err := network.CheckSourceFamily(src, urlTargetHost(rawURL)); err != nil {
		return nil, outcomeFailedTransport, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, outcomeFailedTransport, err
	}

	httpResp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errRedirectRefused) {
			return nil, outcomeFailedRedirect, errRedirectRefused
		}
		return nil, outcomeFailedTransport, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK {
		var tb textbuf.Buffer
		tb.Str("address-group: HTTP status ").Int(int64(httpResp.StatusCode))
		return nil, outcomeFailedStatus, errors.New(tb.String())
	}

	enc := strings.TrimSpace(httpResp.Header.Get("Content-Encoding"))
	if enc != "" && !strings.EqualFold(enc, "identity") {
		var tb textbuf.Buffer
		tb.Str("address-group: unsupported Content-Encoding ").Quoted(enc)
		return nil, outcomeFailedEncoding, errors.Join(errUnexpectedEncoding, errors.New(tb.String()))
	}

	capBytes := int64(maxBytes)
	data, readErr := io.ReadAll(io.LimitReader(httpResp.Body, capBytes+1))
	if readErr != nil {
		return nil, outcomeFailedTransport, readErr
	}
	if int64(len(data)) > capBytes {
		return nil, outcomeFailedTruncated, errBodyTruncated
	}
	if httpResp.ContentLength >= 0 && int64(len(data)) != httpResp.ContentLength {
		var tb textbuf.Buffer
		tb.Str("address-group: partial response body (read ").Int(int64(len(data)))
		tb.Str(" bytes, Content-Length ").Int(httpResp.ContentLength).Byte(')')
		return nil, outcomeFailedTransport, errors.New(tb.String())
	}
	return data, outcomeUpdated, nil
}

// notModifiedMatchesStored evaluates RFC 9111 Section 4.3.4 validator matching
// between a 304 Not Modified response and the single stored response for a group.
//
// Rules:
//   - If either the 304 or the stored response carries a strong ETag, both MUST
//     carry strong ETags that match byte-for-byte (RFC 9111 Section 4.3.4:
//     "If none of the initial set contains at least one of the same strong
//     validators as the 304 response, then the cache MUST NOT update any of
//     them").
//   - Otherwise, if the stored response has a weak ETag or Last-Modified, the
//     304 MUST carry a matching weak ETag (when present) or matching
//     Last-Modified; a validator-free 304 cannot identify a stored response
//     that carries a validator.
func notModifiedMatchesStored(storedETag, storedLastMod, respETag, respLastMod string) bool {
	storedStrong := isStrongETag(storedETag)
	respStrong := isStrongETag(respETag)
	if storedStrong {
		if !respStrong {
			return false
		}
		return storedETag == respETag
	}
	if respStrong {
		return false
	}
	if respETag != "" {
		if storedETag == "" {
			return false
		}
		return storedETag == respETag
	}
	if respLastMod != "" {
		if storedLastMod == "" {
			return false
		}
		return storedLastMod == respLastMod
	}
	// A validator-free 304 cannot identify a stored response that had a validator.
	if storedETag != "" {
		return false
	}
	if storedLastMod != "" {
		return false
	}
	return true
}

// isStrongETag reports whether tag is a syntactically strong entity-tag
// (quoted string not prefixed by W/).
func isStrongETag(tag string) bool {
	if len(tag) < 2 {
		return false
	}
	if strings.HasPrefix(tag, "W/") {
		return false
	}
	if tag[0] != '"' {
		return false
	}
	return tag[len(tag)-1] == '"'
}
