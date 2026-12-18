// Design: docs/architecture/cli/error-surface.md -- the operator error a command answers on a daemon that runs no BGP
// Related: types.go -- OperatorErrorResponse, which carries this refusal into a command answer
// Related: coordinator.go -- Coordinator, the reactor a daemon with no bgp block holds

package plugin

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// BGPNotRunningProblem is the first line of every refusal of a BGP command on a
// daemon that runs no BGP.
const BGPNotRunningProblem = "BGP is not running on this router"

// BGPNotRunning builds the one refusal a BGP command gives on a daemon that
// runs no BGP. Its Error() is the text of a command answer.
//
// consequence says what the command cannot do as a result, as the clause that
// completes "Ze starts BGP only when the running configuration has a bgp block,
// so ...", with no capital and no full stop. It MUST be text Ze's code writes,
// and it MUST NOT be empty: an empty one is a Ze defect and panics.
func BGPNotRunning(consequence string) *opererr.Error {
	if consequence == "" {
		panic("BUG: plugin.BGPNotRunning called with an empty consequence")
	}
	var why textbuf.Buffer
	why.Str("Ze starts BGP only when the running configuration has a bgp block, so ").Str(consequence).
		Str(". Add a bgp block and commit it")
	return opererr.New(BGPNotRunningProblem, why.String(), "ze config edit")
}
