package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStoredRouteRefusesMalformedBase64 verifies that a malformed bytes field
// fails the decode of the whole stored route. A forked plugin sends the fields
// as base64, so this decode is where untrusted text becomes the bytes the relay
// reads.
//
// VALIDATES: a length, padding or alphabet defect in attr, next-hop or nlri
// refuses the route, and valid base64 yields its exact bytes.
// PREVENTS: a field being accepted in part and reaching the wire.
func TestStoredRouteRefusesMalformedBase64(t *testing.T) {
	fields := []struct {
		name string
		read func(*StoredRoute) []byte
	}{
		{"attr", func(route *StoredRoute) []byte { return route.Attr }},
		{"next-hop", func(route *StoredRoute) []byte { return route.NextHop }},
		{"nlri", func(route *StoredRoute) []byte { return route.NLRI }},
	}
	malformed := []struct {
		name string
		text string
	}{
		{"truncated", "CgsMD"},
		{"missing padding", "CgsMDQ"},
		{"outside the alphabet", "CgsM!Q=="},
		{"leading space", " gsMDQ=="},
		{"high-bit byte", "CgsM\xff\xfe=="},
		{"multi-byte utf8 digit", "CgsM٠Q=="},
	}
	for _, field := range fields {
		t.Run(field.name, func(t *testing.T) {
			decode := func(text string) (StoredRoute, error) {
				var route StoredRoute
				err := json.Unmarshal([]byte(`{"`+field.name+`":"`+text+`"}`), &route)
				return route, err
			}

			route, err := decode("CgsMDQ==")
			require.NoError(t, err)
			require.Equal(t, []byte{0x0a, 0x0b, 0x0c, 0x0d}, field.read(&route))

			route, err = decode("")
			require.NoError(t, err, "a zero-length field is valid")
			require.Empty(t, field.read(&route))

			for _, tc := range malformed {
				t.Run(tc.name, func(t *testing.T) {
					route, err := decode(tc.text)
					require.Error(t, err, "malformed base64 must refuse the route")
					require.Empty(t, field.read(&route), "a refused route carries no part of the field")
				})
			}
		})
	}
}
