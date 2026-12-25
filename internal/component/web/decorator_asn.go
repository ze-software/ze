// Design: docs/architecture/web-interface.md -- ASN name decoration through the shared Cymru resolver
// Overview: render.go -- Template rendering resolves decorators at render time
// Related: decorator.go -- Decorator interface and registry

package web

import (
	"context"
	"strconv"
)

// NewASNNameDecoratorFromCymru creates an ASN name decorator backed by a Cymru
// resolver. When cymruResolver is nil or answers an empty name or error,
// Decorate returns ("", nil) so AS numbers stand alone without warning.
func NewASNNameDecoratorFromCymru(cymruResolver interface {
	LookupASNName(ctx context.Context, asn uint32) (string, error)
}) Decorator {
	return DecoratorFunc("asn-name", func(value string) (string, error) {
		if cymruResolver == nil {
			return "", nil
		}
		if value == "" {
			return "", nil
		}

		// Validate ASN is numeric and in range 0-4294967295.
		asn, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return "", nil //nolint:nilerr // graceful degradation: non-numeric input is not an error
		}

		const maxASN = 4294967295
		if asn > maxASN {
			return "", nil
		}

		name, lookupErr := cymruResolver.LookupASNName(context.Background(), uint32(asn))
		// refuse-by-default: guards DecoratorRegistry.Decorate -- display-time ASN decoration degrades to bare AS numbers on lookup error
		if lookupErr != nil {
			return "", nil //nolint:nilerr // graceful degradation: lookup failures show bare ASNs
		}

		return name, nil
	})
}
