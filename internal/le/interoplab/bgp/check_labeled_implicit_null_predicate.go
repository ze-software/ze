// Design: docs/architecture/testing/interop.md -- what the received Implicit NULL scenario concludes from one answer.
// Related: check_labeled_implicit_null.go -- asks Ze and the Linux kernel, and hands the answers here.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// kernelEncapKeyword starts the encapsulation of a route in `ip route show`:
// `encap mpls  100` is a push of label 100.
const kernelEncapKeyword = "encap"

// labeledRouteWant is what Ze owes one labeled-unicast route it received. pushed
// says whether the kernel imposes the received label.
type labeledRouteWant struct {
	prefix  netip.Prefix
	nextHop netip.Addr
	label   uint32
	pushed  bool
}

// requireReceivedLabel judges Ze's `show rib | limit exact <prefix>` answer: the
// prefix has one row, a selected BGP route over the next hop the peer sent, with
// exactly the label the peer sent.
func requireReceivedLabel(output string, want labeledRouteWant) error {
	var answer struct {
		Routes []struct {
			Prefix     netip.Prefix `json:"prefix"`
			Protocol   string       `json:"protocol"`
			NextHop    *string      `json:"next-hop"`
			Selected   bool         `json:"selected"`
			Attributes struct {
				Labels []uint32 `json:"labels"`
			} `json:"attributes"`
		} `json:"routes"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return fmt.Errorf("decode Ze's show rib answer for %s: %w", want.prefix, err)
	}
	if len(answer.Routes) != 1 {
		return fmt.Errorf("show rib holds %d rows for %s, want 1", len(answer.Routes), want.prefix)
	}
	row := answer.Routes[0]
	if row.Prefix != want.prefix {
		return fmt.Errorf("show rib answers %s, want %s", row.Prefix, want.prefix)
	}
	if row.Protocol != labeledImplicitNullProtocol {
		return fmt.Errorf("the route for %s is from %q, want %q", want.prefix, row.Protocol, labeledImplicitNullProtocol)
	}
	if !row.Selected {
		return fmt.Errorf("the route for %s is not selected", want.prefix)
	}
	nextHop := want.nextHop.String()
	if !sameOptionalText(row.NextHop, &nextHop) {
		return fmt.Errorf("the route for %s has next hop %s, want %s", want.prefix, describeOptionalText(row.NextHop), nextHop)
	}
	if !slices.Equal(row.Attributes.Labels, []uint32{want.label}) {
		return fmt.Errorf("show rib lists labels %v for %s, want [%d]", row.Attributes.Labels, want.prefix, want.label)
	}
	return nil
}

// requireKernelLabels judges one `ip route show` answer against every route in
// wants: each is forwarded to its next hop, with the received label pushed or
// with no encapsulation at all. wants MUST name a pushed route, the control that
// shows the answer prints an encapsulation where the kernel holds one.
func requireKernelLabels(table string, wants []labeledRouteWant) error {
	control := false
	for _, want := range wants {
		route, gateway, err := kernelPrefixRoute(table, want.prefix)
		if err != nil {
			return err
		}
		if route != kernelRouteForwarded {
			return fmt.Errorf("the kernel answer for %s is %s, want %s", want.prefix, route, kernelRouteForwarded)
		}
		if gateway != want.nextHop {
			return fmt.Errorf("the kernel forwards %s through %s, want %s", want.prefix, gateway, want.nextHop)
		}
		held, err := kernelPrefixEncap(table, want.prefix)
		if err != nil {
			return err
		}
		if !want.pushed {
			if held != "" {
				return fmt.Errorf("the kernel encapsulates %s with %q, want no encapsulation", want.prefix, held)
			}
			continue
		}
		var push textbuf.Buffer
		if owed := push.Str(ipFamilyMPLS).Str(" ").Uint32(want.label).String(); held != owed {
			return fmt.Errorf("the kernel encapsulates %s with %q, want %q", want.prefix, held, owed)
		}
		control = true
	}
	if !control {
		return errors.New("no pushed label is expected, so the kernel table proves no missing encapsulation")
	}
	return nil
}

// kernelPrefixEncap returns the encapsulation the Linux FIB applies to exactly
// prefix, its type and its value as iproute2 prints them, or nothing when the
// route has none. A stack of two labels is one value, `100/200`.
func kernelPrefixEncap(table string, prefix netip.Prefix) (string, error) {
	for line := range strings.SplitSeq(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		named, err := netip.ParsePrefix(fields[0])
		if err != nil {
			continue
		}
		if named != prefix {
			continue
		}
		at := slices.Index(fields, kernelEncapKeyword)
		if at < 0 {
			return "", nil
		}
		if at+2 >= len(fields) {
			return "", fmt.Errorf("the kernel route for %s names no value after encap", prefix)
		}
		return fields[at+1] + " " + fields[at+2], nil
	}
	return "", fmt.Errorf("the kernel answer holds no route for %s", prefix)
}

// requireNoFIBSyncFailure judges Ze's `show errors` answer: it is complete and
// lists no route the FIB writer failed to program. The error list is history, so
// a failure that a later install cleared is still in it.
func requireNoFIBSyncFailure(output string) error {
	var answer struct {
		Errors []showWarningEntry `json:"errors"`
		Count  *int               `json:"count"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return fmt.Errorf("decode Ze's show errors answer: %w", err)
	}
	if answer.Count == nil {
		return errors.New("the show errors answer holds no count, so it proves no absence")
	}
	if *answer.Count != len(answer.Errors) {
		return fmt.Errorf("the show errors answer counts %d errors and lists %d", *answer.Count, len(answer.Errors))
	}
	for i := range answer.Errors {
		if answer.Errors[i].Code == labeledImplicitNullFailureCode {
			return fmt.Errorf("the daemon raised %s for %s", labeledImplicitNullFailureCode, answer.Errors[i].Subject)
		}
	}
	return nil
}
