// Design: docs/architecture/web-interface.md -- Topology graph handler
// Overview: server.go -- LG server and route registration
// Related: graph.go -- AS path graph data model and construction
// Related: graph_nexthop.go -- Next-hop graph data model and construction
// Related: layout.go -- AS path graph layout and SVG rendering
// Related: layout_nexthop.go -- Next-hop graph layout and SVG rendering
// Related: graph_trace.go -- Trace graph data model, walk and text form
// Related: layout_trace.go -- Trace graph layout and SVG rendering

package lg

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxGraphNodes caps the number of nodes in the topology graph.
const maxGraphNodes = 100

// Graph mode and format constants.
const (
	graphModeASPath  = "aspath"
	graphModeNextHop = "nexthop"
	graphModeTrace   = "trace"
	graphFormatSVG   = "svg"
	graphFormatText  = "text"
)

// handleGraph renders a topology graph for the given prefix.
// Query parameters:
//   - prefix (required): a prefix with its length, or a bare address, which
//     draws every route whose prefix contains it.
//   - mode: "aspath" (default) for AS path topology, "nexthop" for internal
//     forwarding, "trace" for the trace from each router of the AS to the
//     origin AS.
//   - format: "svg" (default) for SVG image, "text" for deterministic text output.
func (s *LGServer) handleGraph(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	if prefix == "" {
		http.Error(w, "prefix query parameter required", http.StatusBadRequest)
		return
	}

	// The graph asks what the search table asked for the same field, so it
	// draws the routes the table lists (parsePrefixLookup).
	lookup, err := parsePrefixLookup(prefix)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = graphModeASPath
	}
	switch mode {
	case graphModeASPath, graphModeNextHop, graphModeTrace:
	default:
		// The mode is text from the URL: any other word is refused.
		http.Error(w, graphModeRefusal(mode).Error(), http.StatusBadRequest)
		return
	}

	format := r.URL.Query().Get("format")
	if format == "" {
		format = graphFormatSVG
	}
	if format != graphFormatSVG && format != graphFormatText {
		http.Error(w, "format must be svg or text", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	zeData, failure := s.askCtx(ctx, lookup.receivedCommand())
	if failure != nil {
		// A refusal is not an empty graph: "No routes found" over a failed
		// dispatch would tell the operator the prefix is absent.
		http.Error(w, engineRefusal(failure).Error(), failure.status)
		return
	}
	routes := extractRoutes(zeData)

	switch mode {
	case graphModeNextHop:
		s.handleNextHopGraph(ctx, w, routes, format)
	case graphModeTrace:
		s.handleTraceGraph(ctx, w, routes, format)
	default:
		// handleGraph refused every word but the three above.
		s.handleASPathGraph(ctx, w, routes, format)
	}
}

// handleASPathGraph renders the AS path topology graph.
func (s *LGServer) handleASPathGraph(ctx context.Context, w http.ResponseWriter, routes []any, format string) {
	graph := buildGraph(routes)

	if len(graph.Nodes) == 0 {
		writeEmpty(w, format, "No routes found")
		return
	}
	if len(graph.Nodes) > maxGraphNodes {
		writeEmpty(w, format, textbuf.StrIntStr("Too many ASes (", int64(len(graph.Nodes)), ") for graph"))
		return
	}

	s.decorateGraphNodes(ctx, graph)

	if format == graphFormatText {
		writeText(w, renderGraphText(graph))
		return
	}

	layout := computeLayout(graph)
	writeSVG(w, renderGraphSVG(graph, layout))
}

// handleNextHopGraph renders the next-hop forwarding topology graph: a router
// of the AS by its address, a peer outside the AS by its AS only.
//
// routes is the answer of the one RIB query handleGraph made. The peers
// outside the AS come from the peer summary, as the routers of the trace do
// (handleTraceGraph), so the mode adds no RIB query and no command.
func (s *LGServer) handleNextHopGraph(ctx context.Context, w http.ResponseWriter, routes []any, format string) {
	summary, failure := s.askCtx(ctx, cmdBGPOverview)
	if failure != nil {
		// As for the RIB query: a refusal is not a graph of addresses.
		http.Error(w, engineRefusal(failure).Error(), failure.status)
		return
	}

	outside, err := nextHopOutsideFrom(summary)
	if err != nil {
		// A summary that cannot tell a peer outside the AS from a router of
		// the AS would draw the outside by address, as if it were inside, so
		// the graph is refused and never drawn that way. As in the trace,
		// the refusal carries the whole reason to the reader, so this line is
		// a record of the refused request: it logs at Info.
		s.logger.Info("next-hop graph refused: the peer summary does not name the peers outside the AS",
			"command", cmdBGPOverview, "reason", err.Error())
		http.Error(w, nextHopSummaryRefusal(err).Error(), http.StatusServiceUnavailable)
		return
	}

	graph := buildNextHopGraph(routes, outside)
	s.nameNextHopNodes(ctx, graph)

	if len(graph.Nodes) == 0 {
		writeEmpty(w, format, "No routes found")
		return
	}
	if len(graph.Nodes) > maxGraphNodes {
		writeEmpty(w, format, textbuf.StrIntStr("Too many routers (", int64(len(graph.Nodes)), ") for graph"))
		return
	}

	if format == graphFormatText {
		writeText(w, renderNextHopGraphText(graph))
		return
	}

	layout := computeNextHopLayout(graph)
	writeSVG(w, renderNextHopGraphSVG(graph, layout))
}

// handleTraceGraph renders the trace: from each router of the AS,
// through the routers its BGP next hops name, to the exit, then the AS path.
//
// routes is the answer of the one RIB query handleGraph made. The routers of
// the AS come from the peer summary the peers page already reads, so the mode
// adds no RIB query and no command.
func (s *LGServer) handleTraceGraph(ctx context.Context, w http.ResponseWriter, routes []any, format string) {
	summary, failure := s.askCtx(ctx, cmdBGPOverview)
	if failure != nil {
		// As for the RIB query: a refusal is not a graph with no router.
		http.Error(w, engineRefusal(failure).Error(), failure.status)
		return
	}

	routers, err := traceRoutersFrom(summary)
	if err != nil {
		// A summary that cannot tell a router of the AS from a neighbor would
		// draw a wrong exit, so the trace is refused and never drawn partly.
		// The refusal carries the whole reason to the reader, and names the
		// command that shows the summary, so this line is a record of the
		// refused request and no problem site of its own: it logs at Info.
		s.logger.Info("trace refused: the peer summary does not name the routers of the AS",
			"command", cmdBGPOverview, "reason", err.Error())
		http.Error(w, traceSummaryRefusal(err).Error(), http.StatusServiceUnavailable)
		return
	}

	graph := buildTraceGraph(routes, routers)
	if message, isUndrawn := graph.undrawn(); isUndrawn {
		writeEmpty(w, format, message)
		return
	}

	asNames := s.asNames(ctx)
	defer asNames.done()
	names := s.traceNames(asNames)
	if format == graphFormatText {
		writeText(w, renderTraceGraphText(graph, names))
		return
	}

	writeSVG(w, renderTraceGraphSVG(graph, computeTraceLayout(graph, names), names))
}

// graphModeRefusal is the operator error a `mode` that names no graph answers.
// It repeats the word, lists the three modes, and shows a valid one.
func graphModeRefusal(mode string) *opererr.Error {
	return opererr.New(
		"mode "+mode+" is not a graph mode",
		"the graph is drawn as "+graphModeASPath+" (the AS paths), "+graphModeNextHop+
			" (the routers, their egress and the ASes outside) or "+graphModeTrace+
			" (from each router of the AS to the origin AS)",
		"mode="+graphModeASPath,
	)
}

// traceSummaryFix is the fix the two refusals below name: the command whose
// answer the trace or the next-hop graph could not read, where each peer's
// type, address and AS show.
const traceSummaryFix = "ze " + cmdBGPOverview

// traceSummaryRefusal is the operator error the trace mode answers when the
// peer summary does not say which peers are routers of the AS. err MUST be
// the error traceRoutersFrom returned. Its first line holds the whole reason,
// so the log holds no more than the reader was told.
func traceSummaryRefusal(err error) *opererr.Error {
	return opererr.New(
		cmdBGPOverview+": "+err.Error(),
		"the trace tells a router of the AS from an external neighbor by each peer's "+
			"peer-type and address, so without them it would state a wrong exit",
		traceSummaryFix,
	)
}

// nextHopSummaryRefusal is the operator error the next-hop mode answers when
// the peer summary does not say which peers are outside the AS. err MUST be
// the error nextHopOutsideFrom returned. Its first line holds the whole
// reason, so the log holds no more than the reader was told.
func nextHopSummaryRefusal(err error) *opererr.Error {
	return opererr.New(
		cmdBGPOverview+": "+err.Error(),
		"the next-hop graph draws a router of the AS by its address and an external neighbor "+
			"by its AS only, told apart by each peer's peer-type, so without it the graph would "+
			"draw a neighbor as if it were a router of the AS",
		traceSummaryFix,
	)
}

// traceNames answers the names the trace graph labels its nodes with: the
// operator's named range for a router or next-hop address, and the AS name
// the AS path graph shows for an AS (as_names.go). names MUST outlive every
// use of the answer, the layout and the drawing both.
func (s *LGServer) traceNames(names *asNames) traceNames {
	return traceNames{
		address: func(address netip.Addr) string { return s.nextHopName(address.String()) },
		as:      func(number uint32) string { return names.name(textbuf.StringUint32(number)) },
	}
}

// decorateGraphNodes names the AS of every graph node, under one lookup
// budget for the graph (as_names.go).
func (s *LGServer) decorateGraphNodes(ctx context.Context, g *Graph) {
	names := s.asNames(ctx)
	defer names.done()
	for i := range g.Nodes {
		g.Nodes[i].Name = names.name(textbuf.StringUint32(g.Nodes[i].ASN))
	}
}

// writeEmpty writes an empty-state message in the requested format.
func writeEmpty(w http.ResponseWriter, format, msg string) {
	if format == graphFormatText {
		var tb textbuf.Buffer

		writeText(w, tb.Str(msg).Byte('\n').String())

		return
	}

	svg, err := renderToString(graphEmpty(msg))
	if err != nil {
		lgLogger.Warn("empty graph render failed", "error", err)
		http.Error(w, "render error", http.StatusInternalServerError)

		return
	}

	writeSVG(w, svg)
}

// writeText writes a plain text response.
func writeText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	// refuse-by-default: guards handleGraph -- public HTTP text response write after headers sent; fails only when client disconnects or times out
	if _, err := fmt.Fprint(w, text); err != nil {
		lgLogger.Debug("write text response failed", "error", err)
	}
}
