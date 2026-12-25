// Design: docs/architecture/web-interface.md -- ASN name decoration through NewASNNameDecoratorFromCymru
// Related: decorator_asn.go -- NewASNNameDecoratorFromCymru

package web

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubCymruASNResolver struct {
	fn func(ctx context.Context, asn uint32) (string, error)
}

func (s *stubCymruASNResolver) LookupASNName(ctx context.Context, asn uint32) (string, error) {
	return s.fn(ctx, asn)
}

// VALIDATES: spec-no-built-in-servers AC-21 and AC-22 -- NewASNNameDecoratorFromCymru
// delegates valid ASNs to the configured Cymru resolver, degrades cleanly to
// empty string on nil/unconfigured/failing resolvers without error, and rejects
// out-of-range or non-numeric ASN values without calling the resolver.
// PREVENTS: web ASN decoration querying Team Cymru directly or failing render
// when system asn-lookup zone is not set.
func TestASNNameDecoratorFromCymru(t *testing.T) {
	t.Run("configured resolver returns organization name", func(t *testing.T) {
		d := NewASNNameDecoratorFromCymru(&stubCymruASNResolver{
			fn: func(_ context.Context, asn uint32) (string, error) {
				if asn == 64500 {
					return "Example Corp", nil
				}
				return "", nil
			},
		})
		assert.Equal(t, "asn-name", d.Name())

		got, err := d.Decorate("64500")
		require.NoError(t, err)
		assert.Equal(t, "Example Corp", got)
	})

	t.Run("nil resolver returns bare AS number without error", func(t *testing.T) {
		d := NewASNNameDecoratorFromCymru(nil)
		got, err := d.Decorate("64500")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("lookup error or empty response degrades cleanly", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			fn   func(context.Context, uint32) (string, error)
		}{
			{"error", func(context.Context, uint32) (string, error) { return "", errors.New("timeout") }},
			{"empty", func(context.Context, uint32) (string, error) { return "", nil }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				d := NewASNNameDecoratorFromCymru(&stubCymruASNResolver{fn: tc.fn})
				got, err := d.Decorate("64500")
				require.NoError(t, err)
				assert.Empty(t, got)
			})
		}
	})

	t.Run("boundary ASN values", func(t *testing.T) {
		var calls []uint32
		d := NewASNNameDecoratorFromCymru(&stubCymruASNResolver{
			fn: func(_ context.Context, asn uint32) (string, error) {
				calls = append(calls, asn)
				return "ORG", nil
			},
		})

		for _, tc := range []struct {
			input     string
			wantQuery bool
		}{
			{"0", true},
			{"4294967295", true},
			{"4294967296", false},
			{"-1", false},
			{"not-a-number", false},
			{"", false},
		} {
			calls = nil
			got, err := d.Decorate(tc.input)
			require.NoError(t, err, tc.input)
			if tc.wantQuery {
				assert.Len(t, calls, 1, tc.input)
				assert.Equal(t, "ORG", got, tc.input)
			} else {
				assert.Empty(t, calls, tc.input)
				assert.Empty(t, got, tc.input)
			}
		}
	})
}
