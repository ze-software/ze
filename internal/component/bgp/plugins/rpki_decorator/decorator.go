// Design: docs/architecture/api/process-protocol.md -- SDK Union event correlation and update-rpki event emission
// Detail: merge.go -- JSON merge logic for UPDATE + RPKI events.

// Package rpki_decorator provides the bgp-rpki-decorator plugin.
// It subscribes to UPDATE and RPKI events, correlates them via the SDK Union helper,
// and emits merged "update-rpki" events for downstream consumers.
package rpki_decorator

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// unionTimeout is the maximum time to wait for the secondary (rpki) event
// before delivering the primary (update) alone.
const unionTimeout = 2 * time.Second

// eventTypeUpdateRPKI is the event type produced by this decorator.
const eventTypeUpdateRPKI = "update-rpki"

const (
	// codeDoctorRPKIVerdictUndelivered is registered by bgp-rpki (our
	// dependency) and raised when emitting a decorated update-rpki event fails
	// (AC-67).
	codeDoctorRPKIVerdictUndelivered = "doctor-rpki-verdict-undelivered"
	fixShowDoctor                    = "ze show doctor"
)

// runDecorator runs the bgp-rpki-decorator plugin using the SDK RPC protocol.
func runDecorator(conn net.Conn) int {
	logger().Debug("bgp-rpki-decorator plugin starting")

	p := sdk.NewWithConn("bgp-rpki-decorator", conn)
	defer func() { _ = p.Close() }()

	var (
		initialized bool
		issues      *issuequeue.Queue
		u           *sdk.Union
	)
	defer func() {
		if !initialized {
			return
		}
		if u != nil {
			u.Stop()
		}
		if issues != nil {
			issues.Stop()
		}
	}()

	p.OnConfigure(func(_ []sdk.ConfigSection) error {
		if initialized {
			return nil
		}
		initialized = true
		issues = issuequeue.Start(p)
		// Union correlates UPDATE (primary) with RPKI (secondary) events per
		// (network-instance, peer, msg-id).
		u = newDecoratorUnion(func(networkInstance, peerAddr, merged string) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := p.EmitEventInInstance(ctx, networkInstance, "bgp", eventTypeUpdateRPKI, "received", peerAddr, merged)
			if err != nil {
				reportDecoratorEmitFailed(issues, peerAddr, err)
			}
		})
		return nil
	})

	p.OnEvent(func(jsonStr string) error {
		if u == nil {
			return nil
		}
		feedDecoratorEvent(u, jsonStr)
		return nil
	})

	p.SetEventFormat("full")

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Sends:    rpkiDecoratorSends(),
		Receives: rpkiDecoratorReceives(),
	})
	if err != nil {
		logger().Error("bgp-rpki-decorator plugin failed", "error", err)
		return 1
	}

	return 0
}

// reportDecoratorEmitFailed logs the emit failure tagged with
// codeDoctorRPKIVerdictUndelivered and raises a transient error event stating
// downstream subscribers miss validation state (AC-67).
func reportDecoratorEmitFailed(issues *issuequeue.Queue, peerAddr string, err error) {
	subject := "emit-update-rpki"
	if peerAddr != "" {
		subject = "emit-update-rpki/" + peerAddr
	}
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)

	var tb textbuf.Buffer
	tb.Str("rpki-decorator: failed to emit decorated update-rpki event")
	if peerAddr != "" {
		tb.Str(" for peer ").Str(peerAddr)
	}
	tb.Str(" (").Err(err).Str("); subscribers miss validation state")
	msg := fitReportText(tb.String(), rpc.ReportMessageMax)

	reportErr := issues.RaiseError(codeDoctorRPKIVerdictUndelivered, boundedSubject, msg, fixShowDoctor, func(cbErr error) {
		logger().Warn("rpki-decorator: failed to report undelivered event to daemon",
			"code", codeDoctorRPKIVerdictUndelivered,
			"fix", fixShowDoctor,
			"peer", peerAddr,
			"error", cbErr)
	})
	logger().Warn("rpki-decorator: emit event failed",
		"code", codeDoctorRPKIVerdictUndelivered,
		"peer", peerAddr,
		"error", err,
		issuequeue.Outcome(reportErr))
}

func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

const defaultNetworkInstance = "default"

// normalizeNetworkInstance maps "" and "default" to canonical "" so default-instance
// events share one union key and omit network-instance on emit.
func normalizeNetworkInstance(instance string) string {
	if instance == defaultNetworkInstance {
		return ""
	}
	return instance
}

// newDecoratorUnion creates the UPDATE + RPKI correlation union and invokes emit
// with the primary event's normalized network-instance, peer address, and merged JSON.
func newDecoratorUnion(emit func(networkInstance, peerAddr, merged string)) *sdk.Union {
	return sdk.NewUnion("update", "rpki", unionTimeout, func(primary, secondary string) {
		merged := mergeUpdateRPKI(primary, secondary)
		if merged == "" {
			logger().Debug("rpki-decorator: merge returned empty, skipping emit")
			return
		}
		networkInstance, peerAddr := extractEventRouting(primary)
		emit(networkInstance, peerAddr, merged)
	})
}

// feedDecoratorEvent parses event metadata and feeds it into u scoped by
// (network-instance, peer, msg-id).
func feedDecoratorEvent(u *sdk.Union, jsonStr string) {
	networkInstance, eventType, peer, msgID := parseEventMeta(jsonStr)
	if eventType == "" {
		logger().Debug("rpki-decorator: skipping unparseable or missing-type event")
		return
	}
	if peer == "" {
		logger().Debug("rpki-decorator: skipping event without peer address")
		return
	}
	if msgID == 0 {
		logger().Debug("rpki-decorator: skipping zero-ID event")
		return
	}
	u.OnEventInInstance(networkInstance, eventType, peer, msgID, jsonStr)
}

// extractEventRouting extracts the normalized network-instance and peer address
// from a JSON event for EmitEventInInstance routing.
func extractEventRouting(jsonStr string) (networkInstance, peerAddr string) {
	var envelope struct {
		BGP struct {
			NetworkInstance string `json:"network-instance"`
			Peer            struct {
				Remote struct {
					Address string `json:"address"`
				} `json:"remote"`
			} `json:"peer"`
		} `json:"bgp"`
	}
	// refuse-by-default: guards runDecorator -- routing metadata is optional for emit-event; an unparseable envelope falls back to empty instance and peer
	if err := json.Unmarshal([]byte(jsonStr), &envelope); err != nil {
		return "", ""
	}
	return normalizeNetworkInstance(envelope.BGP.NetworkInstance), envelope.BGP.Peer.Remote.Address
}

// parseEventMeta extracts normalized network-instance, event type, peer address,
// and message ID from a JSON event string.
// Uses json.Unmarshal for safety. Returns zero values on failure.
func parseEventMeta(jsonStr string) (networkInstance, eventType, peerAddr string, msgID uint64) {
	var envelope struct {
		BGP struct {
			NetworkInstance string `json:"network-instance"`
			Peer            struct {
				Remote struct {
					Address string `json:"address"`
				} `json:"remote"`
			} `json:"peer"`
			Message struct {
				ID   uint64 `json:"id"`
				Type string `json:"type"`
			} `json:"message"`
		} `json:"bgp"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &envelope); err != nil {
		return "", "", "", 0
	}
	return normalizeNetworkInstance(envelope.BGP.NetworkInstance),
		envelope.BGP.Message.Type,
		envelope.BGP.Peer.Remote.Address,
		envelope.BGP.Message.ID
}
