// Design: docs/architecture/bfd.md -- waiting-listener reporting for VRF-bound management sockets
// Overview: listener.go -- ListenerInputs.Waiting, which drives ReportWaiting
// Related: ../networkinstance/device_fix.go -- MissingDeviceFix, shared with doctor-instance-device

package vrffollow

import (
	"errors"
	"log/slog"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const (
	// CodeListenerInstanceDevice is registered by internal/component/doctor
	// (both diagnostic metadata and event code). Every management listener
	// waiting on an absent VRF device logs and raises its report-bus warning
	// under this code.
	CodeListenerInstanceDevice = "doctor-listener-instance-device"

	// CodeListenUnavailable is registered by internal/component/doctor. A
	// waiting listener blocked by an error other than an absent VRF device
	// (such as address in use or permission refused) reports under this code.
	CodeListenUnavailable = "doctor-listen-unavailable"

	// fixWaitingOther directs the operator to doctor when a waiting listener
	// fails to bind for a reason other than an absent VRF device.
	fixWaitingOther = "ze show doctor"
)

// WaitingReport identifies one VRF-bound management listener whose waiting
// state changed.
type WaitingReport struct {
	// Logger receives one Warn line per waiting cause and one Info line when
	// waiting ends. Nil suppresses logging while still updating the report bus.
	Logger *slog.Logger
	// Source is the report-bus subsystem name (for example "ssh" or "web").
	Source string
	// Service is the human-readable service label that opens log lines (for
	// example "SSH" or "web"). When empty, Source is used.
	Service string
	// Subject uniquely identifies this listener on the report bus (for example
	// a config entry path or "<source> <endpoint>"). When empty, it defaults to
	// "<source> <endpoint>".
	Subject string
	// Endpoint is the listening address and network instance.
	Endpoint vrfnet.Endpoint
}

// ReportWaiting records a waiting-state transition for a listener in a named
// network instance on both the subsystem log and the operational report bus.
// Listener.tell calls the Waiting callback once per distinct cause and once
// with nil when the socket opens again or the listener closes.
//
// When cause is ErrNoDevice, it raises a warning under
// CodeListenerInstanceDevice with networkinstance.MissingDeviceFix so the fix
// always agrees with doctor-instance-device. For any other non-nil cause it
// raises a warning under CodeListenUnavailable with fix "ze show doctor". When
// cause is nil it clears both codes on the report bus. Safe for concurrent use.
func ReportWaiting(w WaitingReport, cause error) {
	instance := w.Endpoint.Device()
	subject := w.Subject
	if subject == "" {
		subject = w.Source + " " + w.Endpoint.String()
	}
	service := w.Service
	if service == "" {
		service = w.Source
	}

	if cause == nil {
		report.ClearWarningInInstance(instance, w.Source, CodeListenerInstanceDevice, subject)
		report.ClearWarningInInstance(instance, w.Source, CodeListenUnavailable, subject)
		if w.Logger != nil {
			w.Logger.Info(service+" listener waits no more", "address", w.Endpoint.String())
		}
		return
	}

	if errors.Is(cause, ErrNoDevice) {
		report.ClearWarningInInstance(instance, w.Source, CodeListenUnavailable, subject)
		fix := networkinstance.MissingDeviceFix()
		var why textbuf.Buffer
		why.Str("does not answer, because VRF device ").Str(instance).
			Str(" does not exist; a listener in a network instance is bound to the VRF device of that instance, and never answers in the main router")
		whyText := why.String()
		var msg textbuf.Buffer
		msg.Str(subject).Str(": ").Str(whyText)
		report.RaiseWarningFixInInstance(instance, w.Source, CodeListenerInstanceDevice, subject,
			report.FitMessage(msg.String()), fix)
		if w.Logger != nil {
			w.Logger.Warn(service+" listener "+whyText,
				"code", CodeListenerInstanceDevice,
				"address", w.Endpoint.String(),
				"network-instance", instance,
				"error", cause,
				"fix", fix)
		}
		return
	}

	report.ClearWarningInInstance(instance, w.Source, CodeListenerInstanceDevice, subject)
	var msg textbuf.Buffer
	msg.Str(subject).Str(": does not answer: ").Err(cause)
	report.RaiseWarningFixInInstance(instance, w.Source, CodeListenUnavailable, subject,
		report.FitMessage(msg.String()), fixWaitingOther)
	if w.Logger != nil {
		w.Logger.Warn(service+" listener does not answer, and Ze opens it when it can",
			"code", CodeListenUnavailable,
			"address", w.Endpoint.String(),
			"error", cause,
			"fix", fixWaitingOther)
	}
}
