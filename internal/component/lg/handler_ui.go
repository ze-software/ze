// Design: docs/architecture/web-interface.md -- HTMX looking glass UI handlers
// Design: docs/architecture/api/commands.md -- show bgp peer rows the peer pages read
// Overview: server.go -- LG server and route registration
// Related: handler_api.go -- Birdwatcher REST API handlers

package lg

import (
	"cmp"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxSearchResults caps the number of routes returned by search queries.
const maxSearchResults = 1000

// maxFormBytes limits POST body size to prevent memory exhaustion.
const maxFormBytes = 4096

// handleUIPeers renders the peer dashboard page.
func (s *LGServer) handleUIPeers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	zeData, failure := s.askCtx(ctx, cmdBGPOverview)
	if failure != nil && failure.permissionDenied {
		http.Error(w, engineRefusal(failure).Error(), http.StatusForbidden)
		return
	}

	// The BMP plugin is optional, and a daemon that runs none refuses
	// `show bmp | peers` as an unknown command. The page then shows no BMP
	// section rather than a banner over the BGP table it exists to show; askCtx
	// has already logged the refusal. protocols/bmp is where a client asks
	// for BMP peers and is refused (handleAPIBMPProtocols).
	var bmpPeers []bmpPeerRow
	if bmpData, bmpFailure := s.askCtx(ctx, cmdShowBMPPeers); bmpFailure == nil {
		bmpPeers = s.extractBMPPeers(ctx, bmpData)
	}

	v := peersView{
		Title: "Peers", ActiveTab: fieldPeers, Page: pgPeersPage,
		Peers:    s.extractPeers(ctx, zeData),
		BMPPeers: bmpPeers,
		Error:    failure.message(),
	}

	if isHTMXRequest(r) {
		s.renderFragment(w, peersPage(v))
		return
	}
	s.renderPage(w, v.layoutView, peersPage(v))
}

// handleUIHelp renders the help page.
func (s *LGServer) handleUIHelp(w http.ResponseWriter, r *http.Request) {
	if isHTMXRequest(r) {
		s.renderFragment(w, helpPage())
		return
	}
	s.renderPage(w, layoutView{Title: "Help", ActiveTab: "help", Page: pgHelpPage}, helpPage())
}

// handleUISearchForm renders the route search form.
func (s *LGServer) handleUISearchForm(w http.ResponseWriter, r *http.Request) {
	v := searchView{layoutView: searchLayout}

	if isHTMXRequest(r) {
		s.renderFragment(w, searchPage(v))
		return
	}
	s.renderPage(w, v.layoutView, searchPage(v))
}

// searchLayout is the chrome every search response carries.
var searchLayout = layoutView{Title: "Route Search", ActiveTab: "search", Page: pgSearchPage}

// handleUISearch processes the route search form with stackable filters.
// All filter fields are optional but at least one must be provided.
// Filters are combined: prefix + aspath + community + family.
func (s *LGServer) handleUISearch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)

	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}

	prefix := r.FormValue("prefix")
	aspath := r.FormValue("aspath")
	community := r.FormValue("community")
	fam := r.FormValue("family")

	if prefix == "" && aspath == "" && community == "" {
		s.renderSearchError(w, r, "enter at least one filter (prefix, AS path, or community)",
			prefix, aspath, community, fam)
		return
	}

	// Validate each provided filter. The prefix and AS path fields are parsed,
	// not only checked: a bare address becomes a covering lookup and a prefix
	// with its length an exact one (parsePrefixLookup), and an AS path is
	// written in the engine's comma grammar (parseASPathPattern).
	var lookup prefixLookup
	if prefix != "" {
		parsed, err := parsePrefixLookup(prefix)
		if err != nil {
			s.renderSearchError(w, r, err.Error(), prefix, aspath, community, fam)
			return
		}
		lookup = parsed
	}
	var pattern asPathPattern
	if aspath != "" {
		parsed, err := parseASPathPattern(aspath)
		if err != nil {
			s.renderSearchError(w, r, err.Error(), prefix, aspath, community, fam)
			return
		}
		pattern = parsed
	}
	if community != "" && !isValidCommunity(community) {
		s.renderSearchError(w, r, "invalid community format (use ASN:value)", prefix, aspath, community, fam)
		return
	}
	if fam != "" && !isValidFamily(fam) {
		s.renderSearchError(w, r, "invalid address family", prefix, aspath, community, fam)
		return
	}

	// Build the canonical route read: every `| limit` precedes the `| received`
	// view so the query reads only routes learned from peers.
	var tb textbuf.Buffer
	tb.Str(cmdRIBBGP)
	if prefix != "" {
		lookup.appendTo(&tb)
	}
	if aspath != "" {
		tb.Str(" | limit path ").Str(pattern.engineText)
	}
	if community != "" {
		tb.Str(" | limit community ").Str(community)
	}
	if fam != "" {
		tb.Str(pipeFamily).Str(fam)
	}
	tb.Str(pipeReceived)

	zeData, failure := s.askCtx(r.Context(), tb.String())
	if failure != nil && failure.permissionDenied {
		http.Error(w, engineRefusal(failure).Error(), http.StatusForbidden)
		return
	}
	routes := extractRoutes(zeData)

	if len(routes) > maxSearchResults {
		routes = routes[:maxSearchResults]
	}

	rows := s.routeRowsWithNextHopNames(routes)

	v := searchView{
		layoutView: searchLayout,
		Prefix:     prefix,
		ASPath:     aspath,
		Community:  community,
		Family:     fam,
		Routes:     rows,
		Count:      len(rows),
		Error:      failure.message(),
	}

	s.renderSearch(w, r, v)
}

// renderSearchError renders a validation error within the search results area.
func (s *LGServer) renderSearchError(w http.ResponseWriter, r *http.Request,
	errMsg, prefix, aspath, community, family string) {

	s.renderSearch(w, r, searchView{
		layoutView: searchLayout,
		Prefix:     prefix,
		ASPath:     aspath,
		Community:  community,
		Family:     family,
		Error:      errMsg,
	})
}

// renderSearch answers a search request. HTMX swaps the results panel alone.
// A plain browser request gets the whole page.
//
// searchPage renders the results panel when there are routes OR an error. A
// validation error therefore reaches the operator on both paths. Until
// 2026-08-14 the page rendered the panel only when there were routes. The
// error banner lives inside that panel, so a bad prefix answered HTTP 200 with
// an empty form (plan/journal/silent-fall-through.md).
func (s *LGServer) renderSearch(w http.ResponseWriter, r *http.Request, v searchView) {
	if isHTMXRequest(r) {
		s.renderFragment(w, routeResults(v))
		return
	}

	s.renderPage(w, v.layoutView, searchPage(v))
}

// maxDisplayRoutes is the maximum number of individual routes shown in the browser.
// Larger route tables show a prefix-length summary instead.
const maxDisplayRoutes = 1024

// handleUIPeerRoutes renders a prefix-length summary for the routes a peer sent
// Ze, beside the count of routes it sent and the count Ze sent it. Individual
// routes are only shown when the received count is <= maxDisplayRoutes.
//
// Every query of the routes the peer sent names bgp-rib's `received` view, and
// the count of the routes Ze sent it names the `advertised` view, with every
// `| limit` before the view and any terminal last.
func (s *LGServer) handleUIPeerRoutes(w http.ResponseWriter, r *http.Request) {
	address := r.PathValue("address")
	if address == "" {
		http.Error(w, "peer address required", http.StatusBadRequest)
		return
	}

	if !isValidPeerName(address) {
		http.NotFound(w, r)
		return
	}

	ctx := r.Context()
	// Get peer info first to confirm the peer exists.
	// A refused overview is not an absent peer, so it is not a 404.
	peerData, peerFailure := s.askCtx(ctx, cmdBGPOverview)
	if peerFailure != nil {
		http.Error(w, engineRefusal(peerFailure).Error(), peerFailure.status)
		return
	}
	peerInfo := findPeer(peerData, address)

	if peerInfo == nil {
		http.NotFound(w, r)
		return
	}

	// The peer's AS name, under a lookup budget of its own (as_names.go).
	if remoteAS := getStr(peerInfo, "remote-as"); remoteAS != "" {
		names := s.asNames(ctx)
		peerInfo["remote-as-name"] = names.name(remoteAS)
		names.done()
	}

	// Get the prefix-length histogram (ribrows.Histogram rows, fast, constant
	// memory). Every `| limit` comes before `| received`, and the terminal
	// `| histogram` comes last.
	var tb textbuf.Buffer
	zeData, failure := s.askCtx(ctx, tb.Str(cmdRIBBGP).Str(pipePeer).Str(address).Str(pipeReceived).Str(pipeHistogram).String())
	if failure != nil && failure.permissionDenied {
		http.Error(w, engineRefusal(failure).Error(), http.StatusForbidden)
		return
	}

	var histogram []histogramRow
	if failure == nil {
		histogram = flattenHistogram(zeData)
	}

	// Count the routes the peer sent Ze and the routes Ze sent the peer side
	// by side. `| histogram` carries per-length prefix rows and no top-level
	// `count`, so received routes are counted with `| received | count`. A
	// refused count leaves its cell empty, never as 0 (ribCount).
	receivedData, receivedFailure := s.askCtx(ctx, tb.Reset().Str(cmdRIBBGP).Str(pipePeer).Str(address).Str(pipeReceived).Str(pipeCount).String())
	if receivedFailure != nil && receivedFailure.permissionDenied {
		http.Error(w, engineRefusal(receivedFailure).Error(), http.StatusForbidden)
		return
	}
	totalCount := 0
	if receivedFailure == nil {
		totalCount = getInt(receivedData, "count")
	}

	sentData, _ := s.askCtx(ctx, tb.Reset().Str(cmdRIBBGP).Str(pipePeer).Str(address).Str(pipeAdvertised).Str(pipeCount).String())

	v := peerRoutesView{
		Title:          tb.Reset().Str("Routes from ").Str(address).String(),
		ActiveTab:      fieldPeers,
		Page:           pgPeerRoutesPage,
		Address:        address,
		Peer:           peerInfoFrom(peerInfo),
		RoutesReceived: ribCount(receivedData),
		RoutesSent:     ribCount(sentData),
		Histogram:      histogram,
		Error:          failure.message(),
	}

	// For small route tables, also fetch individual routes.
	if totalCount > 0 && totalCount <= maxDisplayRoutes {
		routeData, routeFailure := s.askCtx(ctx, tb.Reset().Str(cmdRIBBGP).Str(pipePeer).Str(address).Str(pipeReceived).String())
		if routeFailure != nil && routeFailure.permissionDenied {
			http.Error(w, engineRefusal(routeFailure).Error(), http.StatusForbidden)
			return
		}
		if routeFailure == nil {
			v.Routes = s.routeRowsWithNextHopNames(extractRoutes(routeData))
		} else {
			v.Error = routeFailure.message()
		}
	}

	if isHTMXRequest(r) {
		s.renderFragment(w, peerRoutesPage(v))
		return
	}
	s.renderPage(w, v.layoutView, peerRoutesPage(v))
}

// handleUIPeerDownload streams the routes a peer sent Ze as gzip-compressed text.
func (s *LGServer) handleUIPeerDownload(w http.ResponseWriter, r *http.Request) {
	address := r.PathValue("address")
	if address == "" {
		http.Error(w, "peer address required", http.StatusBadRequest)
		return
	}

	if !isValidPeerName(address) {
		http.NotFound(w, r)
		return
	}

	var tb2 textbuf.Buffer
	// The routes the peer sent Ze, as the page lists them: `received` view.
	zeData, failure := s.askCtx(r.Context(), tb2.Str(cmdRIBBGP).Str(pipePeer).Str(address).Str(pipeReceived).String())
	if failure != nil {
		http.Error(w, engineRefusal(failure).Error(), failure.status)
		return
	}

	routes := extractRoutes(zeData)

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition",
		"attachment; filename=\"routes-"+address+".csv.gz\"")

	gz := gzip.NewWriter(w)
	defer func() { _ = gz.Close() }()

	if _, err := fmt.Fprintln(gz, "prefix,next-hop,as-path,origin,local-pref,med"); err != nil { //nolint:errcheck // output
		return
	}

	for _, r := range routes {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		if _, err := fmt.Fprintf(gz, "%s,%s,%s,%s,%s,%s\n", //nolint:errcheck // output
			getStr(rm, "prefix"),
			getStr(rm, "next-hop"),
			csvQuote(formatASPathPlain(rm)),
			getStr(rm, "origin"),
			getStr(rm, "local-preference"),
			routeMEDText(rm),
		); err != nil {
			return
		}
	}
}

// histogramEntry pairs a rendered histogramRow with its parsed prefix length
// so flattenHistogram sorts numeric lengths ascending and places null lengths
// (families without a prefix length, such as EVPN or FlowSpec) last.
type histogramEntry struct {
	row       histogramRow
	hasLength bool
	bits      uint64
}

// flattenHistogram reads the `ribrows.Histogram` answer
// (`{"histogram": [{"family": "...", "prefix-length": <int|null>, "prefixes": <int>}]}`)
// into a sorted slice of rows the peer page histogram table renders.
func flattenHistogram(ze map[string]any) []histogramRow {
	rawRows, _ := ze["histogram"].([]any)
	if len(rawRows) == 0 {
		return nil
	}

	var lenBuf textbuf.Buffer
	entries := make([]histogramEntry, 0, len(rawRows))
	for _, item := range rawRows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		var length string
		bits, hasLength := wholeNumber(row, "prefix-length")
		if hasLength {
			length = lenBuf.Reset().Uint(bits).String()
		}
		entries = append(entries, histogramEntry{
			row: histogramRow{
				Family: getStr(row, "family"),
				Length: length,
				Count:  scalarString(row["prefixes"]),
			},
			hasLength: hasLength,
			bits:      bits,
		})
	}

	// Sort by family, then ascending prefix length with null lengths last,
	// matching ribrows.HistogramCounter.Histogram.
	slices.SortFunc(entries, func(a, b histogramEntry) int {
		if c := cmp.Compare(a.row.Family, b.row.Family); c != 0 {
			return c
		}
		if a.hasLength != b.hasLength {
			if a.hasLength {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.bits, b.bits)
	})

	rows := make([]histogramRow, len(entries))
	for i := range entries {
		rows[i] = entries[i].row
	}
	return rows
}

// ribCount reads the count a `| count` terminal answers, as the string the
// page renders. An answer that is missing (ask refused it) or carries no
// number is the empty string, so the page shows an empty cell and never a zero
// the engine did not send.
func ribCount(zeData map[string]any) string {
	if zeData == nil {
		return ""
	}
	n, ok := numValue(zeData, "count")
	if !ok {
		return ""
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// peerInfoFrom types the peer header above a peer's routes. It returns nil for
// a peer the summary does not hold, which is the nil branch
// peerRoutesContent renders.
func peerInfoFrom(peer map[string]any) *peerInfoRow {
	if peer == nil {
		return nil
	}

	return &peerInfoRow{
		State:        getStr(peer, fieldState),
		RemoteAS:     getStr(peer, "remote-as"),
		RemoteASName: getStr(peer, "remote-as-name"),
		Description:  getStr(peer, "description"),
		// The group is a key of its own: `description` is the peer's label.
		Group: getStr(peer, fieldGroup),
		// The same three keys extractPeers reads for the table row.
		StateChanged:       getStr(peer, fieldStateChanged),
		ConnectionsDropped: connectionsDroppedFrom(peer),
		LastError:          getStr(peer, fieldLastError),
	}
}

// The session history keys of a peer summary row
// (bgp/plugins/cmd/peer/summary.go, handleBgpSummary).
const (
	fieldStateChanged       = "state-changed"
	fieldLastError          = "last-error"
	fieldConnectionsDropped = "connections-dropped"
)

// fieldGroup is the name of the peer's group in a peer summary row. The row
// always carries it, empty for a peer in no group, beside `description`, which
// is the label the operator wrote on the peer (summary.go, handleBgpSummary).
const fieldGroup = "group"

// connectionsDroppedFrom reads how often a peer's session dropped from its summary
// row. A row with no `connections-dropped` key, or with a value that is not a
// whole count, answers the unknown count, which renders an empty cell: the
// page never shows a zero the engine did not send.
func connectionsDroppedFrom(peer map[string]any) connectionsDropped {
	count, ok := wholeNumber(peer, fieldConnectionsDropped)
	if !ok {
		return connectionsDropped{}
	}

	return connectionsDropped{count: count, known: true}
}

// fieldAge is the core member of a `show rib` row that holds the whole seconds
// since the route last changed (bgp/plugins/rib/rib_route_age.go,
// writeRouteAge). bgp-rib writes it on a received row whose change time it
// holds, and writes `null` otherwise: advertised rows and best path rows carry
// `age: null`. For a best path row, bgp-rib records when the winning route last
// changed, not when it became best, so it writes `age` as `null` there, in the
// walk and in the collapsed document alike.
const fieldAge = "age"

// routeAgeFrom reads a route's age from its RIB row. A row with no `age`
// member, or with a value that is not a whole number of seconds, answers the
// unknown age: the page renders an empty cell for it and the API says the age
// is not available, and neither shows a zero the engine did not send.
func routeAgeFrom(route map[string]any) routeAge {
	seconds, ok := wholeNumber(route, fieldAge)
	if !ok {
		return routeAge{}
	}

	return routeAge{seconds: seconds, known: true}
}

// wholeNumberMax is the largest value wholeNumber reads: 2^53, the last float64
// below which every whole number is exact. The engine's JSON reaches the
// looking glass as float64, so a larger value is not a count it can state.
const wholeNumberMax = 1 << 53

// wholeNumber reads a non-negative whole number from an engine row. It answers
// false for a missing key, a value that is no number, a negative one, a
// fraction and a value above wholeNumberMax: the caller then has no reading,
// which it MUST NOT show as zero.
func wholeNumber(row map[string]any, key string) (uint64, bool) {
	n, ok := numValue(row, key)
	if !ok {
		return 0, false
	}
	if n < 0 {
		return 0, false
	}
	if n > wholeNumberMax {
		return 0, false
	}
	if n != math.Trunc(n) {
		return 0, false
	}

	return uint64(n), true
}

// routeRows types the decoded RIB JSON extractRoutes yields. The API handlers
// keep the untyped form, because they serialize it back to JSON. Only the
// browser view is typed.
//
// It leaves NextHopName empty: the names are the server's, so the handlers
// call routeRowsWithNextHopNames (nexthop_ranges.go), which fills it.
func routeRows(routes []any) []routeRow {
	if len(routes) == 0 {
		return nil
	}

	rows := make([]routeRow, 0, len(routes))
	for _, r := range routes {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}

		rows = append(rows, routeRow{
			Prefix:              getStr(rm, "prefix"),
			NextHop:             getStr(rm, "next-hop"),
			ASPath:              scalarList(rm["as-path"]),
			Origin:              getStr(rm, "origin"),
			LocalPreference:     getStr(rm, "local-preference"),
			MED:                 routeMEDText(rm),
			PeerAddress:         getStr(rm, "peer-address"),
			Best:                getBool(rm, "best"),
			Communities:         scalarList(rm["community"]),
			LargeCommunities:    scalarList(rm["large-community"]),
			ExtendedCommunities: scalarList(rm["extended-community"]),
			Age:                 routeAgeFrom(rm),
		})
	}

	return rows
}

// scalarList renders a decoded JSON array as strings. A value that is not an
// array gives no entries. That is what the AS path and the community column
// showed for a scalar before the port.
func scalarList(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}

	out := make([]string, 0, len(arr))
	for _, a := range arr {
		out = append(out, scalarString(a))
	}

	return out
}

// scalarString renders one decoded JSON scalar.
//
// A JSON number decodes to float64. The %v verb prints a large one in
// exponent form, so AS 4200000000 reached the browser as "4.2e+09" in every
// AS path until 2026-08-14. FormatFloat with precision -1 prints the digits.
// That is what getStr already did for a scalar attribute.
func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return textbuf.StringInt(int64(t))
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	}

	return fmt.Sprint(v)
}

// formatASPathPlain returns the AS path as space-separated ASNs for text export.
//
// It renders each ASN through scalarString, the same function the browser view
// uses. The CSV download printed AS 4200000000 as "4.2e+09" until 2026-08-14,
// because it read the decoded float64 with the %v verb.
func formatASPathPlain(route map[string]any) string {
	v, ok := route["as-path"].([]any)
	if !ok {
		s, _ := route["as-path"].(string)
		return s
	}
	parts := make([]string, len(v))
	for i, a := range v {
		parts[i] = scalarString(a)
	}
	return textbuf.Join(parts, " ")
}

// csvQuote wraps a value in double quotes if it contains commas or spaces.
func csvQuote(s string) string {
	if strings.ContainsAny(s, ", \"") {
		var tb textbuf.Buffer
		return tb.Byte('"').Str(strings.ReplaceAll(s, "\"", "\"\"")).Byte('"').String()
	}
	return s
}

// getInt returns the integer value for a key, or 0.
func getInt(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	if v, ok := m[key].(int); ok {
		return v
	}
	return 0
}

// handleUIRouteDetail renders expanded route detail for a prefix and peer.
func (s *LGServer) handleUIRouteDetail(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	peer := r.URL.Query().Get("peer")

	if prefix == "" {
		http.Error(w, "prefix required", http.StatusBadRequest)
		return
	}

	// The detail is of one prefix, so it asks bgp-rib for exactly that
	// prefix (parseExactPrefixLookup). The text filter `prefix 192.0.0.0/2`
	// would also answer 192.0.0.0/24, and the row picked below could be the
	// wrong prefix's.
	lookup, err := parseExactPrefixLookup(prefix)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if peer != "" && !isValidPeerName(peer) {
		http.Error(w, "invalid peer", http.StatusBadRequest)
		return
	}

	zeData, failure := s.askCtx(r.Context(), lookup.receivedCommand())
	if failure != nil {
		// A refusal is not a route the prefix lacks.
		http.Error(w, engineRefusal(failure).Error(), failure.status)
		return
	}
	routes := extractRoutes(zeData)

	// Find the specific route from the given peer.
	var route map[string]any
	for _, r := range routes {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		if peer == "" || getStr(rm, "peer-address") == peer {
			route = rm
			break
		}
	}

	if route == nil && len(routes) > 0 {
		if rm, ok := routes[0].(map[string]any); ok {
			route = rm
		}
	}

	v := routeDetailView{Prefix: prefix}
	if route != nil {
		if rows := s.routeRowsWithNextHopNames([]any{route}); len(rows) == 1 {
			v.Route = &rows[0]
		}
	}

	s.renderFragment(w, routeDetail(v))
}

// handleUIEvents serves the peer table body as a stream of UNNAMED SSE
// messages for live peer state updates.
//
// htmx 4 swaps an unnamed message into the element carrying hx-sse:connect and
// dispatches a NAMED one as a DOM event that swaps nothing, so this stream
// sends one kind of message: the rows the table body must hold. An engine that
// cannot answer is reported inside that same body by peerStreamBody.
func (s *LGServer) handleUIEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	// Limit concurrent SSE connections to prevent resource exhaustion.
	if s.sseClients.Add(1) > maxSSEClients {
		s.sseClients.Add(-1)
		http.Error(w, "too many SSE clients", http.StatusServiceUnavailable)
		return
	}
	defer s.sseClients.Add(-1)

	// Disable write timeout for SSE (long-lived connection).
	rc := http.NewResponseController(w)
	// refuse-by-default: guards writeStreamMessage -- SetWriteDeadline fails only with http.ErrNotSupported (HTTP/2 or ResponseRecorder) or on an already-closed connection that writeStreamMessage terminates
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		s.logger.Debug("SSE: cannot clear write deadline", "error", err)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	ctx := r.Context()

	tickInterval := s.sseTickInterval
	if tickInterval <= 0 {
		tickInterval = 5 * time.Second
	}
	authInterval := s.sseAuthCheckInterval
	if authInterval <= 0 {
		authInterval = 250 * time.Millisecond
	}

	// Poll peer state periodically and push updates via SSE. In auth-mode user,
	// also re-verify the caller's session/local UserGeneration and LoginSet
	// frequently so user removal or edit ends the stream promptly without
	// delivering post-reload events.
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	var authCh <-chan time.Time
	if s.authMode == "user" {
		authTicker := time.NewTicker(authInterval)
		defer authTicker.Stop()
		authCh = authTicker.C
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-authCh:
			if !s.callerSessionStillValid(ctx) {
				return
			}
		case <-ticker.C:
			if !s.callerSessionStillValid(ctx) {
				return
			}
			// A render error skips the tick. An EMPTY body does not: zero
			// peers is a state the browser must be told about, and the
			// template returned "" for both until 2026-08-14. The tbody
			// carries swapEmpty:true so htmx 4 swaps that empty body.
			html, err := s.peerStreamBody(ctx)
			if err != nil {
				s.logger.Warn("SSE: peer table render error", "error", err)

				continue
			}

			if err := writeStreamMessage(w, html); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// peerStreamBody renders the table body that one stream message carries: the
// peer rows, or a single row naming the reason the engine could not answer.
//
// askCtx is the producer the peers page reads for its banner, so a dispatch
// failure or RBAC denial reaches a watching operator as well as a reloading one.
func (s *LGServer) peerStreamBody(ctx context.Context) (string, error) {
	zeData, failure := s.askCtx(ctx, cmdBGPOverview)

	if failure != nil {
		return renderToString(peersStreamError(engineRefusal(failure).Error()))
	}

	return renderToString(peersTableBody(s.extractPeers(ctx, zeData)))
}

// writeStreamMessage writes one UNNAMED server-sent message. Each line of the
// payload needs its own "data: " prefix, or the first newline in the fragment
// ends the message early.
func writeStreamMessage(w io.Writer, html string) error {
	data := strings.ReplaceAll(html, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	data = strings.TrimRight(data, "\n")
	data = strings.ReplaceAll(data, "\n", "\ndata: ")

	var tb textbuf.Buffer

	_, err := io.WriteString(w, tb.Str("data: ").Str(data).Str("\n\n").String())

	return err
}

// extractPeers converts Ze peer summary data into template-friendly format
// and decorates ASN names.
func (s *LGServer) extractPeers(ctx context.Context, ze map[string]any) []peerRow {
	if ze == nil {
		return nil
	}

	// Bare `show bgp` answers the speaker figures and the rows as siblings, so
	// the rows are at ze["peers"] (bgp/plugins/cmd/peer/summary.go,
	// handleBgpOverview).
	peers, _ := ze[fieldPeers].([]any)
	var result []peerRow

	// One lookup budget for the table's AS names (as_names.go).
	names := s.asNames(ctx)
	defer names.done()

	for _, p := range peers {
		peer, ok := p.(map[string]any)
		if !ok {
			continue
		}

		address := getStr(peer, "address")
		if address == "" {
			address = getStr(peer, "peer-address")
		}

		remoteAS := getStr(peer, "remote-as")

		result = append(result, peerRow{
			Address:      address,
			RemoteAS:     remoteAS,
			RemoteASName: names.name(remoteAS),
			State:        getStr(peer, fieldState),
			Uptime:       getStr(peer, "uptime"),
			// Route counts (NLRI-level) and UPDATE message counts are
			// separate. A count the engine cannot produce stays an empty
			// string. It never becomes a zero.
			RoutesReceived:  getStr(peer, "routes-received"),
			RoutesAccepted:  getStr(peer, "routes-accepted"),
			RoutesSent:      getStr(peer, "routes-sent"),
			UpdatesReceived: getStr(peer, "updates-received"),
			UpdatesSent:     getStr(peer, "updates-sent"),
			Description:     getStr(peer, "description"),
			// The group is a key of its own: `description` is the peer's
			// label, which may be empty.
			Group: getStr(peer, fieldGroup),
			// Session history, as the engine answers it. A key the engine
			// did not send leaves its cell empty.
			StateChanged:       getStr(peer, fieldStateChanged),
			ConnectionsDropped: connectionsDroppedFrom(peer),
			LastError:          getStr(peer, fieldLastError),
		})
	}

	sort.Slice(result, func(i, j int) bool {
		ipI := net.ParseIP(result[i].Address)
		ipJ := net.ParseIP(result[j].Address)
		if ipI == nil || ipJ == nil {
			return result[i].Address < result[j].Address
		}

		return string(ipI.To16()) < string(ipJ.To16())
	})

	return result
}

// extractBMPPeers converts BMP peer data into template-friendly format.
// Returns nil when BMP is not configured or has no peers.
func (s *LGServer) extractBMPPeers(ctx context.Context, ze map[string]any) []bmpPeerRow {
	if ze == nil {
		return nil
	}

	peers, _ := ze[fieldPeers].([]any)
	if len(peers) == 0 {
		return nil
	}

	// One lookup budget for the table's AS names (as_names.go).
	names := s.asNames(ctx)
	defer names.done()

	var result []bmpPeerRow
	for _, p := range peers {
		peer, ok := p.(map[string]any)
		if !ok {
			continue
		}

		peerAS := getStr(peer, "peer-as")

		result = append(result, bmpPeerRow{
			Router:     getStr(peer, "router"),
			PeerAS:     peerAS,
			PeerASName: names.name(peerAS),
			BGPID:      getStr(peer, "peer-bgp-id"),
			State:      peerState(getBool(peer, "up")),
			IPv6:       getBool(peer, "ipv6"),
		})
	}

	return result
}

// routeAttrsKey is the nested object of a unified `show rib` row holding
// BGP route metadata (`peer`, `direction`, `best`, `path-id`, `add-path`,
// stale marks) and path attributes (bgp/plugins/rib/rib_pipeline_row.go).
const routeAttrsKey = "attributes"

// extractRoutes converts Ze route data into a slice of route maps.
// Every `show rib` provider answers the unified envelope under `routes`, with
// core keys at the top of each row and protocol metadata and path attributes
// under `attributes`. Legacy `prefixes` and grouped `adj-rib-in`/`adj-rib-out`
// shapes remain for non-RIB producers that still answer them.
func extractRoutes(ze map[string]any) []any {
	if ze == nil {
		return nil
	}

	// Unified `show rib` route list: one envelope under `routes`, one flat row
	// per path across received, advertised, best and BMP views.
	if routes, _ := ze["routes"].([]any); routes != nil {
		return normalizeRouteRows(routes, "", true)
	}
	if routes, _ := ze["prefixes"].([]any); routes != nil {
		return normalizeRouteRows(routes, "", true)
	}

	// Grouped format: adj-rib-in/adj-rib-out keyed by peer. Kept for producers
	// that still answer it; `show rib` does not.
	var result []any
	for _, ribKey := range []string{"adj-rib-in", "adj-rib-out"} {
		rib, _ := ze[ribKey].(map[string]any)
		for peer, peerRoutes := range rib {
			routes, _ := peerRoutes.([]any)
			result = append(result, normalizeRouteRows(routes, peer, false)...)
		}
	}

	return result
}

// normalizeRouteRows gives every route row the shape the looking glass pages,
// graphs and birdwatcher handlers read: its `attributes` lifted to the top of
// the row and unwrapped, and `peer-address` populated from the peer key.
//
// `show rib bgp` and `show rib bmp` place core keys (`prefix`, `family`,
// `protocol`, `selected`, `next-hop`, `metric`, `age`, `table`, `hidden`,
// `hidden-reason`, `ecmp-paths`) at the top of each row and BGP route facts
// (`peer`, `direction`, `best`, `path-id`, `add-path`, stale marks) alongside
// path attributes under `attributes` (showRow,
// internal/component/bgp/plugins/rib/rib_pipeline_row.go). Lifting and
// unwrapping first brings `peer`, `best`, `as-path`, `origin`, `med` and
// communities to the top before `peer-address` reads `peer`.
//
// peer is the key the row was grouped under, for the grouped shape. A flat row
// names its own peer in `attributes.peer` (or top-level `peer`) and passes "".
// keepUnknown preserves each branch's prior contract: non-record entries pass
// through on flat `routes`/`prefixes` lists and are skipped on grouped maps.
func normalizeRouteRows(routes []any, peer string, keepUnknown bool) []any {
	out := make([]any, 0, len(routes))
	for _, r := range routes {
		rm, ok := r.(map[string]any)
		if !ok {
			if keepUnknown {
				out = append(out, r)
			}
			continue
		}
		liftRouteAttributes(rm)
		unwrapRouteAttrs(rm)
		if _, has := rm["peer-address"]; !has {
			if peer != "" {
				rm["peer-address"] = peer
			} else if own, isString := rm["peer"].(string); isString && own != "" {
				rm["peer-address"] = own
			}
		}
		out = append(out, rm)
	}
	return out
}

// liftRouteAttributes moves the members of a row's `attributes` record to the
// top of the row and removes the record. A non-nil top-level core key is never
// overwritten by an attribute of the same name. A row with no `attributes`
// record is left as it is.
func liftRouteAttributes(rm map[string]any) {
	attrs, nested := rm[routeAttrsKey].(map[string]any)
	if !nested {
		return
	}
	delete(rm, routeAttrsKey)
	for k, v := range attrs {
		if existing, has := rm[k]; !has || existing == nil {
			rm[k] = v
		}
	}
}

// findPeer finds a specific peer in the summary data by address.
func findPeer(ze map[string]any, address string) map[string]any {
	if ze == nil {
		return nil
	}

	peers, _ := ze[fieldPeers].([]any)
	for _, p := range peers {
		peer, ok := p.(map[string]any)
		if !ok {
			continue
		}
		addr := getStr(peer, "address")
		if addr == "" {
			addr = getStr(peer, "peer-address")
		}
		if addr == address {
			return peer
		}
		if getStr(peer, "name") == address {
			return peer
		}
	}

	return nil
}

// isHTMXRequest checks if the request was made by HTMX (HX-Request header).
func isHTMXRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// isValidCommunity checks that a community string contains only safe characters.
func isValidCommunity(community string) bool {
	if community == "" || len(community) > 100 {
		return false
	}
	for _, c := range community {
		if (c < '0' || c > '9') && c != ':' && c != ' ' {
			return false
		}
	}
	return true
}
