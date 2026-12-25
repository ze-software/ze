// Design: docs/architecture/address-group-owner.md -- hardened HTTP/HTTPS fetcher with resolve:dns DialContext
// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: parse_list.go -- parses complete 200 OK bodies
// Related: owner.go -- invokes fetchURL on the schedule worker

package addressgroup

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/resolve/dns"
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
	errNoResolvedAddress   = errors.New("address-group: hub DNS resolver returned no usable IP address")
	errUnconditionalNotMod = errors.New("address-group: server returned 304 Not Modified to an unconditional GET")
)

// resolveFunc queries Ze's hub DNS resolver over RPC (resolve:dns). It is
// shared by both the dns member source and the URL fetcher's custom DialContext
// so Ze never reads /etc/resolv.conf.
type resolveFunc func(ctx context.Context, name string, qtype uint16) (records []string, ttl uint32, status string, err error)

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
	resolve   resolveFunc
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

// newURLFetcher builds a urlFetcher whose HTTP transport disables environment
// proxies, disables automatic transparent decompression, refuses redirects,
// enforces separate dial/TLS/header timeouts inside the 30s request context,
// and resolves non-IP URL hostnames strictly through resolve (never
// net.DefaultResolver or /etc/resolv.conf).
func newURLFetcher(resolve resolveFunc, tlsConfig *tls.Config) *urlFetcher {
	f := &urlFetcher{
		resolve:   resolve,
		tlsConfig: tlsConfig,
		bySource:  make(map[network.SourceAddress]*http.Client),
	}
	f.transport = &http.Transport{
		// Never read HTTP_PROXY/HTTPS_PROXY environment variables so an
		// environment variable cannot redirect or downgrade list fetches.
		Proxy: nil,
		// Disable transparent gzip decompression so a compressed response
		// cannot expand past the 64 MiB cap as a decompression bomb.
		DisableCompression:    true,
		TLSHandshakeTimeout:   fetchTLSHandshakeTimeout,
		ResponseHeaderTimeout: fetchResponseHeaderTimeout,
		TLSClientConfig:       tlsConfig,
		DialContext:           f.dialContext,
	}
	f.client = &http.Client{
		Transport: f.transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errRedirectRefused
		},
	}
	return f
}

// clientForSource returns an HTTP client whose DialContext binds src via
// network.RealDialer.SetSourceAddress. Each concrete source owns its own
// Transport so pooled keep-alive connections never cross source addresses.
func (f *urlFetcher) clientForSource(src network.SourceAddress) (*http.Client, error) {
	var check network.RealDialer
	if err := check.SetSourceAddress(src); err != nil {
		return nil, err
	}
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
		tlsCfg = f.transport.TLSClientConfig.Clone()
	} else if f.tlsConfig != nil {
		tlsCfg = f.tlsConfig.Clone()
	}
	tr := &http.Transport{
		Proxy:                 nil,
		DisableCompression:    true,
		TLSHandshakeTimeout:   fetchTLSHandshakeTimeout,
		ResponseHeaderTimeout: fetchResponseHeaderTimeout,
		TLSClientConfig:       tlsCfg,
		DialContext: func(ctx context.Context, nw, addr string) (net.Conn, error) {
			return f.dialContextWithSource(ctx, nw, addr, src)
		},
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

// dialContext dials IP literals directly and resolves non-IP hostnames
// exclusively through f.resolve (resolve:dns), preserving the original URL
// hostname for HTTP Host and TLS ServerName verification. Used when
// source-address is auto.
func (f *urlFetcher) dialContext(ctx context.Context, nw, addr string) (net.Conn, error) {
	return f.dialContextWithSource(ctx, nw, addr, network.SourceAddressAuto())
}

// dialContextWithSource binds src through network.RealDialer, checks IP literal
// targets against src's family, and resolves non-IP hostnames exclusively
// through f.resolve (resolve:dns), dialing only addresses matching src's family.
func (f *urlFetcher) dialContextWithSource(ctx context.Context, nw, addr string, src network.SourceAddress) (net.Conn, error) {
	dialer := &network.RealDialer{Timeout: fetchDialTimeout}
	if err := dialer.SetSourceAddress(src); err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
		if famErr := network.CheckSourceFamily(src, parsed.Unmap().String()); famErr != nil {
			return nil, famErr
		}
		return dialer.DialContext(ctx, nw, addr)
	}
	ips, resolveErr := f.resolveHostForSource(ctx, host, src)
	if resolveErr != nil {
		return nil, resolveErr
	}
	var lastErr error
	for _, ip := range ips {
		conn, dialErr := dialer.DialContext(ctx, nw, net.JoinHostPort(ip, port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errNoResolvedAddress
}

// resolveHostForSource queries A and/or AAAA through f.resolve (resolve:dns)
// matching src's address family. It never falls back to net.DefaultResolver or
// /etc/resolv.conf.
func (f *urlFetcher) resolveHostForSource(ctx context.Context, host string, src network.SourceAddress) ([]string, error) {
	if f.resolve == nil {
		return nil, errors.New("address-group: DNS resolver is not wired")
	}
	qtypes := []uint16{mdns.TypeA, mdns.TypeAAAA}
	if src.IsAddr() {
		if src.Addr().Is4() {
			qtypes = []uint16{mdns.TypeA}
		} else {
			qtypes = []uint16{mdns.TypeAAAA}
		}
	}
	var ips []string
	seen := make(map[string]struct{})
	var firstErr error
	for _, qtype := range qtypes {
		records, _, statusText, err := f.resolve(ctx, host, qtype)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		status := dns.ParseStatus(statusText)
		if status != dns.StatusSuccess {
			continue
		}
		for _, rec := range records {
			parsed, parseErr := netip.ParseAddr(rec)
			if parseErr != nil {
				continue
			}
			if parsed.Zone() != "" {
				continue
			}
			unmapped := parsed.Unmap()
			if err := network.CheckSourceFamily(src, unmapped.String()); err != nil {
				continue
			}
			canonical := unmapped.String()
			if _, dup := seen[canonical]; dup {
				continue
			}
			seen[canonical] = struct{}{}
			ips = append(ips, canonical)
		}
	}
	if len(ips) > 0 {
		return ips, nil
	}
	if firstErr != nil {
		return nil, firstErr
	}
	var tb textbuf.Buffer
	tb.Str("address-group: DNS resolver returned no address for ").Str(host)
	return nil, errors.Join(errNoResolvedAddress, errors.New(tb.String()))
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
