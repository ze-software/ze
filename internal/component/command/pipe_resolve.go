// Design: pipe.go -- pipe operator framework
// Related: pipe_table.go -- table rendering

package command

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CodeDoctorResolvePTRFailed is the doctor diagnostic code emitted when
// ReverseLookup encounters a system DNS resolver error. Registered in
// internal/component/resolve/cmd/register_doctor_codes.go because
// internal/core/diagnostic imports plugin -> command (import cycle).
const CodeDoctorResolvePTRFailed = "doctor-resolve-ptr-failed"

const (
	resolvePTRFailedSource  = "command"
	resolvePTRFailedSubject = "ptr-resolve"
	resolvePTRFailedFix     = "ze show system dns"
)

// PTRResolver performs reverse DNS lookups for IP addresses.
type PTRResolver interface {
	ResolvePTR(address string) ([]string, error)
}

// ResolveAvailabilityChecker is optionally implemented by a PTRResolver to
// refuse `| resolve` before running lookups when no DNS server is available.
type ResolveAvailabilityChecker interface {
	CheckResolve() error
}

var (
	ptrResolver   PTRResolver
	ptrResolverMu sync.Mutex
	resolveLog    = slogutil.Logger("dns.resolv")
)

// SetPTRResolver sets the system DNS resolver used by | resolve.
// When set, reverse lookups use the system resolver (with its LRU+TTL cache).
// When nil, lookups route through network.LookupAddr (never net.DefaultResolver).
func SetPTRResolver(r PTRResolver) {
	ptrResolverMu.Lock()
	ptrResolver = r
	ptrResolverMu.Unlock()
}

const dnsTimeout = 500 * time.Millisecond

// resolveUnavailableRefusal returns the structured operator refusal text when
// no DNS client is available for `| resolve` (neither a usable PTRResolver nor
// a registered network.DNSClient).
func resolveUnavailableRefusal() string {
	ptrResolverMu.Lock()
	r := ptrResolver
	ptrResolverMu.Unlock()
	if r != nil {
		if checker, ok := r.(ResolveAvailabilityChecker); ok {
			if err := checker.CheckResolve(); err != nil {
				return err.Error()
			}
		}
		return ""
	}
	if network.CurrentDNSClient() != nil {
		return ""
	}
	return noDNSClientRefusal("reverse lookup").Error()
}

func noDNSClientRefusal(target string) *opererr.Error {
	if fn := network.CurrentNoServerRefusal(); fn != nil {
		return fn(target)
	}
	return network.NoServerError(target, network.NoServerSpec{
		Reason: network.NoServerNoneConfiguredOrLearned,
	})
}

// ReverseLookupErr returns the PTR hostname for an IP through the configured
// PTRResolver or Ze's shared network.LookupAddr seam. When no DNS client is
// registered, it returns a structured *opererr.Error refusal rather than
// falling back to Go's default resolver.
func ReverseLookupErr(ip string) (string, error) {
	ptrResolverMu.Lock()
	r := ptrResolver
	ptrResolverMu.Unlock()

	if r != nil {
		if checker, ok := r.(ResolveAvailabilityChecker); ok {
			if err := checker.CheckResolve(); err != nil {
				return "", err
			}
		}
		records, err := r.ResolvePTR(ip)
		if err != nil {
			msg := report.FitMessage("reverse DNS lookup failed for " + ip + ": " + err.Error() + "; pipe resolve returned an empty hostname")
			if report.RaiseErrorFixOnce(resolvePTRFailedSource, CodeDoctorResolvePTRFailed, resolvePTRFailedSubject, msg, resolvePTRFailedFix, time.Minute) {
				resolveLog.Warn("reverse DNS lookup failed; pipe resolve returned empty hostname",
					"code", CodeDoctorResolvePTRFailed,
					"fix", resolvePTRFailedFix,
					"ip", ip,
					"error", err)
			}
			return "", err
		}
		if len(records) > 0 {
			return strings.TrimSuffix(records[0], "."), nil
		}
		return "", nil
	}

	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), dnsTimeout)
	defer cancel()

	names, err := network.LookupAddr(ctx, addr)
	if err != nil {
		if errors.Is(err, network.ErrHostNotFound) {
			return "", nil
		}
		return "", err
	}
	if len(names) > 0 {
		return strings.TrimSuffix(names[0], "."), nil
	}
	return "", nil
}

// ReverseLookup returns the PTR hostname for an IP, or "" on failure.
func ReverseLookup(ip string) string {
	name, err := ReverseLookupErr(ip)
	// refuse-by-default: guards resolveJSON -- callers that need the structured refusal call resolveUnavailableRefusal or ReverseLookupErr.
	if err != nil {
		return ""
	}
	return name
}

func isIPAddress(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

func resolveJSON(v any, fields []string, allFields bool) any {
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
						nameKey := derivedKey.Reset().Str(key).Str("-name").String()
						if _, exists := val[nameKey]; !exists {
							val[nameKey] = ReverseLookup(s)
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

// applyResolve adds reverse DNS names for selected IP address fields in JSON.
// Command paths select declared fields. Standalone stdin selects every field.
// Each selected IP string gains a sibling "<key>-name" field with the PTR
// result.
func applyResolve(input string, fields []string, allFields bool) string {
	return applyJSONTransform(input, func(v any) any {
		return resolveJSON(v, fields, allFields)
	})
}

func addressFieldSelected(fields []string, key string, allFields bool) bool {
	if allFields {
		return true
	}
	return declaredAddressField(fields, key)
}

func addressObjectFields(object map[string]any) []string {
	fields := make([]string, 0, len(object))
	for field := range object {
		fields = append(fields, field)
	}
	slices.Sort(fields)
	return fields
}

func declaredAddressField(fields []string, key string) bool {
	for _, field := range fields {
		if strings.EqualFold(field, key) {
			return true
		}
	}
	return false
}

// applyJSONTransform applies a transform function to parsed JSON data.
// Handles both single JSON values and NDJSON (one object per line).
func applyJSONTransform(input string, transform func(any) any) string {
	trimmed := strings.TrimSpace(input)

	var data any
	if err := decodePipeJSON(strings.NewReader(trimmed), &data); err == nil {
		compact := !strings.Contains(trimmed, "\n")
		data = transform(data)
		var out []byte
		var marshalErr error
		if compact {
			out, marshalErr = marshalPipeJSON(data)
		} else {
			out, marshalErr = marshalPipeJSONIndent(data)
		}
		if marshalErr != nil {
			return input
		}
		return string(out)
	}

	var sb textbuf.Buffer
	for line := range strings.SplitSeq(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj any
		if err := decodePipeJSON(strings.NewReader(line), &obj); err != nil {
			sb.Str(line).Byte('\n')
			continue
		}
		obj = transform(obj)
		out, err := marshalPipeJSON(obj)
		if err != nil {
			sb.Str(line).Byte('\n')
			continue
		}
		sb.Write(out)
		sb.Byte('\n')
	}
	return sb.String()
}
