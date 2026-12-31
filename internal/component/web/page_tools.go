// Design: docs/architecture/web-workbench-pages.md -- Tool page handlers
// Related: handler_tools.go -- Related-tool overlay handler (separate from these)
// Related: handler_admin.go -- CommandDispatcher type
// Related: workbench_pages.go -- Page dispatch (renderPageContent)
//
// Each tool page renders a purpose-built form inside the workbench shell.
// GET returns the form; POST validates input, dispatches a show command
// through the standard CommandDispatcher, and renders the result inline.
// All output is ANSI-stripped, HTML-escaped, and capped at 4 MiB.

package web

import (
	"html/template"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// toolPageData is the template payload for tool page forms. The form renders
// on GET; Error and Output populate on POST after command dispatch.
type toolPageData struct {
	Error  string
	Output string
}

// validHexPattern matches strings containing only hex digits and whitespace.
var validHexPattern = regexp.MustCompile(`^[0-9a-fA-F\s]+$`)

// validMetricNamePattern matches Prometheus metric names: alphanumeric, underscore, colon.
var validMetricNamePattern = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)

// maxMetricNameLen is the maximum length for a metric name input.
const maxMetricNameLen = 256

// renderToolPageContent dispatches tool sub-pages. The path slice has the
// leading "tools" segment already stripped. Returns (content, true) if a
// page handler matched, or ("", false) to fall through.
func renderToolPageContent(renderer *Renderer, r *http.Request, path []string, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) (template.HTML, bool) {
	if len(path) == 0 {
		// /show/tools/ defaults to ping.
		return handleToolPingPage(renderer, r, dispatch, resolve, report...), true
	}

	switch path[0] {
	case "ping":
		return handleToolPingPage(renderer, r, dispatch, resolve, report...), true
	case "bgp-decode":
		return handleToolBGPDecodePage(renderer, r, dispatch, resolve, report...), true
	case "metrics":
		return handleToolMetricsPage(renderer, r, dispatch, resolve, report...), true
	case "capture":
		return handleToolCapturePage(renderer, r, dispatch, resolve, report...), true
	}

	return "", false
}

// --- Ping ---

// handleToolPingPage returns the rendered HTML for the Ping tool page.
// GET renders the empty form. POST validates, dispatches, and renders results.
func handleToolPingPage(renderer *Renderer, r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) template.HTML {
	data := toolPageData{}

	if r.Method == http.MethodPost {
		data = handlePingSubmit(r, dispatch, resolve, report...)
	}

	return renderer.renderComponent("tool_ping", toolPing(data))
}

// handlePingSubmit validates ping form params and dispatches the command.
func handlePingSubmit(r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) toolPageData {
	if err := r.ParseForm(); err != nil {
		return toolPageData{Error: invalidFormDataMessage}
	}

	dest := strings.TrimSpace(r.PostFormValue("destination"))
	if dest == "" {
		return toolPageData{Error: "Destination is required."}
	}

	if _, err := netip.ParseAddr(dest); err != nil {
		var tb textbuf.Buffer
		return toolPageData{Error: tb.Str("Invalid IP address: ").Str(dest).String()}
	}

	countStr := strings.TrimSpace(r.PostFormValue("count"))
	count := 5
	if countStr != "" {
		v, err := strconv.Atoi(countStr)
		if err != nil || v < 1 || v > 100 {
			return toolPageData{Error: "Count must be between 1 and 100."}
		}
		count = v
	}

	// 65507 is the largest ICMP payload that fits a 65535-byte IP datagram
	// after the IPv4 and ICMP headers; it matches maxPingSize in the ping
	// module and the range on the show/ping size leaf in ze-ping-cmd.yang.
	sizeStr := strings.TrimSpace(r.PostFormValue("size"))
	size := 0
	if sizeStr != "" {
		v, err := strconv.Atoi(sizeStr)
		if err != nil || v < 1 || v > 65507 {
			return toolPageData{Error: "Packet size must be between 1 and 65507 bytes."}
		}
		size = v
	}

	timeoutStr := strings.TrimSpace(r.PostFormValue("timeout"))
	timeout := 5
	if timeoutStr != "" {
		v, err := strconv.Atoi(timeoutStr)
		if err != nil || v < 1 || v > 30 {
			return toolPageData{Error: "Timeout must be between 1 and 30 seconds."}
		}
		timeout = v
	}

	var bCmd textbuf.Buffer
	bCmd.Reset().Str("show ping ").Str(dest).Str(" count ").Int(int64(count))
	if size > 0 {
		bCmd.Str(" size ").Int(int64(size))
	}
	cmd := bCmd.Str(" timeout ").Int(int64(timeout)).Str("s").String()

	return dispatchToolCommand(r, dispatch, resolve, cmd, report...)
}

// --- BGP Decode ---

// handleToolBGPDecodePage returns the rendered HTML for the BGP Decode tool page.
func handleToolBGPDecodePage(renderer *Renderer, r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) template.HTML {
	data := toolPageData{}

	if r.Method == http.MethodPost {
		data = handleBGPDecodeSubmit(r, dispatch, resolve, report...)
	}

	return renderer.renderComponent("tool_bgp_decode", toolBGPDecode(data))
}

// handleBGPDecodeSubmit validates hex input and dispatches the decode command.
func handleBGPDecodeSubmit(r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) toolPageData {
	if err := r.ParseForm(); err != nil {
		return toolPageData{Error: invalidFormDataMessage}
	}

	hex := strings.TrimSpace(r.PostFormValue("hex"))
	if hex == "" {
		return toolPageData{Error: "Hex input is required."}
	}

	if !validHexPattern.MatchString(hex) {
		return toolPageData{Error: "Input must contain only hexadecimal characters and whitespace."}
	}

	// Collapse whitespace for the command.
	compact := textbuf.Join(strings.Fields(hex), "")
	if len(compact) > 65535*2 {
		return toolPageData{Error: "Hex input exceeds maximum length (65535 bytes)."}
	}

	var tb textbuf.Buffer
	cmd := tb.Str("show bgp decode ").Str(compact).String()

	return dispatchToolCommand(r, dispatch, resolve, cmd, report...)
}

// --- Metrics Query ---

// handleToolMetricsPage returns the rendered HTML for the Metrics Query tool page.
func handleToolMetricsPage(renderer *Renderer, r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) template.HTML {
	data := toolPageData{}

	if r.Method == http.MethodPost {
		data = handleMetricsSubmit(r, dispatch, resolve, report...)
	}

	return renderer.renderComponent("tool_metrics", toolMetrics(data))
}

// metricsLabelKeyword introduces one label filter of `show metrics`. The
// form takes the pair as `key=value` in one field and the command takes it as
// two tokens, so the split happens here rather than in the command grammar
// (internal/component/cmd/show/yang/ze-cli-show-cmd.yang).
const metricsLabelKeyword = "label"

// handleMetricsSubmit validates metric name and dispatches the query command.
func handleMetricsSubmit(r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) toolPageData {
	if err := r.ParseForm(); err != nil {
		return toolPageData{Error: invalidFormDataMessage}
	}

	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" {
		return toolPageData{Error: "Metric name is required."}
	}

	if len(name) > maxMetricNameLen {
		var bErr textbuf.Buffer
		return toolPageData{Error: bErr.Reset().Str("Metric name exceeds maximum length (").Int(int64(maxMetricNameLen)).Str(" characters).").String()}
	}

	if !validMetricNamePattern.MatchString(name) {
		return toolPageData{Error: "Metric name must be alphanumeric with underscores or colons."}
	}

	label := strings.TrimSpace(r.PostFormValue("label"))
	var tb textbuf.Buffer
	tb.Str("show metrics")
	if label != "" {
		key, value, paired := strings.Cut(label, "=")
		if !paired || key == "" || value == "" || strings.ContainsAny(label, " \t") {
			return toolPageData{Error: "Label filter must be one key=value pair with no spaces."}
		}
		tb.Byte(' ').Str(metricsLabelKeyword).Byte(' ').Str(key).Byte(' ').Str(value)
	}
	tb.Str(" | limit name ").Str(name)
	cmd := tb.String()

	return dispatchToolCommand(r, dispatch, resolve, cmd, report...)
}

// --- Capture ---

// handleToolCapturePage returns the rendered HTML for the Capture tool page.
func handleToolCapturePage(renderer *Renderer, r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) template.HTML {
	data := toolPageData{}

	if r.Method == http.MethodPost {
		data = handleCaptureSubmit(r, dispatch, resolve, report...)
	}

	return renderer.renderComponent("tool_capture", toolCapture(data))
}

// handleCaptureSubmit validates capture filters and dispatches the command.
func handleCaptureSubmit(r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, report ...plugin.RefusedLineReporter) toolPageData {
	if err := r.ParseForm(); err != nil {
		return toolPageData{Error: invalidFormDataMessage}
	}

	// show capture takes the tunnel ID as its tunnel-id leaf, and the peer and
	// the message count on the pipes it declares (`| limit peer <address>`,
	// `| first <count>`, internal/plugins/diag/cmd/register.go): it declares no
	// peer or count word, so the dispatcher refuses either one typed as a word.
	var tb textbuf.Buffer
	tb.Str("show capture")

	tunnelIDStr := strings.TrimSpace(r.PostFormValue("tunnel-id"))
	if tunnelIDStr != "" {
		v, err := strconv.Atoi(tunnelIDStr)
		if err != nil || v < 0 || v > 65535 {
			return toolPageData{Error: "Tunnel ID must be between 0 and 65535."}
		}
		if v > 0 {
			tb.Str(" tunnel-id ").Int(int64(v))
		}
	}

	peer := strings.TrimSpace(r.PostFormValue("peer"))
	if peer != "" {
		if _, err := netip.ParseAddr(peer); err != nil {
			var bErr textbuf.Buffer
			return toolPageData{Error: bErr.Str("Invalid peer IP address: ").Str(peer).String()}
		}
		tb.Str(" | limit peer ").Str(peer)
	}

	countStr := strings.TrimSpace(r.PostFormValue("count"))
	captureCount := 100
	if countStr != "" {
		v, err := strconv.Atoi(countStr)
		if err != nil || v < 1 || v > 10000 {
			return toolPageData{Error: "Count must be between 1 and 10000."}
		}
		captureCount = v
	}
	tb.Str(" | first ").Int(int64(captureCount))

	return dispatchToolCommand(r, dispatch, resolve, tb.String(), report...)
}

// --- Shared dispatch ---

// dispatchToolCommand sends a command through the CommandDispatcher and returns
// the result as ToolPageData. Output is ANSI-stripped, HTML-escaped, and capped.
func dispatchToolCommand(r *http.Request, dispatch CommandDispatcher, resolve command.CommandResolver, cmd string, report ...plugin.RefusedLineReporter) toolPageData {
	reportRefusal := func(kind plugin.RefusalKind) {
		if len(report) == 0 {
			return
		}
		if report[0] == nil {
			return
		}
		if r == nil {
			return
		}
		report[0](r.Context(), plugin.CallerIdentity{
			Username: GetUsernameFromRequest(r), RemoteAddr: r.RemoteAddr, Surface: audit.Web,
		}, cmd, kind)
	}
	if dispatch == nil {
		reportRefusal(plugin.RefusalKindUnavailable)
		return toolPageData{Error: "Command dispatch not available."}
	}

	// A dispatcher answers structured data, so a tool page renders it the same
	// way the web terminal does: through the configured display default. A tool
	// command carries only the pipes its command declares (`| limit`, `| first`;
	// every input above is validated first), which the dispatcher hands the
	// command, so the helper only supplies the formatter, and the page sends the
	// command as written, stating it renders any chain itself. There is no
	// session format override on this surface.
	_, formatFn, pipeErr := command.ProcessPipesDefaultFormatCheckedWithOptions(cmd, "", command.RenderOptions{Resolve: resolve})
	if pipeErr != "" {
		reportRefusal(plugin.RefusalKindLine)
		var tb textbuf.Buffer
		return toolPageData{Error: tb.Str("pipe error: ").Str(pipeErr).String()}
	}

	username := GetUsernameFromRequest(r)
	rendered, err := dispatch.JSON(r.Context(), plugin.CallerIdentity{
		Username: username, RemoteAddr: r.RemoteAddr, RendersResidualChain: true,
	}, cmd)
	defer rendered.TransportComplete()
	output := rendered.Output
	if err != nil {
		data := toolPageData{Error: err.Error()}
		if operationalPermissionDenied(err) {
			return data
		}
		if output != "" {
			output = formatFn(output)
		}
		var truncated bool
		data.Output, truncated = normalizeOutput(operationalWarningOutput(rendered, output))
		if truncated {
			data.Output += "\n\n[Output truncated at 4 MiB]"
		}
		return data
	}

	cleaned, truncated := normalizeOutput(operationalWarningOutput(rendered, formatFn(output)))
	if truncated {
		cleaned += "\n\n[Output truncated at 4 MiB]"
	}

	// No hand escape. The tool page writes Output into a <pre> through templ,
	// which escapes it once. Escaping here as well rendered &lt; to the
	// operator (AC-5 of spec-web-templ-migration).
	return toolPageData{Output: cleaned}
}
