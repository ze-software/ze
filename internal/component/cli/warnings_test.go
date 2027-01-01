// Design: docs/architecture/cli/README.md -- login warnings of a session that the client draws

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestAddLoginWarningsKeepsTheDaemonsOwn adds a warning of the operator's machine
// to a model that already shows one of the daemon.
//
// VALIDATES: AC-24. A session that the client draws shows both warnings, each
// with its fix.
// PREVENTS: a refused local setting that hides what the daemon reported, or that
// nobody sees.
func TestAddLoginWarningsKeepsTheDaemonsOwn(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 120
	m.height = 24
	m.SetLoginWarnings([]LoginWarning{{Message: "from the daemon", Command: "show warnings"}})
	m.AddLoginWarnings([]LoginWarning{{Message: "from this machine", Command: "ze config validate"}})
	m.AddLoginWarnings(nil)

	view := m.View().Content
	for _, want := range []string{"from the daemon", "show warnings", "from this machine", "ze config validate"} {
		assert.Contains(t, view, want)
	}
}
