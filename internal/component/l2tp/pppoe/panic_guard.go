// Design: docs/guide/monitoring.md -- the pppoe rows of the contained-panic table
// RFC: standards/rfc/short/rfc2516.md -- the PADT a contained admission panic sends
// Related: subsystem.go -- discoveryReader, which dispatches each frame through dispatchDiscovery
// Related: server.go -- handlePADR, which records the session it is admitting
// Related: drain.go -- callPPPoEAuthHandler and callPPPoEPoolHandler, the handler tasks

package pppoe

import (
	"log/slog"
	"net"
	"strconv"
	"sync"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// pppoePanicTasks is the PPPoE subsystem's panic boundary: one taskguard.Guard
// and each task it guards, declared once. A contained panic is logged, counted
// in ze_task_panics_total{component="pppoe",task} and crash-recorded by the
// guard.
type pppoePanicTasks struct {
	guard *taskguard.Guard
	// discovery is one discovery frame, parsed and handled on the discovery
	// reader goroutine: its panic ends the session that frame was admitting
	// (endAdmissionAfterPanic), and the reader goes on to the next frame.
	discovery taskguard.Task
	// auth is one call of the subscriber auth handler: its panic refuses that
	// session's authentication.
	auth taskguard.Task
	// pool is one call of the subscriber pool handler: its panic refuses that
	// session's address request.
	pool taskguard.Task
}

// newPPPoEPanicTasks declares the PPPoE tasks on a guard that logs to log.
func newPPPoEPanicTasks(log *slog.Logger) *pppoePanicTasks {
	guard := taskguard.New(SubsystemName, log)
	return &pppoePanicTasks{
		guard:     guard,
		discovery: guard.Task("discovery", "the session this frame was admitting ends; the host starts discovery again, and other hosts and sessions are unaffected"),
		auth:      guard.Task("auth-handler", "this session's authentication is refused; the subscriber's PPP retries it, and other sessions are unaffected"),
		pool:      guard.Task("pool-handler", "this session's address request is refused; the subscriber's PPP retries it, and other sessions are unaffected"),
	}
}

// pppoePanics answers the PPPoE panic boundary. It is built on first use, so
// the guard's logger is resolved after the log levels are configured. A test
// MAY replace it to read the guard's log line, and MUST restore it.
var pppoePanics = sync.OnceValue(func() *pppoePanicTasks {
	return newPPPoEPanicTasks(slogutil.Logger(SubsystemName))
})

// admission is the session a PADR in dispatch is admitting. handlePADR writes
// it once the session is in the table and marks padsSent as it sends PADS.
// The table retains any unused lease until preparation or local PPP takes it.
// Only the discovery reader goroutine touches this admission marker.
type admission struct {
	session  *Session
	padsSent bool
}

// dispatchDiscovery parses one discovery frame and hands it to its interface's
// server. It is the discovery task's panic boundary: a panic in the parse or
// the handler is contained here, so the reader keeps serving every other host.
// frame MUST NOT be retained past this call.
func (s *Subsystem) dispatchDiscovery(srv *InterfaceServer, frame []byte) {
	srv.admitting = admission{}
	var code byte
	var source net.HardwareAddr
	describe := func() taskguard.Context {
		unit := "discovery frame on " + srv.ifName
		if source != nil {
			unit += " from " + source.String()
		}
		ctx := taskguard.Context{Unit: unit}
		if code != 0 {
			ctx.MessageType = "discovery code " + strconv.Itoa(int(code))
		}
		return ctx
	}
	defer pppoePanics().discovery.Contain(describe, func(*taskguard.Panic) { srv.endAdmissionAfterPanic() })

	pkt, parseErr := ParseDiscovery(frame)
	// refuse-by-default: guards HandleDiscovery -- malformed L2 discovery frames are counted in ze_pppoe_discovery_parse_errors_total and discarded before HandleDiscovery without per-frame Warn logs.
	if parseErr != nil {
		countDiscoveryParseError()
		s.logger.Debug("pppoe: parse error", "interface", srv.ifName, "error", parseErr)
		return
	}
	code = pkt.Code
	source = net.HardwareAddr(pkt.SrcMAC[:])
	srv.HandleDiscovery(&pkt)
}

// describeHandlerCall names the unit a contained handler panic ended: the
// session the auth or pool request belongs to, by its canonical subscriber ID.
// That ID carries the full access index; the request's 16-bit TunnelID label
// is only the index's low 16 bits, so it cannot name the access.
func describeHandlerCall(subscriberID string) func() taskguard.Context {
	return func() taskguard.Context {
		return taskguard.Context{Unit: "subscriber " + subscriberID}
	}
}

// endAdmissionAfterPanic ends the session a contained discovery panic was
// admitting. The panicking frame may have left it half set up, with a socket
// bound or a PPP session queued, so it cannot continue.
//
// Before the PADS the host holds no session: Ze removes the entry and frees its
// SESSION_ID, and the host's own discovery timeout starts it again. After the
// PADS the host believes the session exists, so Ze tells it the session ended,
// since PPP on a session Ze never finished setting up cannot carry an LCP
// Terminate.
//
// RFC 2516 Section 5.5: "This packet may be sent anytime after a session is
// established to indicate that a PPPoE session has been terminated." and "A PPP
// peer SHOULD use the PPP protocol itself to bring down a PPPoE session, but the
// PADT MAY be used when PPP can not be used."
//
// A panic on a frame that admitted nothing (a PADI, a PADT, a parse) has no
// session to end: that frame is dropped, as a malformed one is.
func (s *InterfaceServer) endAdmissionAfterPanic() {
	admitted := s.admitting
	if admitted.session == nil {
		return
	}
	if !admitted.padsSent {
		s.closeAdmitted(admitted.session)
		return
	}
	owner := s.sessions.admissionControl(admitted.session)
	s.closeTransport(owner.opened)
	s.stopPPPAdmission(owner.attempt)
	// RFC 2516 Section 5.5
	s.handleSessionDown(admitted.session)
}
