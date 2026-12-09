// Design: docs/architecture/doctor-and-health-checks.md -- BMP runtime error reporting and bounded rate-limiting
// Related: register_doctor_codes.go -- doctor event code registrations
// Related: metrics.go -- Prometheus counters for BMP route-inject and sender drops

package bmp

import (
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	bmpWarnWindow         = time.Minute
	receiverInjectWarnCap = 1024
	malformedWarnCap      = 1024
	senderWarnCap         = 256

	bmpMsgKindPeerUp          = "peer-up"
	bmpMsgKindPeerDown        = "peer-down"
	bmpMsgKindRouteMirroring  = "route-mirroring"
	bmpMsgKindRouteMonitoring = "route-monitoring"
	bmpMsgKindLocRIBPeerUp    = "loc-rib-peer-up"
	bmpMsgKindLocRIBRoute     = "loc-rib-route-monitoring"
	bmpMsgKindLocRIBEOR       = "loc-rib-eor"
	bmpMsgKindLocRIBPeerDown  = "loc-rib-peer-down"
	bmpMsgKindDrain           = "drain"
	bmpMsgKindStatistics      = "statistics"

	dropReasonDisconnected  = "disconnected"
	dropReasonQueueOverflow = "queue-overflow"
	dropReasonWriteError    = "write-error"
)

type senderWarnKey struct {
	collector string
	message   string
}

type malformedWarnKey struct {
	remote string
	kind   string
}

// countSenderDrop counts one message a collector session did not take, and
// answers whether the drop is a delivery failure the operator must be told
// about.
//
// A session with no collector connection (errNotConnected) answers false: the
// drop is counted under the "disconnected" reason and not reported, because the
// outage itself is already logged by the session ("bmp: sender connect failed").
// Most of what it misses is re-sent when it connects: primeSender queues a Peer
// Up and the current route snapshot for every established peer and the Loc-RIB
// Peer Up, and onConnected asks for the session's own Loc-RIB dump. A Peer Down
// for a peer that went down meanwhile is owed to no one, since the new session
// never saw that peer up, and the next Statistics Report carries the counters.
// Route Mirroring is NOT re-sent: a mirrored message produced while the
// collector is disconnected is lost, and only its count (message
// "route-mirroring", reason "disconnected") records it. This is what keeps a
// start with `loc-rib true` quiet: the first dump runs before any collector has
// connected. Every other drop answers true and is reported.
func countSenderDrop(collector, message string, err error) bool {
	reason := senderDropReason(err)
	incMessageDropMetric(collector, message, reason)
	return reason != dropReasonDisconnected
}

func senderDropReason(err error) string {
	if errors.Is(err, errNotConnected) {
		return dropReasonDisconnected
	}
	if errors.Is(err, errQueueOverflow) {
		return dropReasonQueueOverflow
	}
	return dropReasonWriteError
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

func allowBoundedWarn[K comparable](m map[K]time.Time, key K, limit int, now time.Time) bool {
	if last, ok := m[key]; ok {
		if now.Sub(last) < bmpWarnWindow {
			return false
		}
	}
	if _, exists := m[key]; !exists {
		if len(m) >= limit {
			for k, ts := range m {
				if now.Sub(ts) >= bmpWarnWindow {
					delete(m, k)
				}
			}
			if len(m) >= limit {
				var oldestKey K
				var oldestTime time.Time
				first := true
				for k, ts := range m {
					if first || ts.Before(oldestTime) {
						oldestKey = k
						oldestTime = ts
						first = false
					}
				}
				delete(m, oldestKey)
			}
		}
	}
	m[key] = now
	return true
}

func (bp *BMPPlugin) allowReceiverInjectWarn(peerKey string) bool {
	bp.warnMu.Lock()
	defer bp.warnMu.Unlock()
	if bp.receiverInjectWarned == nil {
		bp.receiverInjectWarned = make(map[string]time.Time)
	}
	return allowBoundedWarn(bp.receiverInjectWarned, peerKey, receiverInjectWarnCap, time.Now())
}

func (bp *BMPPlugin) pruneReceiverInjectWarnPeer(peerKey string) {
	bp.warnMu.Lock()
	delete(bp.receiverInjectWarned, peerKey)
	bp.warnMu.Unlock()
}

func (bp *BMPPlugin) pruneReceiverInjectWarnRouter(remote string) {
	prefix := remote + ":"
	bp.warnMu.Lock()
	for k := range bp.receiverInjectWarned {
		if strings.HasPrefix(k, prefix) {
			delete(bp.receiverInjectWarned, k)
		}
	}
	bp.warnMu.Unlock()
}

func (bp *BMPPlugin) allowSenderDeliveryWarn(collector, message string) bool {
	bp.warnMu.Lock()
	defer bp.warnMu.Unlock()
	if bp.senderDeliveryWarned == nil {
		bp.senderDeliveryWarned = make(map[senderWarnKey]time.Time)
	}
	return allowBoundedWarn(bp.senderDeliveryWarned, senderWarnKey{collector: collector, message: message}, senderWarnCap, time.Now())
}

func (bp *BMPPlugin) pruneSenderDeliveryWarn(collector string) {
	bp.warnMu.Lock()
	for k := range bp.senderDeliveryWarned {
		if k.collector == collector {
			delete(bp.senderDeliveryWarned, k)
		}
	}
	bp.warnMu.Unlock()
}

func (bp *BMPPlugin) clearSenderDeliveryWarn() {
	bp.warnMu.Lock()
	clear(bp.senderDeliveryWarned)
	bp.warnMu.Unlock()
}

func (bp *BMPPlugin) issueQueue() *issuequeue.Queue {
	if bp.awaitingHandshake.Load() {
		return nil
	}
	if q := bp.runtimeIssues.Load(); q != nil {
		return q
	}
	return bp.issues
}

func (bp *BMPPlugin) reportReceiverRIBSyncFailure(subject, operation, trigger string, err error) {
	if bp.isStopping() {
		return
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP receiver failed to ").Str(operation).Str(" for ").Str(subject).
		Str(" during ").Str(trigger).
		Str("; the BMP RIB view may lag or keep stale routes. Cause: ").Str(err.Error())
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subj := fitReportText(subject, rpc.ReportSubjectMax)

	failed := func(reportErr error) {
		logger().Warn("BMP receiver could not deliver RIB sync failure report to the daemon; check daemon health",
			"code", codeDoctorBMPRIBSyncFailed,
			"subject", subject,
			"operation", operation,
			"error", reportErr,
			"fix", fixShowBMPPeers,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPRIBSyncFailed, subj, msg, fixShowBMPPeers, failed)
	logger().Warn("BMP receiver failed to sync monitored routes with the BGP RIB; the BMP RIB view may lag or keep stale routes",
		"code", codeDoctorBMPRIBSyncFailed,
		"subject", subject,
		"operation", operation,
		"trigger", trigger,
		"error", err,
		"fix", fixShowBMPPeers,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) reportReceiverSessionError(remote string, msgType uint8, err error) {
	if bp.isStopping() {
		return
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP receiver failed to read message body (type ").Uint8(msgType).
		Str(") from router ").Str(remote).
		Str("; closing session and withdrawing its routes. Cause: ").Str(err.Error())
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subj := fitReportText(remote, rpc.ReportSubjectMax)

	failed := func(reportErr error) {
		logger().Warn("BMP receiver could not deliver session read failure report to the daemon; check daemon health",
			"code", codeDoctorBMPReceiverSessionError,
			"remote", remote,
			"error", reportErr,
			"fix", fixShowBMPSessions,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPReceiverSessionError, subj, msg, fixShowBMPSessions, failed)
	logger().Warn("BMP receiver failed to read message body from monitored router; closing session",
		"code", codeDoctorBMPReceiverSessionError,
		"remote", remote,
		"msg-type", msgType,
		"error", err,
		"fix", fixShowBMPSessions,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) allowMalformedWarn(remote, kind string) bool {
	bp.warnMu.Lock()
	defer bp.warnMu.Unlock()
	if bp.malformedWarned == nil {
		bp.malformedWarned = make(map[malformedWarnKey]time.Time)
	}
	return allowBoundedWarn(bp.malformedWarned, malformedWarnKey{remote: remote, kind: kind}, malformedWarnCap, time.Now())
}

func (bp *BMPPlugin) pruneMalformedWarnRouter(remote string) {
	bp.warnMu.Lock()
	for k := range bp.malformedWarned {
		if k.remote == remote {
			delete(bp.malformedWarned, k)
		}
	}
	bp.warnMu.Unlock()
}

// reportMalformedMessage reports a message from a monitored router that was
// dropped because it is malformed.
func (bp *BMPPlugin) reportMalformedMessage(remote, kind, detail string) {
	bp.reportMalformedData(remote, kind, detail, "the message was dropped")
}

// reportDiscardedAttribute reports a monitored UPDATE that carried an attribute
// RFC 6793 Section 6 discards: the route still reaches the RIB, without that
// attribute, so the report names the attribute's loss, not a dropped message.
func (bp *BMPPlugin) reportDiscardedAttribute(remote, kind, detail string) {
	bp.reportMalformedData(remote, kind, detail, "the route was kept without that attribute")
}

// reportMalformedData raises and logs malformed data from a monitored router
// under codeDoctorBMPMalformedMessage, at most once per router and kind in each
// bmpWarnWindow. outcome says what the receiver did with the data.
func (bp *BMPPlugin) reportMalformedData(remote, kind, detail, outcome string) {
	if bp.isStopping() {
		return
	}
	if !bp.allowMalformedWarn(remote, kind) {
		return
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("Monitored router ").Str(remote).Str(" sent malformed BMP data (").Str(detail).
		Str("); ").Str(outcome).Byte('.')
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subj := fitReportText(remote, rpc.ReportSubjectMax)

	failed := func(reportErr error) {
		logger().Warn("BMP receiver could not deliver malformed-message report to the daemon; check daemon health",
			"code", codeDoctorBMPMalformedMessage,
			"remote", remote,
			"error", reportErr,
			"fix", fixShowBMPSessions,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPMalformedMessage, subj, msg, fixShowBMPSessions, failed)
	logger().Warn("bmp: malformed message from monitored router",
		"code", codeDoctorBMPMalformedMessage,
		"remote", remote,
		"detail", detail,
		"outcome", outcome,
		"fix", fixShowBMPSessions,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) reportCollectorSlow(collector string, queuedBytes, limitBytes, messageBytes int) {
	if bp.isStopping() {
		return
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP collector ").Str(collector).
		Str(" is not reading its stream fast enough (").Int(int64(queuedBytes)).Str(" bytes queued against ").
		Int(int64(limitBytes)).Str("-byte limit, next message ").Int(int64(messageBytes)).
		Str(" bytes); resetting collector session for a full re-dump.")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subj := fitReportText(collector, rpc.ReportSubjectMax)

	failed := func(reportErr error) {
		logger().Warn("BMP sender could not deliver slow-collector report to the daemon; check daemon health",
			"code", codeDoctorBMPCollectorSlow,
			"collector", collector,
			"error", reportErr,
			"fix", fixShowBMPCollectors,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPCollectorSlow, subj, msg, fixShowBMPCollectors, failed)
	logger().Error("bmp: collector connection stalled, resetting session",
		"code", codeDoctorBMPCollectorSlow,
		"collector", collector,
		"queued-bytes", queuedBytes,
		"limit-bytes", limitBytes,
		"message-bytes", messageBytes,
		"fix", fixShowBMPCollectors,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) reportLocRIBEncodeFailure(fam family.Family, prefix netip.Prefix, err error) {
	if bp.isStopping() {
		return
	}
	prefixText := prefix.String()
	var subjBuf textbuf.Buffer
	subjBuf.Str(fam.String()).Byte('/').Str(prefixText)
	subj := fitReportText(subjBuf.String(), rpc.ReportSubjectMax)

	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP Loc-RIB route monitoring for ").Str(fam.String()).Byte(' ').Str(prefixText).
		Str(" was not sent because the best change could not be encoded: ").Str(err.Error())
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)

	failed := func(reportErr error) {
		logger().Warn("BMP sender could not deliver Loc-RIB encode failure report to the daemon; check daemon health",
			"code", codeDoctorBMPLocRIBInert,
			"family", fam.String(),
			"prefix", prefixText,
			"error", reportErr,
			"fix", fixShowBGPRIBBest,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPLocRIBInert, subj, msg, fixShowBGPRIBBest, failed)
	logger().Warn("bmp: loc-rib route monitoring for one best change not sent; run `ze show bgp rib | best` to read the route",
		"code", codeDoctorBMPLocRIBInert,
		"family", fam.String(),
		"prefix", prefix,
		"error", err,
		"fix", fixShowBGPRIBBest,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) reportReplayRequestEmitFailure(collector string, err error) {
	if bp.isStopping() {
		return
	}
	subject := collector
	if subject == "" {
		subject = "loc-rib"
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP could not emit replay-request event to bgp-rib")
	if collector != "" {
		msgBuf.Str(" for collector ").Str(collector)
	}
	msgBuf.Str(", so BMP Loc-RIB collectors may diverge from the BGP RIB until reconnect. Cause: ").Str(err.Error())
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subj := fitReportText(subject, rpc.ReportSubjectMax)

	failed := func(reportErr error) {
		logger().Warn("BMP sender could not deliver replay-request emit failure report to the daemon; check daemon health",
			"code", codeDoctorBGPRIBEventNotEmitted,
			"collector", subject,
			"error", reportErr,
			"fix", fixShowBMPCollectors,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBGPRIBEventNotEmitted, subj, msg, fixShowBMPCollectors, failed)
	logger().Warn("bmp: loc-rib replay-request emit failed",
		"code", codeDoctorBGPRIBEventNotEmitted,
		"collector", subject,
		"error", err,
		"fix", fixShowBMPCollectors,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) reportPeerNotReported(peer, what, reason string) {
	if bp.isStopping() {
		return
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP ").Str(what).Str(" was not sent for Established BGP peer ").Str(peer).
		Str(" (").Str(reason).Str("), so collectors lack complete monitoring state for this peer.")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)
	subj := fitReportText(peer, rpc.ReportSubjectMax)

	failed := func(reportErr error) {
		logger().Warn("BMP sender could not deliver peer-not-reported issue to the daemon; check daemon health",
			"code", codeDoctorBMPPeerNotReported,
			"peer", peer,
			"error", reportErr,
			"fix", fixShowBMPPeers,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPPeerNotReported, subj, msg, fixShowBMPPeers, failed)
	logger().Warn("bmp: peer not reported to collectors",
		"code", codeDoctorBMPPeerNotReported,
		"peer", peer,
		"message", what,
		"reason", reason,
		"fix", fixShowBMPPeers,
		issuequeue.Outcome(reportErr),
	)
}

func (bp *BMPPlugin) reportSenderWriteFailure(collector, message string, err error) {
	if bp.isStopping() {
		return
	}
	if !countSenderDrop(collector, message, err) {
		return
	}
	reason := senderDropReason(err)
	if !bp.allowSenderDeliveryWarn(collector, message) {
		return
	}

	var subjBuf textbuf.Buffer
	subjBuf.Str(collector).Byte('/').Str(message)
	subject := fitReportText(subjBuf.String(), rpc.ReportSubjectMax)

	var msgBuf textbuf.Buffer
	msgBuf.Str("BMP sender could not deliver ").Str(message).
		Str(" to collector ").Str(collector).
		Str(" (").Str(reason).
		Str("); collector visibility may lag until the session recovers. Cause: ").Str(err.Error())
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)

	failed := func(reportErr error) {
		logger().Warn("BMP sender could not deliver failure report to the daemon; check daemon health",
			"code", codeDoctorBMPSenderDeliveryFailed,
			"collector", collector,
			"message", message,
			"error", reportErr,
			"fix", fixShowBMPCollectors,
		)
	}
	reportErr := bp.issueQueue().RaiseError(codeDoctorBMPSenderDeliveryFailed, subject, msg, fixShowBMPCollectors, failed)
	logger().Warn("BMP sender could not deliver monitoring message to collector; collector visibility may lag",
		"code", codeDoctorBMPSenderDeliveryFailed,
		"collector", collector,
		"message", message,
		"reason", reason,
		"error", err,
		"fix", fixShowBMPCollectors,
		issuequeue.Outcome(reportErr),
	)
}
