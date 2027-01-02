// Related: local_session.go -- settingsLoginWarnings

package localclient

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestSettingsLoginWarningsSayTheCause words a refused setting with a cause and one
// without.
//
// VALIDATES: `ze cli` shows the problem with its cause on one line and the fix on the
// next, and nothing after the problem when there is no cause.
// PREVENTS: an operator who reads that a file cannot be read, and never why.
func TestSettingsLoginWarningsSayTheCause(t *testing.T) {
	warnings := settingsLoginWarnings([]*opererr.Error{
		opererr.Wrap(errors.New("permission denied"), "laptop.conf cannot be read", "it holds your settings", "chmod u+r laptop.conf"),
		opererr.New("a variable has a bad value", "the range is 1 to 60", "ze cli"),
	})
	assert.Equal(t, []cli.LoginWarning{
		{Message: "laptop.conf cannot be read: permission denied", Command: "chmod u+r laptop.conf"},
		{Message: "a variable has a bad value", Command: "ze cli"},
	}, warnings)
}
