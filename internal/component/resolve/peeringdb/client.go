// Design: docs/architecture/resolve.md -- PeeringDB client for prefix update
//
// Package peeringdb provides a client for querying PeeringDB-compatible APIs
// for per-ASN prefix counts. Used by the prefix update command to suggest
// prefix maximum values.
package peeringdb

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/cache"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultTimeout = 10 * time.Second
	cacheTTL       = time.Hour
)

// ErrEmptyURL is returned when NewPeeringDB is called with no base URL.
var ErrEmptyURL = errors.New("peeringdb: url is not set")

// ErrASNNotRegistered means PeeringDB answered and holds no network for the AS
// number. Every other lookup error means PeeringDB gave no usable answer, so a
// caller that acts on an absent registration MUST test for this one.
var ErrASNNotRegistered = errors.New("not found in PeeringDB")

// PrefixCounts holds per-family prefix counts returned by PeeringDB.
type PrefixCounts struct {
	IPv4 uint32
	IPv6 uint32
}

// Suspicious reports whether both counts are zero, which typically means
// the ASN has no data in PeeringDB rather than genuinely zero prefixes.
func (p PrefixCounts) Suspicious() bool {
	return p.IPv4 == 0 && p.IPv6 == 0
}

// apiResponse and netRecord use PeeringDB's snake_case field names
// (info_prefixes4, info_prefixes6). These are external API fields,
// not ze's own JSON format which uses kebab-case.

// PeeringDB queries a PeeringDB-compatible API for prefix counts.
// Results are cached for 1h to avoid redundant HTTP requests.
type PeeringDB struct {
	baseURL       string
	sourceMu      sync.RWMutex
	sourceAddress string
	http          *http.Client
	prefixCache   *cache.Cache[PrefixCounts]
	asSetCache    *cache.Cache[[]string]
}

// NewPeeringDB creates a PeeringDB client for the given base URL.
// An empty or non-HTTP(S) URL is refused because Ze contacts no PeeringDB
// server that was not explicitly named. For localhost (127.0.0.1) URLs, TLS
// certificate validation is skipped to support functional tests with fake
// servers.
func NewPeeringDB(baseURL string) (*PeeringDB, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return nil, opererr.Wrap(
			ErrEmptyURL,
			"system peeringdb: url is not set",
			"Ze contacts no PeeringDB server that the configuration does not name",
			"set system peeringdb url "+KnownURL,
		)
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("peeringdb: invalid url %q: %w", baseURL, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("peeringdb: url scheme must be http or https, got %q", scheme)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("peeringdb: url %q has no host", baseURL)
	}

	client := &PeeringDB{
		baseURL:     baseURL,
		prefixCache: cache.New[PrefixCounts](cacheTTL),
		asSetCache:  cache.New[[]string](cacheTTL),
	}

	transport := &http.Transport{DialContext: client.dialContext}
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = dt.Clone()
		transport.DialContext = client.dialContext
	}

	// Skip TLS verification for localhost only.
	host, _, _ := net.SplitHostPort(parsed.Host)
	if host == "" {
		host = parsed.Host
	}
	if host == "127.0.0.1" {
		// A new configuration, never the cloned one with one field changed:
		// the clone carries the certification path check of the default
		// transport (certpath.EnforceDefaultTransport), which refuses every
		// connection that has no verified chain.
		transport.TLSClientConfig = &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // localhost only, for testing with fake PeeringDB
		}
	}

	client.http = &http.Client{
		Timeout:   defaultTimeout,
		Transport: transport,
	}
	return client, nil
}

// SetSourceAddress sets the local IP address (or "auto") for outbound PeeringDB
// HTTP connections. Safe for concurrent use.
func (c *PeeringDB) SetSourceAddress(addr string) {
	c.sourceMu.Lock()
	c.sourceAddress = addr
	c.sourceMu.Unlock()
}

func (c *PeeringDB) dialContext(ctx context.Context, nw, addr string) (net.Conn, error) {
	c.sourceMu.RLock()
	rawSource := c.sourceAddress
	c.sourceMu.RUnlock()
	if strings.TrimSpace(rawSource) == "" {
		return nil, opererr.New(
			"system peeringdb: source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from",
			"set system peeringdb source-address auto",
		)
	}
	src, err := network.ParseSourceAddress(rawSource)
	if err != nil {
		return nil, fmt.Errorf("peeringdb: %w", err)
	}
	dialer := &network.RealDialer{Timeout: defaultTimeout}
	if err := dialer.SetSourceAddress(src); err != nil {
		return nil, fmt.Errorf("peeringdb: %w", err)
	}
	return dialer.DialContext(ctx, nw, addr)
}

// ClearCache empties the client's cache, prefix counts and AS-SET names alike,
// and returns the number of entries it removed. The next lookup of each ASN
// queries PeeringDB again. Safe for concurrent use.
func (c *PeeringDB) ClearCache() int {
	return c.prefixCache.Clear() + c.asSetCache.Clear()
}

// ClearCachedASN removes the cached prefix counts and AS-SET names of asn, and
// returns how many entries it removed: 0, 1 or 2. Safe for concurrent use.
func (c *PeeringDB) ClearCachedASN(asn uint32) int {
	removed := 0
	if c.prefixCache.Delete(prefixCacheKey(asn)) {
		removed++
	}
	if c.asSetCache.Delete(asSetCacheKey(asn)) {
		removed++
	}
	return removed
}

// prefixCacheKey is the key LookupASN caches the prefix counts of asn under.
func prefixCacheKey(asn uint32) string {
	return "prefix:" + textbuf.StringUint32(asn)
}

// asSetCacheKey is the key LookupASSet caches the AS-SET names of asn under.
func asSetCacheKey(asn uint32) string {
	return "asset:" + textbuf.StringUint32(asn)
}

// LookupASN queries PeeringDB for prefix counts of the given ASN.
// Results are cached for 1h keyed by ASN.
// Returns an error if the ASN is not found in PeeringDB.
func (c *PeeringDB) LookupASN(ctx context.Context, asn uint32) (PrefixCounts, error) {
	key := prefixCacheKey(asn)
	if cached, ok := c.prefixCache.Get(key); ok {
		return cached, nil
	}

	fields, err := c.fetchNetFields(ctx, asn)
	if err != nil {
		return PrefixCounts{}, err
	}

	result := PrefixCounts{
		IPv4: jsonUint32(fields, "info_prefixes4"),
		IPv6: jsonUint32(fields, "info_prefixes6"),
	}

	c.prefixCache.Set(key, result)

	return result, nil
}

// LookupASSet queries PeeringDB for the IRR AS-SET(s) registered by the given ASN.
// Returns a slice of AS-SET names (e.g., ["AS-EXAMPLE", "RIPE::AS-EXAMPLE"]).
// Results are cached for 1h keyed by ASN.
// Returns an empty slice (not error) if the ASN exists but has no AS-SET registered.
// Returns ErrASNNotRegistered if PeeringDB holds no network for the ASN.
func (c *PeeringDB) LookupASSet(ctx context.Context, asn uint32) ([]string, error) {
	key := asSetCacheKey(asn)
	if cached, ok := c.asSetCache.Get(key); ok {
		return cached, nil
	}

	fields, err := c.fetchNetFields(ctx, asn)
	if err != nil {
		return nil, err
	}

	raw, ok := fields["irr_as_set"].(string)
	if !ok || raw == "" {
		c.asSetCache.Set(key, nil)
		return nil, nil
	}

	result := parseASSetField(raw)

	c.asSetCache.Set(key, result)

	return result, nil
}

// parseASSetField splits PeeringDB's irr_as_set field into individual AS-SET names.
// The field may contain multiple AS-SETs separated by spaces, commas, or newlines.
// Source prefixes like "RIPE::" or "RADB::" are preserved because they tell the
// IRR client which database to query (e.g., whois.ripe.net for RIPE::AS-FOO).
// Names containing control characters or invalid characters are filtered out to prevent
// whois command injection when these names are later passed to IRR queries.
// Validation uses irr.ValidateASSetName to keep the character set in one place.
func parseASSetField(raw string) []string {
	// PeeringDB uses spaces as the primary separator, but some entries use
	// commas or newlines. Normalize to spaces, then split.
	raw = strings.NewReplacer(",", " ", "\n", " ", "\r", " ").Replace(raw)

	fields := strings.Fields(raw)
	valid := make([]string, 0, len(fields))
	for _, name := range fields {
		if irr.ValidateASSetName(name) == nil {
			valid = append(valid, name)
		}
	}
	return valid
}

// fetchNetFields queries the PeeringDB net endpoint for the given ASN
// and returns the first record's fields as a generic map.
//
// PeeringDB answers an ASN it does not hold with status 404 and an empty data
// list, and a compatible server may answer 200 with the same list: both are
// ErrASNNotRegistered. A 404 without that list is a wrong URL or a proxy, and
// says nothing about the ASN.
func (c *PeeringDB) fetchNetFields(ctx context.Context, asn uint32) (map[string]any, error) {
	reqURL := c.baseURL + "/api/net?asn=" + textbuf.StringUint32(asn)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("peeringdb: create request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("peeringdb: query ASN %d: %w", asn, err)
	}
	defer func() { _ = resp.Body.Close() }()

	notFound := resp.StatusCode == http.StatusNotFound
	if resp.StatusCode != http.StatusOK && !notFound {
		return nil, fmt.Errorf("peeringdb: ASN %d: HTTP %d", asn, resp.StatusCode)
	}

	var raw struct {
		Data []json.RawMessage `json:"data"`
	}
	limited := io.LimitReader(resp.Body, maxResponseSize)
	if err := json.NewDecoder(limited).Decode(&raw); err != nil {
		return nil, fmt.Errorf("peeringdb: ASN %d: HTTP %d: decode: %w", asn, resp.StatusCode, err)
	}

	if raw.Data == nil {
		return nil, fmt.Errorf("peeringdb: ASN %d: HTTP %d: the answer holds no data list", asn, resp.StatusCode)
	}
	if len(raw.Data) == 0 {
		return nil, fmt.Errorf("peeringdb: ASN %d: %w", asn, ErrASNNotRegistered)
	}
	if notFound {
		return nil, fmt.Errorf("peeringdb: ASN %d: HTTP %d with a record", asn, resp.StatusCode)
	}

	var fields map[string]any
	if err := json.Unmarshal(raw.Data[0], &fields); err != nil {
		return nil, fmt.Errorf("peeringdb: ASN %d: decode record: %w", asn, err)
	}

	return fields, nil
}

// maxResponseSize limits PeeringDB response bodies to 1 MB.
const maxResponseSize = 1 << 20

// jsonUint32 extracts a uint32 from a JSON map field. Returns 0 if missing or not a number.
func jsonUint32(m map[string]any, key string) uint32 {
	v, ok := m[key]
	if !ok {
		return 0
	}
	f, ok := v.(float64)
	if !ok {
		return 0
	}
	if f < 0 {
		return 0
	}
	return uint32(f)
}

// ApplyMargin returns count increased by the given percentage margin.
// For example, ApplyMargin(1000, 10) returns 1100.
// Uses uint64 intermediate to avoid overflow for large prefix counts.
// Result capped at math.MaxUint32.
func ApplyMargin(count uint32, margin uint8) uint32 {
	result := uint64(count) + uint64(count)*uint64(margin)/100
	if result > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(result)
}
