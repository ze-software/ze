// Design: pipe.go -- pipe operator framework
// Related: pipe_resolve.go -- same pattern (PTR lookup for IP values)

package command

import (
	"context"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// OriginResult holds the ASN origin data for an IP address.
type OriginResult struct {
	ASN    uint32
	Prefix string
	Name   string
}

// OriginResolver looks up the origin ASN for an IP address.
type OriginResolver interface {
	LookupOrigin(ctx context.Context, ip string) (OriginResult, error)
}

// OriginAvailabilityChecker is optionally implemented by an OriginResolver to
// refuse `| origin` before running lookups when no AS-lookup zone is configured.
type OriginAvailabilityChecker interface {
	CheckOrigin() error
}

var (
	originResolver   OriginResolver
	originResolverMu sync.Mutex
	originLog        = slogutil.Logger("origin")
)

// SetOriginResolver sets the resolver used by | origin.
func SetOriginResolver(r OriginResolver) {
	originResolverMu.Lock()
	originResolver = r
	originResolverMu.Unlock()
}

// originUnavailableRefusal returns the operator refusal text when the installed
// OriginResolver implements OriginAvailabilityChecker and reports that AS
// origin lookup is not configured.
func originUnavailableRefusal() string {
	originResolverMu.Lock()
	r := originResolver
	originResolverMu.Unlock()
	// refuse-by-default: guards applyPipesWithOptions -- standalone callers without an installed resolver keep their existing behavior
	if r == nil {
		return ""
	}
	checker, ok := r.(OriginAvailabilityChecker)
	// refuse-by-default: guards applyPipesWithOptions -- test resolvers implementing only OriginResolver remain available
	if !ok {
		return ""
	}
	if err := checker.CheckOrigin(); err != nil {
		return err.Error()
	}
	return ""
}

const originTimeout = 2 * time.Second

// LookupOrigin returns the ASN origin for an IP, or empty result on failure.
func LookupOrigin(ip string) OriginResult {
	originResolverMu.Lock()
	r := originResolver
	originResolverMu.Unlock()

	// refuse-by-default: guards originJSON -- an unset origin resolver leaves rows undecorated
	if r == nil {
		return OriginResult{}
	}

	ctx, cancel := context.WithTimeout(context.Background(), originTimeout)
	defer cancel()

	result, err := r.LookupOrigin(ctx, ip)
	if err != nil {
		originLog.Debug("origin lookup failed", "ip", ip, "error", err.Error())
		return OriginResult{}
	}
	return result
}

func originJSON(v any, fields []string, allFields bool) any {
	stack := []any{v}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		switch val := cur.(type) {
		case []any:
			for _, item := range val {
				switch item.(type) {
				case []any, map[string]any:
					stack = append(stack, item)
				}
			}
		case map[string]any:
			var derivedKey textbuf.Buffer
			for _, key := range addressObjectFields(val) {
				value := val[key]
				s, isString := value.(string)
				if isString {
					if addressFieldSelected(fields, key, allFields) && s != "*" && isIPAddress(s) {
						asnKey := derivedKey.Reset().Str(key).Str("-asn").String()
						nameKey := derivedKey.Reset().Str(key).Str("-as-name").String()
						prefixKey := derivedKey.Reset().Str(key).Str("-prefix").String()
						_, hasASN := val[asnKey]
						_, hasName := val[nameKey]
						_, hasPrefix := val[prefixKey]
						if !hasASN || !hasName || !hasPrefix {
							o := LookupOrigin(s)
							if o.ASN > 0 && !hasASN {
								val[asnKey] = o.ASN
							}
							if o.Name != "" && !hasName {
								val[nameKey] = o.Name
							}
							if o.Prefix != "" && !hasPrefix {
								val[prefixKey] = o.Prefix
							}
						}
					}
					continue
				}
				switch value.(type) {
				case []any, map[string]any:
					stack = append(stack, value)
				}
			}
		}
	}
	return v
}

// applyOrigin adds ASN origin data for selected IP address fields in JSON.
// Command paths select declared fields. Standalone stdin selects every field.
// The sibling fields are "<key>-asn", "<key>-as-name", and "<key>-prefix".
func applyOrigin(input string, fields []string, allFields bool) string {
	return applyJSONTransform(input, func(v any) any {
		return originJSON(v, fields, allFields)
	})
}
