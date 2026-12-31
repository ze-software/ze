// Design: docs/architecture/anomaly/anomaly-2-shape.md -- show anomaly-shape responder status
//
// The responder runs in-process, so the show handler reads its live status
// (mode, armed sources) from the process-global responder.

package shape

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowAnomalyShape = "show anomaly shape"

// Keys of the answer of `show anomaly shape`.
const (
	fieldArmed       = "armed"
	fieldEnabled     = "enabled"
	fieldUnconfirmed = "unconfirmed"
	fieldWithdrawing = "withdrawing"
	fieldRefused     = "refused"
)

func init() {
	command.RegisterShape([]string{cmdShowAnomalyShape}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowAnomalyShape}, command.ColumnOrder{
		fieldEnabled, fieldArmed,
	})
	command.RegisterAddressFields([]string{cmdShowAnomalyShape}, fieldArmed, fieldUnconfirmed, fieldWithdrawing, fieldRefused)

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-anomaly:show-shape",
			Handler:    handleShowAnomalyShape,
		},
	)
}

// handleShowAnomalyShape reports the responder and its sources. "armed" lists the
// sources whose rule the kernel confirmed. A rule it did not confirm is under
// "unconfirmed", a removal it did not confirm under "withdrawing", the sources whose
// rule the firewall refused under "refused", and the reason under "error". Each is
// absent when there is none. After the configuration is deleted, "enabled" is false, and the other keys
// stay only while a removal was not confirmed.
func handleShowAnomalyShape(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	unconfigured := &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldEnabled: false, fieldArmed: []string{}},
	}
	r := loadGlobalResponder()
	if r == nil {
		return unconfigured, nil
	}
	st := r.statusSnapshot()
	if st.Retired && len(st.Withdrawing) == 0 {
		return unconfigured, nil
	}
	data := plugin.Map{
		fieldEnabled:    !st.Retired,
		fieldMode:       st.Mode,
		fieldAction:     st.Action,
		fieldKillSwitch: st.Killed,
		"armed-count":   len(st.ArmedList),
		fieldArmed:      st.ArmedList,
	}
	if len(st.Unconfirmed) > 0 {
		data[fieldUnconfirmed] = st.Unconfirmed
	}
	if len(st.Withdrawing) > 0 {
		data[fieldWithdrawing] = st.Withdrawing
	}
	if len(st.Refused) > 0 {
		data[fieldRefused] = st.Refused
	}
	if st.Failure != nil {
		data["error"] = st.Failure.Error()
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
}
