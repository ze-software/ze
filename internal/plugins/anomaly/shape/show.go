// Design: docs/architecture/anomaly/anomaly-2-shape.md -- show anomaly-shape responder status
//
// The responder runs in-process, so the show handler reads its live status
// (mode, armed sources) from the process-global responder.

package shape

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const cmdShowAnomalyShape = "show anomaly shape"

// Keys of the answer of `show anomaly shape`.
const (
	fieldArmed   = "armed"
	fieldEnabled = "enabled"
)

func init() {
	command.RegisterShape([]string{cmdShowAnomalyShape}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowAnomalyShape}, command.ColumnOrder{
		fieldEnabled, fieldArmed,
	})
	command.RegisterAddressFields([]string{cmdShowAnomalyShape}, fieldArmed)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-anomaly:show-shape",
			Handler:    handleShowAnomalyShape,
		},
	)
}

func handleShowAnomalyShape(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	r := loadGlobalResponder()
	if r == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldEnabled: false, fieldArmed: []string{}},
		}, nil
	}
	st := r.statusSnapshot()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldEnabled:  true,
			"mode":        st.Mode,
			"action":      st.Action,
			"kill-switch": st.Killed,
			"armed-count": len(st.ArmedList),
			fieldArmed:    st.ArmedList,
		},
	}, nil
}
