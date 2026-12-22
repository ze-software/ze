// Design: docs/architecture/isis/isis-10-auth.md -- IS-IS authentication key store.
// Related: auth_keystore.go -- parseLifetime, validateKeyChains, refuseKeyWindow

package isis

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestUnreadableKeyLifetimeIsRefused gives each of the four bounds a date that
// cannot be read, with a NET and without one, to the parser that verify, apply
// and startup share.
//
// VALIDATES: the refusal names the exact leaf and the command that removes it, and
// says what the key becomes without that leaf.
// PREVENTS: an end date with a typing mistake read as "this key never ends", and an
// operator who deletes it without knowing that the key then never ends.
func TestUnreadableKeyLifetimeIsRefused(t *testing.T) {
	for _, window := range []string{"send-lifetime", "accept-lifetime"} {
		for _, bound := range []string{"start", "end"} {
			for name, net := range map[string]string{"with net": `"net":"49.0001.0000.0000.0001.00",`, "partial": ""} {
				t.Run(window+" "+bound+" "+name, func(t *testing.T) {
					section := func(date string) []sdk.ConfigSection {
						return []sdk.ConfigSection{{Root: configRoot, Data: `{"isis":{` + net +
							`"key-chains":{"area":{"key":{"7":{"algorithm":"hmac-sha-256","secret":"x",` +
							`"` + window + `":{"` + bound + `":"` + date + `"}}}}}}}`}}
					}
					_, present, err := parseRuntimeConfig(section("2027-01-01T00:00:00Z"))
					require.NoError(t, err)
					require.True(t, present)

					_, _, err = parseRuntimeConfig(section("2027-13-01T00:00:00Z"))
					require.Error(t, err)
					refusal, operator := errors.AsType[*opererr.Error](err)
					require.True(t, operator)
					leaf := "isis key-chains area key 7 " + window + " " + bound
					assert.Equal(t, leaf+" is not a date and time in RFC 3339 format", refusal.Problem())
					assert.Equal(t, "delete "+leaf, refusal.Fix())
					left := map[string]string{"start": "the key is valid at once", "end": "the key never ends"}
					assert.Contains(t, refusal.Why(), left[bound])
				})
			}
		}
	}
}

// TestKeyWithUnreadableLifetimeIsNeverUsed builds the store from such a key
// directly, past the parser that refuses it.
//
// VALIDATES: the store holds the readable key and drops the other.
// PREVENTS: a second route into the store using a key with no known end.
func TestKeyWithUnreadableLifetimeIsNeverUsed(t *testing.T) {
	chain := resolveChain(KeyChainConfig{Name: "area", Keys: []KeyConfig{
		{KeyID: 1, Algorithm: "hmac-sha-256", Secret: "x", SendEnd: "never"},
		{KeyID: 2, Algorithm: "hmac-sha-256", Secret: "x", AcceptEnd: "never"},
		{KeyID: 3, Algorithm: "hmac-sha-256", Secret: "x"},
	}})
	keys := chain.acceptKeys(time.Now())
	require.Len(t, keys, 1)
	assert.Equal(t, uint16(3), keys[0].KeyID)
}
