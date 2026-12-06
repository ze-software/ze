// Design: docs/architecture/mpls/mpls-kernel.md -- a label entry no writer installed
// Related: doctor.go -- CodeDoctorNoWriter and its explanation

package mplsfib

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
)

// init registers the explanation of CodeDoctorNoWriter, so `ze show diagnostic`
// describes the code every label source's doctor check reports, and registers
// the label-binding bus messages for internal and forked plugins.
func init() {
	if err := diagnostic.Register(noWriterCodeMeta); err != nil {
		panic("BUG: mplsfib: doctor code registration refused: " + err.Error())
	}
	if err := events.RegisterMessage(Namespace, EventLabelBinding); err != nil {
		panic("BUG: mplsfib: register label-binding message: " + err.Error())
	}
	if err := events.RegisterMessage(Namespace, EventBindingReplayRequest); err != nil {
		panic("BUG: mplsfib: register binding-replay-request message: " + err.Error())
	}
}
