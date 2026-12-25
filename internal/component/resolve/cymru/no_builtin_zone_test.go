// Design: docs/architecture/resolve.md -- Cymru client requires an explicit DNS zone
// Related: cymru.go -- New, validateZone, MaxZoneLength

package cymru

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func zoneOfLength(length int) string {
	// Build labels of at most 60 characters separated by dots so every label
	// satisfies RFC 1035 label length (<=63) while total length is exact.
	var labels []string
	remaining := length
	for remaining > 0 {
		labelLen := min(remaining, 60)
		if remaining-labelLen == 1 {
			// Avoid leaving 1 character after the dot that would be a dot itself.
			labelLen--
		}
		labels = append(labels, strings.Repeat("a", labelLen))
		remaining -= labelLen
		if remaining > 0 {
			remaining-- // dot separator
		}
	}
	return strings.Join(labels, ".")
}

// VALIDATES: spec-no-built-in-servers AC-2(c) and AC-22 -- cymru.New refuses
// an empty or whitespace zone with ErrEmptyZone and issues zero DNS queries.
// PREVENTS: a Team Cymru client silently falling back to asn.cymru.com.
func TestEmptyServerIsRefused(t *testing.T) {
	var queries atomic.Int32
	txt := func(_ context.Context, _ string) ([]string, error) {
		queries.Add(1)
		return nil, nil
	}

	for _, zone := range []string{"", " ", "\t\n"} {
		r, err := New(zone, txt, nil)
		require.ErrorIs(t, err, ErrEmptyZone, "zone %q", zone)
		assert.Nil(t, r)
	}
	assert.Zero(t, queries.Load(), "empty zone must send zero DNS queries")
}

// VALIDATES: spec-no-built-in-servers AC-21 and AC-22 -- query names for AS
// names, IPv4 origins, and IPv6 origins are built from the configured zone,
// and an unconfigured/malformed zone sends no query.
// PREVENTS: hardcoded asn.cymru.com query suffixes ignoring system asn-lookup zone.
func TestASNLookupZone(t *testing.T) {
	const customZone = "asn.example.test"

	var asked []string
	txt := func(_ context.Context, name string) ([]string, error) {
		asked = append(asked, name)
		switch name {
		case "AS65001." + customZone + ".":
			return []string{"65001 | US | arin | 2020-01-01 | EXAMPLE - Example Net, US"}, nil
		case "1.0.168.192.origin." + customZone + ".":
			return []string{"65001 | 192.168.0.0/24 | US | arin | 2020-01-01"}, nil
		case "1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.origin6." + customZone + ".":
			return []string{"65001 | 2001:db8::/32 | US | arin | 2020-01-01"}, nil
		default:
			return nil, nil
		}
	}

	r, err := New(customZone+".", txt, nil)
	require.NoError(t, err)
	assert.Equal(t, customZone, r.Zone())

	name, err := r.LookupASNName(context.Background(), 65001)
	require.NoError(t, err)
	assert.Equal(t, "Example Net", name)

	o4, err := r.LookupOrigin(context.Background(), "192.168.0.1")
	require.NoError(t, err)
	assert.Equal(t, uint32(65001), o4.ASN)
	assert.Equal(t, "192.168.0.0/24", o4.Prefix)
	assert.Equal(t, "Example Net", o4.Name)

	o6, err := r.LookupOrigin(context.Background(), "2001:db8::1")
	require.NoError(t, err)
	assert.Equal(t, uint32(65001), o6.ASN)
	assert.Equal(t, "2001:db8::/32", o6.Prefix)
	assert.Equal(t, "Example Net", o6.Name)

	assert.Equal(t, []string{
		"AS65001." + customZone + ".",
		"1.0.168.192.origin." + customZone + ".",
		"1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.origin6." + customZone + ".",
	}, asked)

	// Invalid domain characters or wildcards are refused with zero queries.
	asked = nil
	for _, bad := range []string{"*.example.test", "bad zone", "example..test", "-bad.test", "bad/zone", "."} {
		badClient, badErr := New(bad, txt, nil)
		assert.Error(t, badErr, "zone %q should be refused", bad)
		assert.Nil(t, badClient)
	}
	assert.Empty(t, asked)
	assert.Empty(t, buildOriginQuery("192.0.2.1", ""))
}

// VALIDATES: spec-no-built-in-servers boundary test -- 181 characters is the
// last valid zone length; 0 and 182 characters are refused.
// PREVENTS: IPv6 origin queries exceeding the RFC 1035 253-character DNS limit.
func TestASNLookupZoneLength(t *testing.T) {
	z181 := zoneOfLength(MaxZoneLength)
	require.Len(t, z181, 181)
	z182 := zoneOfLength(MaxZoneLength + 1)
	require.Len(t, z182, 182)

	txt := func(_ context.Context, _ string) ([]string, error) { return nil, nil }

	r, err := New(z181, txt, nil)
	require.NoError(t, err, "181-character zone must be accepted")
	require.NotNil(t, r)
	// Confirm IPv6 origin query fits in 253 characters (plus trailing root dot = 254).
	q6 := buildOrigin6Query("2001:db8::1", r.Zone())
	assert.LessOrEqual(t, len(strings.TrimSuffix(q6, ".")), 253)

	r0, err0 := New("", txt, nil)
	assert.Error(t, err0, "0-character zone must be refused")
	assert.Nil(t, r0)

	r182, err182 := New(z182, txt, nil)
	assert.Error(t, err182, "182-character zone must be refused")
	assert.Nil(t, r182)
}

// VALIDATES: parseASNName extracts the organization name from pipe-delimited
// Team Cymru TXT records (including names containing commas before ", CC",
// short labels without a dash prefix, and rejection of empty, short, or
// blank-label records).
// PREVENTS: regressions in Cymru TXT parsing after removing the duplicate
// web.parseASNName copy.
func TestParseASNName(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		want   string
		wantOK bool
	}{
		{
			name:   "standard response with internal comma",
			input:  "64500 | US | arin | 2005-06-01 | CLOUDFLARE - Cloudflare, Inc., US",
			want:   "Cloudflare, Inc.",
			wantOK: true,
		},
		{
			name:   "short name without dash or comma",
			input:  "13335 | US | arin | 2010-07-14 | CLOUDFLARENET",
			want:   "CLOUDFLARENET",
			wantOK: true,
		},
		{
			name:   "name with dash prefix",
			input:  "15169 | US | arin | 2000-03-30 | GOOGLE - Google LLC, US",
			want:   "Google LLC",
			wantOK: true,
		},
		{
			name:   "empty response",
			input:  "",
			wantOK: false,
		},
		{
			name:   "too few fields",
			input:  "64500 | US",
			wantOK: false,
		},
		{
			name:   "name field empty",
			input:  "64500 | US | arin | 2005-06-01 | ",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseASNName(tt.input)
			assert.Equal(t, tt.wantOK, ok, "parseASNName ok")
			if ok {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}
