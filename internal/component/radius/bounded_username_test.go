// Design: docs/guide/radius.md -- RADIUS admin login
// Related: authenticator.go -- result, whose lines name the user

package radius

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

// TestRejectedUsernameIsBounded rejects a login whose username is very long, for
// each reason an admin login is rejected.
//
// VALIDATES: the line keeps the start of the username and its length.
// PREVENTS: a client that has not logged in choosing the size of a log line.
func TestRejectedUsernameIsBounded(t *testing.T) {
	username := strings.Repeat("u", 5000)
	for name, reply := range map[string]*Packet{
		"reject":     {Code: CodeAccessReject},
		"challenge":  {Code: CodeAccessChallenge},
		"no profile": {Code: CodeAccessAccept},
		"service type": {Code: CodeAccessAccept, Attrs: []Attr{
			{Type: AttrServiceType, Value: AttrUint32(serviceTypeLogin + 1)},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			a := newRadiusAuthenticator(nil, ExtractedConfig{AuthMethod: AuthMethodPAP}, "ze-test",
				slog.New(slog.NewTextHandler(&out, nil)))
			_, err := a.result(reply, username)
			require.ErrorIs(t, err, aaa.ErrAuthRejected)
			assert.Contains(t, out.String(), "5000 bytes total")
			assert.NotContains(t, out.String(), strings.Repeat("u", 1000))
		})
	}
}
