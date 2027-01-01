// Design: (none -- predates documentation)

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
)

// LoginWarning is a single warning shown at CLI login.
// Type alias of contract.LoginWarning so ssh, web, and hub use the same type.
type LoginWarning = contract.LoginWarning

// AddLoginWarnings shows warnings below the ones the model holds already. A
// client that draws its own screen uses it for what is wrong on the operator's
// machine, beside what the daemon reported.
func (m *Model) AddLoginWarnings(warnings []LoginWarning) {
	if len(warnings) == 0 {
		return
	}
	m.SetLoginWarnings(append(slices.Clip(m.loginWarnings), warnings...))
}
