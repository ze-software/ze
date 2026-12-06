// Design: docs/architecture/api/process-protocol.md -- runtime exit disposition RPC
// Related: types.go -- engine RPC method constants
// Related: ../sdk/sdk_exit_disposition.go -- SDK helper sending set-exit-disposition

package rpc

import "fmt"

// MethodSetExitDisposition states what happens to routes originated by the
// calling process incarnation when it exits. An operator-written on-exit leaf
// overrides this runtime statement.
const MethodSetExitDisposition = "ze-plugin-engine:set-exit-disposition"

// ExitDispositionKeep and ExitDispositionWithdraw are the wire values accepted
// by MethodSetExitDisposition.
const (
	ExitDispositionKeep     = "keep"
	ExitDispositionWithdraw = "withdraw"
)

// SetExitDispositionInput is the payload for MethodSetExitDisposition.
type SetExitDispositionInput struct {
	Disposition string `json:"disposition"`
}

// Validate checks that Disposition is either ExitDispositionKeep or
// ExitDispositionWithdraw.
func (in SetExitDispositionInput) Validate() error {
	switch in.Disposition {
	case ExitDispositionKeep, ExitDispositionWithdraw:
		return nil
	default:
		return fmt.Errorf("set-exit-disposition: disposition %q must be %q or %q",
			in.Disposition, ExitDispositionKeep, ExitDispositionWithdraw)
	}
}
