// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the scenarios these readers judge
// Related: vppifacebgpcheck.go -- the states built from these answers

package testdeployment

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// linuxLink is one device of `ip -j addr show`. Flags holds its link state, and
// Kind is "ether" for a TAP and "none" for a TUN.
type linuxLink struct {
	Name      string   `json:"ifname"`
	Index     int      `json:"ifindex"`
	Kind      string   `json:"link_type"`
	Flags     []string `json:"flags"`
	Addresses []struct {
		Local  string `json:"local"`
		Length int    `json:"prefixlen"`
		Scope  string `json:"scope"`
	} `json:"addr_info"`
}

// holds says whether the device has the address, written as address/length.
func (l *linuxLink) holds(address string) bool {
	for _, one := range l.Addresses {
		if joined(one.Local, "/", strconv.Itoa(one.Length)) == address {
			return true
		}
	}
	return false
}

// decodeLinuxLinks reads every device by name. A container always has lo, so an
// answer with no device is an answer that was not understood.
func decodeLinuxLinks(output string) (map[string]linuxLink, error) {
	var rows []linuxLink
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return nil, fmt.Errorf("decode the devices Linux lists: %w", err)
	}
	links := make(map[string]linuxLink, len(rows))
	for i := range rows {
		links[rows[i].Name] = rows[i]
	}
	if len(links) == 0 {
		return nil, errors.New("the answer of Linux lists no device, not even lo")
	}
	return links, nil
}

// decodeFRRStates reads `show bgp neighbors json`: the state of each session by
// the address of the neighbor.
func decodeFRRStates(output string) (map[string]string, error) {
	var rows map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return nil, fmt.Errorf("decode the BGP neighbors FRR lists: %w", err)
	}
	states := make(map[string]string, len(rows))
	for address, raw := range rows {
		// FRR puts facts of the whole instance, which are no objects, beside
		// the neighbors.
		if !strings.HasPrefix(string(raw), "{") {
			continue
		}
		var row struct {
			State string `json:"bgpState"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, fmt.Errorf("decode the BGP neighbor %s of FRR: %w", address, err)
		}
		if row.State != "" {
			states[address] = row.State
		}
	}
	if len(states) == 0 {
		return nil, errors.New("the answer of FRR lists no BGP neighbor")
	}
	return states, nil
}

// zeDiagnostic is one diagnostic of `show doctor | json`.
type zeDiagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Help     string `json:"help"`
	Fix      string `json:"fix"`
}

func (f *zeDiagnostic) names(word string) bool {
	return strings.Contains(joined(f.Message, " ", f.Help), word)
}

// decodeFindings answers the findings of one code. An answer with no list of
// diagnostics is an error, never a router with no finding.
func decodeFindings(output, code string) ([]zeDiagnostic, error) {
	var document struct {
		Diagnostics *[]zeDiagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return nil, fmt.Errorf("decode the findings of Ze: %w", err)
	}
	if document.Diagnostics == nil {
		return nil, errors.New("the answer of Ze holds no list of diagnostics")
	}
	var found []zeDiagnostic
	for _, finding := range *document.Diagnostics {
		if finding.Code == code {
			found = append(found, finding)
		}
	}
	return found, nil
}

// findingLacks answers what is wrong with the finding about subject, and
// nothing when it is right. Exactly one finding must name the subject.
func findingLacks(found []zeDiagnostic, want *zeDiagnostic, subject string, words ...string) string {
	var about []zeDiagnostic
	for i := range found {
		if found[i].names(subject) {
			about = append(about, found[i])
		}
	}
	if len(about) != 1 {
		return joined("Ze has ", strconv.Itoa(len(about)), " findings of ", want.Code, " that name ", subject,
			" and ", strconv.Itoa(len(found)), " in all, want 1")
	}
	one := &about[0]
	if one.Severity != want.Severity {
		return joined(want.Code, " is of severity ", one.Severity, ", want ", want.Severity)
	}
	if want.Fix != "" && one.Fix != want.Fix {
		return joined(want.Code, " has the fix ", strconv.Quote(one.Fix), ", want ", strconv.Quote(want.Fix))
	}
	for _, word := range words {
		if !one.names(word) {
			return joined(want.Code, " does not name ", word, ": ", one.Message)
		}
	}
	return ""
}

// vppFIBWinner answers the source VPP forwards the exact prefix by, read from
// `show ip fib <prefix>`, or nothing when VPP has no route for that prefix. VPP
// then prints the shorter route it falls back to, under another heading.
func vppFIBWinner(output, prefix string) string {
	inEntry := false
	for line := range strings.SplitSeq(output, "\n") {
		source, rest, more := strings.Cut(strings.TrimSpace(line), " ")
		if !more {
			continue
		}
		if source == prefix {
			inEntry = true
			continue
		}
		if !inEntry {
			continue
		}
		_, flags, found := strings.Cut(rest, "src-flags:")
		if found && strings.Contains(flags, "active") {
			return source
		}
	}
	return ""
}
