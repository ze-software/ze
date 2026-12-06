// Design: docs/architecture/core-design.md — ExaBGP bridge command ack
// Overview: bridge.go — bridge runtime
// Related: bridge_muxconn.go — MuxConn wire format parsing
//
// When the `exabgp.api.ack` OS env var is truthy (default true), the bridge
// emits `done\n`, or the reason and `error\n` (WriteError), on the plugin's
// stdin after each dispatched command so the plugin can synchronize on Ze's
// outcome. When false, the bridge stays silent. It is read through env.Get, so every
// spelling ExaBGP accepts reaches it: `exabgp.api.ack`, then `exabgp_api_ack`.

package bridge

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ackEnvKey is the env var the bridge reads at construction time, under any
// spelling env.Get accepts (the dotted one wins, as in ExaBGP). The config
// component registers it and writes it via config.ApplyEnvConfig when the
// operator sets `environment { exabgp { api { ack <bool>; } } }`.
const ackEnvKey = "exabgp.api.ack"

// AckMode is exabgp.api.ack as the bridge currently holds it. `true` means emit
// done/error lines on plugin stdin after each dispatched command. Default is
// true to match ExaBGP's historical behavior.
//
// It is not a constant snapshot: the ExaBGP API lets a script turn acks off and
// on with `disable-ack`, `silence-ack` and `enable-ack`, so Apply moves it.
type AckMode struct {
	enabled bool
}

// AnswerLocal moves the ack state for one local action and writes the ack that
// action still owes, in ONE place. A ping's pong comes first and is written
// whatever the ack state, as ExaBGP writes it with processes.write and only the
// done with answer_done_sync.
//
// The decision cannot be split between a caller and WriteAck. `disable-ack` is
// itself acked and silences what follows, so applying it sets enabled false
// while this command still owes a `done`; a caller that asked apply and then
// called WriteAck got silence, because WriteAck re-read the flag apply had just
// cleared. That is a decision made twice: both halves were right and the answer
// was wrong.
func (m *AckMode) AnswerLocal(pluginW io.Writer, action LocalAction) {
	writePong(pluginW, action)
	if !m.apply(action) {
		return
	}
	// refuse-by-default: guards Bridge.Run -- broken stdin pipe means the ExaBGP script exited; Bridge.Run reaps the child exit
	if _, err := fmt.Fprintln(pluginW, "done"); err != nil { //nolint:errcheck // output
		slog.Debug("bridge ack: write done failed", "error", err)
	}
}

// apply moves the ack state for one local action and answers whether THIS
// command is still acked.
//
// The three words differ only in when the silence starts, and that difference
// is the whole of what api-ack-control and api-silence-ack assert:
// `disable-ack` is acked and silences what follows, `silence-ack` is silent
// immediately, and `enable-ack` resumes and is acked.
func (m *AckMode) apply(action LocalAction) bool {
	switch action {
	case LocalAckEnable:
		m.enabled = true
		return true
	case LocalAckDisableAfter:
		acked := m.enabled
		m.enabled = false
		return acked
	case LocalAckDisableNow:
		m.enabled = false
		return false
	case LocalNone, LocalPing, LocalPingText, LocalAPIVersion, LocalStatus, LocalGroup, LocalShowNeighbor:
		return m.enabled
	default:
		panic("BUG: invalid bridge local action")
	}
}

// NewAckMode reads the env once at bridge construction. Later changes to
// the env var are ignored -- operators reload the daemon to pick them up.
//
// It is exported because the bridge has THREE runners and the ack is owed by
// all of them. Only the standalone MuxConn runner sent one until 2026-09-05, so
// a script driven by the internal or the SDK runner sent its first command,
// waited two seconds for `done`, and gave up: 29 of the 40 ported ExaBGP API
// tests stopped after one frame for that reason alone.
func NewAckMode() AckMode {
	raw := strings.ToLower(strings.TrimSpace(env.Get(ackEnvKey)))
	if raw == "" {
		return AckMode{enabled: true}
	}
	if raw == "false" || raw == "0" || raw == "no" || raw == "off" || raw == "disable" || raw == "disabled" {
		return AckMode{enabled: false}
	}
	return AckMode{enabled: true}
}

// WriteAck emits `done\n` on the plugin's stdin. No-op when ack mode is
// disabled. Write errors are logged but not returned: a broken pipe means
// the plugin exited, which the bridge's wait loop handles independently.
func (m AckMode) WriteAck(pluginW io.Writer) {
	if !m.enabled {
		return
	}
	// refuse-by-default: guards Bridge.Run -- broken stdin pipe means the ExaBGP script exited; Bridge.Run reaps the child exit
	if _, err := fmt.Fprintln(pluginW, "done"); err != nil { //nolint:errcheck // output
		slog.Debug("bridge ack: write done failed", "error", err)
	}
}

// WriteError answers a refused line: the reason, in the form the script's API
// version reads, then the `error` marker. It is ExaBGP's answer_error_sync
// (src/exabgp/reactor/api/processes.py at f9bfb853b), whose _error_detail
// writes "{"error": "<why>"}" to an API 6 helper, "which is JSON only", and the
// `error: <why>` 5.x wrote to an API 4 or undecided one. Both lines are acks,
// so a disabled ack writes neither.
//
// version is the version the script was held to when it wrote the line
// (BatchLine.Version). The reason is newline-stripped and length-bounded, so a
// malformed ze error cannot inject additional framing.
func (m AckMode) WriteError(pluginW io.Writer, version APIVersion, reason string) {
	if !m.enabled {
		return
	}
	var tb textbuf.Buffer
	switch version {
	case APIV6:
		tb.Str(`{"error": `).Str(jsonString(reason)).Str("}\n")
	case APIV4, APIVersionAuto:
		tb.Str("error: ").Str(sanitizeErrorMessage(reason)).Byte('\n')
	case APIVersionUnspecified:
		panic("BUG: a refused line answered with no API version; the runner MUST record BatchLine.Version")
	default:
		panic("BUG: invalid bridge API version")
	}
	tb.Str("error\n")
	// refuse-by-default: guards Bridge.Run -- broken stdin pipe means the ExaBGP script exited; Bridge.Run reaps the child exit
	if _, err := pluginW.Write(tb.Bytes()); err != nil {
		slog.Debug("bridge ack: write error failed", "error", err)
	}
}

// WriteErrorMarker emits the bare `error` line that follows a reply line
// already written, as ExaBGP's answer_error_sync does. Silent when ack mode is
// disabled.
func (m AckMode) WriteErrorMarker(pluginW io.Writer) {
	if !m.enabled {
		return
	}
	// refuse-by-default: guards Bridge.Run -- broken stdin pipe means the ExaBGP script exited; Bridge.Run reaps the child exit
	if _, err := io.WriteString(pluginW, "error\n"); err != nil {
		slog.Debug("bridge ack: write error marker failed", "error", err)
	}
}

const maxAckMessageLen = 512

// sanitizeErrorMessage strips \r and \n and truncates to maxAckMessageLen
// bytes on a rune boundary so the emitted ack cannot contain multi-line
// framing or split a multi-byte UTF-8 sequence.
func sanitizeErrorMessage(msg string) string {
	clean := strings.ReplaceAll(msg, "\n", " ")
	clean = strings.ReplaceAll(clean, "\r", " ")
	if len(clean) <= maxAckMessageLen {
		return clean
	}
	end := maxAckMessageLen
	for end > 0 && !utf8.RuneStart(clean[end]) {
		end--
	}
	return clean[:end]
}
