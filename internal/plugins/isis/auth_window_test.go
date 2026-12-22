// Design: docs/architecture/isis/isis-10-auth.md -- key windows a commit refuses.
// Related: auth_keystore.go -- validateKeyChain, refuseKeyWindow, refuseSendGap
// Related: config_tx.go -- verifyISISConfig, parseRuntimeConfigAt

package isis

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// chainSection is a config whose chain "area" holds the given keys and protects
// Level 1, written as the JSON the plugin receives.
func chainSection(keys string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: configRoot, Data: `{"isis":{"net":"49.0001.0000.0000.0001.00",` +
		`"level-1":{"key-chain":"area"},"key-chains":{"area":{"key":{` + keys + `}}}}}`}}
}

// TestPasswordTooLongForAPDUIsRefused gives a cleartext key the longest password an
// authentication TLV can hold, then one octet more.
//
// VALIDATES: the commit refuses the second, naming the leaf and never the password.
// PREVENTS: a commit that accepts a key the store then drops, so nothing is sent.
func TestPasswordTooLongForAPDUIsRefused(t *testing.T) {
	key := func(n int) []sdk.ConfigSection {
		return chainSection(`"1":{"algorithm":"cleartext","secret":"` + strings.Repeat("p", n) + `"}`)
	}
	require.NoError(t, verifyISISConfig(key(254)))
	err := verifyISISConfig(key(255))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "isis key-chains area key 1 secret is longer than 254 octets")
	assert.NotContains(t, err.Error(), "ppp")
}

// windowKey is one key of chainSection with one window. An empty bound is absent.
func windowKey(id, window, start, end string) string {
	bounds := ""
	if start != "" {
		bounds = `"start":"` + start + `"`
	}
	if end != "" {
		if bounds != "" {
			bounds += ","
		}
		bounds += `"end":"` + end + `"`
	}
	return `"` + id + `":{"algorithm":"hmac-sha-256","secret":"x","` + window + `":{` + bounds + `}}`
}

// TestKeyWindowThatEndsBeforeItStartsIsRefused goes through the verifier that
// `ze config validate` runs and through the parser a commit runs.
//
// VALIDATES: both refuse with the same words, naming both leaves, and accept a
// window that ends one second after its start. The reason holds for a window that ends
// when it starts too, which is valid for that one second.
// PREVENTS: a key that is valid for a second at most, and a validate that accepts what
// the commit refuses.
func TestKeyWindowThatEndsBeforeItStartsIsRefused(t *testing.T) {
	const start = "2026-06-01T00:00:00Z"
	reg := registry.Lookup(componentName)
	require.NotNil(t, reg)
	require.NotNil(t, reg.InProcessConfigVerifier)
	for _, window := range []string{sendLifetimeLeaf, acceptLifetimeLeaf} {
		for name, end := range map[string]string{"before": "2026-05-01T00:00:00Z", "equal": start} {
			t.Run(window+" "+name, func(t *testing.T) {
				sections := chainSection(windowKey("7", window, start, end))
				err := reg.InProcessConfigVerifier(sections)
				require.Error(t, err)
				assert.Contains(t, err.Error(), "isis key-chains area key 7 "+window+" end "+end)
				assert.Contains(t, err.Error(), "isis key-chains area key 7 "+window+" start "+start)
				assert.True(t, strings.HasSuffix(err.Error(), "\nfix: delete isis key-chains area key 7 "+window+" end"), err.Error())
				assert.Contains(t, err.Error(), "the key never ends", "the operator must know what the fix leaves")
				assert.Contains(t, err.Error(), "valid for one second at most")

				_, _, commitErr := parseRuntimeConfig(sections)
				require.EqualError(t, commitErr, err.Error())
			})
		}
		require.NoError(t, reg.InProcessConfigVerifier(chainSection(windowKey("7", window, start, "2026-06-01T00:00:01Z"))))
	}
}

// TestSendWindowGapIsRefused gives a chain several sets of send windows, and commits
// them in the middle of January unless the case names another time.
//
// VALIDATES: a future time between two windows in which no key can sign is refused,
// naming both leaves. Windows that touch, overlap, or are covered by a third key
// pass, and so does a gap that is over at the time of the commit.
// PREVENTS: a rollover that takes every adjacency down at the end of the old key, and
// a router that refuses its own saved config because of a gap in the past.
func TestSendWindowGapIsRefused(t *testing.T) {
	const (
		jan = "2026-01-01T00:00:00Z"
		feb = "2026-02-01T00:00:00Z"
		mar = "2026-03-01T00:00:00Z"
		apr = "2026-04-01T00:00:00Z"
	)
	send := func(id, start, end string) string { return windowKey(id, sendLifetimeLeaf, start, end) }
	cases := map[string]struct {
		keys string
		at   string
		gap  bool
	}{
		"gap in the past":          {keys: send("1", jan, feb) + "," + send("2", mar, apr), at: mar},
		"gap that is open now":     {keys: send("1", jan, feb) + "," + send("2", mar, apr), at: "2026-02-15T00:00:00Z", gap: true},
		"gap":                      {keys: send("1", jan, feb) + "," + send("2", mar, apr), gap: true},
		"gap in reverse key order": {keys: send("2", jan, feb) + "," + send("1", mar, ""), gap: true},
		"windows touch":            {keys: send("1", jan, feb) + "," + send("2", feb, mar)},
		"windows overlap":          {keys: send("1", jan, mar) + "," + send("2", feb, apr)},
		"covered by a third key":   {keys: send("1", jan, apr) + "," + send("2", jan, feb) + "," + send("3", mar, apr)},
		"open end":                 {keys: send("1", jan, "") + "," + send("2", mar, apr)},
		"open start":               {keys: send("1", "", feb) + "," + send("2", feb, "")},
		"one key":                  {keys: send("1", mar, apr)},
		"accept gap only":          {keys: windowKey("1", acceptLifetimeLeaf, jan, feb) + "," + windowKey("2", acceptLifetimeLeaf, mar, apr)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			at := tc.at
			if at == "" {
				at = "2026-01-15T00:00:00Z"
			}
			now, err := time.Parse(time.RFC3339, at)
			require.NoError(t, err)
			sections := chainSection(tc.keys)
			if tc.gap {
				unused := chainSection(tc.keys)
				unused[0].Data = strings.Replace(unused[0].Data, `"level-1":{"key-chain":"area"},`, "", 1)
				require.NotEqual(t, sections[0].Data, unused[0].Data)
				_, _, err = parseRuntimeConfigAt(unused, now)
				require.NoError(t, err, "a chain nothing uses signs nothing, so its gap is accepted")
			}
			_, _, err = parseRuntimeConfigAt(sections, now)
			if !tc.gap {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "send-lifetime start "+mar+" is after")
			assert.Contains(t, err.Error(), "send-lifetime end "+feb)
			assert.Contains(t, err.Error(), "send-lifetime start "+feb, "the fix closes the gap")
		})
	}
}
