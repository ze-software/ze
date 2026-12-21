// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/rsvpte.

package rsvpte

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	codeDoctorRSVPTERawsockUnavailable = "doctor-rsvpte-rawsock-unavailable"
	codeDoctorRSVPTERouterIDRestart    = "doctor-rsvpte-router-id-restart"
	routerIDRestartCheckName           = "rsvp-te-router-id"

	codeDoctorRSVPTETTLExhausted        = "doctor-rsvpte-ttl-exhausted"
	codeDoctorRSVPTEAddressLookupFailed = "doctor-rsvpte-address-lookup-failed"
	droppedMessagesCheckName            = "rsvp-te-dropped-messages"
)

var routerIDRestartCheckDecl = rpc.DoctorCheckDecl{
	Name:  routerIDRestartCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeDoctorRSVPTERouterIDRestart},
}

// droppedMessagesCheckDecl declares the check droppedMessages.findings answers.
var droppedMessagesCheckDecl = rpc.DoctorCheckDecl{
	Name:  droppedMessagesCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeDoctorRSVPTETTLExhausted, codeDoctorRSVPTEAddressLookupFailed},
}

// doctorEventCodes are the codes this package raises on the report bus. The
// daemon refuses a raise whose code is not registered as an event code.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorRSVPTETTLExhausted},
	{Code: codeDoctorRSVPTEAddressLookupFailed},
}

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorRSVPTERawsockUnavailable,
		Title:       "RSVP-TE raw IP socket unavailable",
		Description: "RSVP-TE is configured but a raw IP socket for protocol 46 (RFC 2205) cannot be opened. This requires CAP_NET_RAW or root; without it RSVP-TE cannot send or receive PATH/RESV messages.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-rsvpte-rawsock-unavailable"},
	},
	{
		Code:        codeDoctorRSVPTERouterIDRestart,
		Title:       "RSVP-TE router-id change requires restart",
		Description: "A live reload changed rsvp-te router-id while the RSVP-TE engine is running. To avoid split-brain LSP signaling state, Ze keeps the running router-id until the daemon restarts.",
		Examples:    []string{"ze show doctor", "ze show diagnostic doctor-rsvpte-router-id-restart", "ze request restart"},
	},
	{
		Code:        codeDoctorRSVPTETTLExhausted,
		Title:       "RSVP-TE message dropped in transit: its IP TTL ran out",
		Description: "A PATH, PathTear or ResvConf for another router reached this one with an IP TTL of zero or one, so Ze dropped it (RFC 792). The path from the sender is longer than the TTL the sender gave the message, or the route to the destination loops. An LSP that depends on the message does not come up, or times out. Run ze show traceroute <destination> with the destination the finding names. If a router appears twice, correct the routes that send the traffic back. If none does, raise the TTL of RSVP messages on the sender, or give the tunnel a shorter path. Ze raises at most one event in ten minutes, and the finding counts every dropped message.",
		Examples:    []string{"ze show doctor", "ze show errors", "ze show diagnostic doctor-rsvpte-ttl-exhausted"},
	},
	{
		Code:        codeDoctorRSVPTEAddressLookupFailed,
		Title:       "RSVP-TE message dropped: this router's addresses could not be read",
		Description: "RSVP-TE reads this router's interface addresses to tell a message for this router from one in transit. The read failed, so Ze dropped the message. The finding carries the cause. The sender's next refresh sets the state up again if the read then works; otherwise the LSP times out. If the cause is \"table still changing\", addresses or interfaces are being changed all the time: run ze show interface and stop what changes them. For any other cause, run ze show interface: if it fails too, Linux does not answer Ze, and ze request restart opens the connection to it again.",
		Examples:    []string{"ze show doctor", "ze show errors", "ze show diagnostic doctor-rsvpte-address-lookup-failed"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: rsvpte: doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: rsvpte: doctor event code registration refused: " + err.Error())
		}
	}
}
