// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package filter_remove_private_as

import "github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"

// acceptingNotifier is the notifier of a transaction test that does not read
// the notices: it accepts every one.
func acceptingNotifier() *filterapitest.Notifier { return &filterapitest.Notifier{} }
