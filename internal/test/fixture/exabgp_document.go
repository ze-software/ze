// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_base64_events_fixture.go -- checks rendered events with these readers
// Related: exabgp_show_neighbor_answers_fixture.go -- checks command answers with these readers
// Related: exabgp_endpoint_events_fixture.go -- checks one event with these readers
// Related: exabgp_refusal_shape_fixture.go -- checks an error answer with these readers
// Related: exabgp_ls_vpn_reader_fixture.go -- reads live ExaBGP events with these readers

package fixture

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	exabgpKeyNeighbor  = "neighbor"
	exabgpKeyPeer      = "peer"
	exabgpKeyType      = "type"
	exabgpKeyOpen      = "open"
	exabgpKeyASN       = "asn"
	exabgpKeyEOR       = "eor"
	exabgpKeyAttribute = "attribute"
	exabgpKeyWithdraw  = "withdraw"
	exabgpFamilyIPv4   = "ipv4 unicast"
	exabgpFamilyIPv6   = "ipv6 unicast"
	exabgpStateUp      = "up"
)

// exabgpMemberCheck is one member of a document and the JSON text of the whole
// value it must have.
type exabgpMemberCheck struct {
	want string
	path []string
}

// readExaBGPLines answers every line of a file that a script stored, without
// the line endings.
func readExaBGPLines(path string) ([]string, error) {
	content, err := os.ReadFile(path) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return nil, fmt.Errorf("read the stored lines: %w", err)
	}
	var lines []string
	for line := range strings.Lines(string(content)) {
		lines = append(lines, strings.TrimRight(line, "\r\n"))
	}
	return lines, nil
}

// decodeExaBGPLine answers the value one line holds. The line MUST be one whole
// JSON document.
func decodeExaBGPLine(line string) (any, error) {
	var document any
	if err := json.Unmarshal([]byte(line), &document); err != nil {
		return nil, fmt.Errorf("decode %q: %w", line, err)
	}
	return document, nil
}

// exabgpMember walks objects by exact member name. It answers false when a
// member of the path is absent, or when what should hold it is no object.
func exabgpMember(document any, path ...string) (any, bool) {
	current := document
	for _, name := range path {
		object, isObject := current.(map[string]any)
		if !isObject {
			return nil, false
		}
		value, found := object[name]
		if !found {
			return nil, false
		}
		current = value
	}
	return current, true
}

// exabgpMemberIs reports whether the member holds exactly this text.
func exabgpMemberIs(document any, want string, path ...string) bool {
	value, found := exabgpMember(document, path...)
	if !found {
		return false
	}
	text, isText := value.(string)
	return isText && text == want
}

// requireExaBGPMembers answers the first member that is absent or whose whole
// value differs. An extra member inside a compared object is a difference.
func requireExaBGPMembers(document any, checks []exabgpMemberCheck) error {
	for _, check := range checks {
		name := textbuf.Join(check.path, " > ")
		got, found := exabgpMember(document, check.path...)
		if !found {
			return fmt.Errorf("%s is absent from %v", name, document)
		}
		want, err := decodeExaBGPLine(check.want)
		if err != nil {
			return fmt.Errorf("the value wanted for %s: %w", name, err)
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("%s is %v, want %s", name, got, check.want)
		}
	}
	return nil
}
