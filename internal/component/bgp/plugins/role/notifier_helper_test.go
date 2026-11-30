// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package role

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
)

// acceptingNotifier is the notifier of a transaction test that does not read
// the notices: it accepts every one.
func acceptingNotifier() *filterapitest.Notifier { return &filterapitest.Notifier{} }

// testRolePublisher is the publisher a transaction installs through, with a
// notifier that accepts every notice.
func testRolePublisher() *filterapi.DefinitionPublisher[roleConfig] {
	return filterapi.NewDefinitionPublisher(acceptingNotifier(), rolePluginName, changedRoleExports, publishRoleConfig)
}
