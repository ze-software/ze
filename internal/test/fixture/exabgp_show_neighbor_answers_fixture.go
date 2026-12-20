// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_show_neighbor_answers.go -- the registration of this check
// Related: exabgp_document.go -- how a member of an answer is read

package fixture

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	showNeighborUsage = "usage: exabgp/show-neighbor-answers <directory>"
	// showNeighborSecret is the TCP MD5 password the config gives the peer whose
	// configuration is asked for.
	showNeighborSecret = "SYNTHETIC-SHOW-NEIGHBOR-SECRET"
	// showNeighborSummaryHeader is the first line ExaBGP 5.0.15 prints.
	showNeighborSummaryHeader = "Peer            AS        up/down state       |     #sent     #recvd"

	showNeighborFSM         = "fsm"
	showNeighborPrefixes    = "prefixes"
	showNeighborEstablished = "ESTABLISHED"
	showNeighborIdle        = "IDLE"
	showNeighborDisabled    = "DISABLED"
)

// showNeighborAnswer is one file a script stored and what its lines must be.
type showNeighborAnswer struct {
	file  string
	judge func(lines []string) error
}

// showNeighborAnswers lists every stored answer of the three scripts: s4 speaks
// API 4, s6 speaks API 6, and scoped may send to 127.0.0.2 alone. The peer at
// 127.0.0.2 is established, 127.0.0.3 is down, and the operator shut down
// 127.0.0.4.
var showNeighborAnswers = []showNeighborAnswer{
	{"s4.summary", judgeNeighborSummary},
	{"s4.extensive", judgeNeighborExtensive},
	{"s4.config", judgeNeighborConfiguration},
	{"s4.json", judgeNeighborRowsV4},
	{"s4.disack", judgeNeighborDone},
	{"s4.noack", judgeNeighborUnacknowledged},
	{"s4.enack", judgeNeighborDone},
	{"s4.ann", judgeNeighborDone},
	{"s6.json", judgeNeighborRowsV6},
	{"s6.one", judgeNeighborSecondOnly},
	{"s6.ann", judgeNeighborDone},
	{"scoped.show", judgeNeighborSecondOnly},
	{"scoped.denied", judgeNeighborDenied},
	{"scoped.status", judgeNeighborStatus},
}

// showNeighborAnswersDriver implements
// `le test fixture exabgp/show-neighbor-answers <directory>`. It reads each file
// once: the scripts published them before the marker the .ci waited for.
func showNeighborAnswersDriver(_ context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(showNeighborUsage)
	}
	for _, answer := range showNeighborAnswers {
		lines, err := readExaBGPLines(filepath.Join(args[0], answer.file))
		if err != nil {
			return err
		}
		if err := answer.judge(lines); err != nil {
			return fmt.Errorf("%s: %w; it holds %q", answer.file, err, lines)
		}
	}
	var tb textbuf.Buffer
	return tb.Str("OK: API 4, API 6, secret exclusion, ACK-disabled, and per-peer bus scoping verified\n").StdOut()
}

func judgeNeighborDone(lines []string) error {
	if slices.Equal(lines, []string{statusDone}) {
		return nil
	}
	return errors.New("want done alone")
}

// judgeNeighborDenied accepts a bare error: a reason would tell the script
// something about a peer it may not see.
func judgeNeighborDenied(lines []string) error {
	if slices.Equal(lines, []string{statusError}) {
		return nil
	}
	return errors.New("want error alone")
}

// neighborAnswerBody answers the lines before the closing done.
func neighborAnswerBody(lines []string) ([]string, error) {
	if len(lines) == 0 {
		return nil, errors.New("the answer is empty")
	}
	last := len(lines) - 1
	if lines[last] != statusDone {
		return nil, fmt.Errorf("the answer ends with %q, want done", lines[last])
	}
	return lines[:last], nil
}

// neighborAnswerLine answers the one line before the closing done.
func neighborAnswerLine(lines []string) (string, error) {
	body, err := neighborAnswerBody(lines)
	if err != nil {
		return "", err
	}
	if len(body) != 1 {
		return "", fmt.Errorf("%d lines before done, want one JSON document", len(body))
	}
	return body[0], nil
}

func judgeNeighborSummary(lines []string) error {
	body, err := neighborAnswerBody(lines)
	if err != nil {
		return err
	}
	if len(body) != 4 {
		return fmt.Errorf("%d lines before done, want the header and three peers", len(body))
	}
	if body[0] != showNeighborSummaryHeader {
		return fmt.Errorf("the header is not %q", showNeighborSummaryHeader)
	}
	// API 4 has no word for a peer the operator shut down: it reads idle.
	for index, want := range []struct {
		address string
		words   []string
	}{
		{addrLoopbackSecond, []string{"65002", stateEstablished}},
		{addrLoopbackThird, []string{"65003", linkStateDown, stateIdle}},
		{addrLoopbackFourth, []string{"65004", linkStateDown, stateIdle}},
	} {
		row := body[index+1]
		if !strings.HasPrefix(row, want.address) {
			return fmt.Errorf("row %d is not of %s: %q", index+1, want.address, row)
		}
		for _, word := range want.words {
			if !strings.Contains(row, word) {
				return fmt.Errorf("the row of %s lacks %q: %q", want.address, word, row)
			}
		}
	}
	return nil
}

// judgeNeighborTexts checks which texts a many-line answer holds and which it
// must not hold.
func judgeNeighborTexts(lines, required, forbidden []string) error {
	body, err := neighborAnswerBody(lines)
	if err != nil {
		return err
	}
	text := textbuf.Join(body, "\n")
	for _, want := range required {
		if !strings.Contains(text, want) {
			return fmt.Errorf("%q is absent", want)
		}
	}
	for _, leak := range forbidden {
		if strings.Contains(text, leak) {
			return fmt.Errorf("%q is present", leak)
		}
	}
	return nil
}

func judgeNeighborExtensive(lines []string) error {
	return judgeNeighborTexts(lines, []string{
		"Neighbor 127.0.0.2",
		"    Session                         Local",
		"    Setup                           Local          Remote",
		"    Capability                      Local          Remote",
		"    Families                        Local          Remote        Add-Path",
		"    Message Statistic                Sent        Received",
		showNeighborEstablished,
		addrTestNet1Second,
		exabgpFamilyIPv4,
	}, []string{addrLoopbackThird, addrLoopbackFourth})
}

// judgeNeighborConfiguration checks the allow-list of the configuration view:
// what it prints, and that it names no secret, no program of another endpoint
// and no other peer.
func judgeNeighborConfiguration(lines []string) error {
	return judgeNeighborTexts(lines, []string{
		"neighbor 127.0.0.4 {",
		"    local-address 127.0.0.1;",
		"    local-as 65001;",
		"    peer-as 65004;",
		"    family {",
		"        ipv4 unicast;",
	}, []string{
		showNeighborSecret, "md5", "exabgp/script", "s6.steps", "scoped.steps",
		addrLoopbackSecond, addrLoopbackThird,
	})
}

// neighborRows reads one JSON array of peers and answers its rows by address.
// Each address MUST be there, and no other row.
func neighborRows(line string, addresses ...string) (map[string]any, error) {
	document, err := decodeExaBGPLine(line)
	if err != nil {
		return nil, err
	}
	list, isList := document.([]any)
	if !isList {
		return nil, errors.New("the answer is no JSON array")
	}
	if len(list) != len(addresses) {
		return nil, fmt.Errorf("%d rows, want %d", len(list), len(addresses))
	}
	rows := make(map[string]any, len(list))
	for _, address := range addresses {
		index := slices.IndexFunc(list, func(row any) bool {
			return exabgpMemberIs(row, address, exabgpKeyPeer, fieldAddress)
		})
		if index < 0 {
			return nil, fmt.Errorf("no row of %s", address)
		}
		rows[address] = list[index]
	}
	return rows, nil
}

// requireNeighborFSM checks the FSM word of each row.
func requireNeighborFSM(rows map[string]any, words map[string]string) error {
	for address, want := range words {
		if !exabgpMemberIs(rows[address], want, showNeighborFSM) {
			return fmt.Errorf("the row of %s is not %s: %v", address, want, rows[address])
		}
	}
	return nil
}

func judgeNeighborRowsV4(lines []string) error {
	line, err := neighborAnswerLine(lines)
	if err != nil {
		return err
	}
	rows, err := neighborRows(line, addrLoopbackSecond, addrLoopbackThird, addrLoopbackFourth)
	if err != nil {
		return err
	}
	for address, row := range rows {
		if _, found := exabgpMember(row, showNeighborPrefixes); found {
			return fmt.Errorf("the API 4 row of %s holds prefixes, which 5.0.15 has not", address)
		}
	}
	if !exabgpMemberIs(rows[addrLoopbackSecond], addrTestNet1Second, exabgpKeyPeer, "id") {
		return fmt.Errorf("the row of %s has not the peer id %s", addrLoopbackSecond, addrTestNet1Second)
	}
	return requireNeighborFSM(rows, map[string]string{
		addrLoopbackSecond: showNeighborEstablished,
		addrLoopbackThird:  showNeighborIdle,
		addrLoopbackFourth: showNeighborIdle,
	})
}

func judgeNeighborRowsV6(lines []string) error {
	line, err := neighborAnswerLine(lines)
	if err != nil {
		return err
	}
	rows, err := neighborRows(line, addrLoopbackSecond, addrLoopbackThird, addrLoopbackFourth)
	if err != nil {
		return err
	}
	if _, found := exabgpMember(rows[addrLoopbackSecond], showNeighborPrefixes); !found {
		return fmt.Errorf("the API 6 row of %s holds no prefixes", addrLoopbackSecond)
	}
	for _, address := range []string{addrLoopbackThird, addrLoopbackFourth} {
		if !exabgpMemberIs(rows[address], linkStateDown, eventState) {
			return fmt.Errorf("the row of %s is not down: %v", address, rows[address])
		}
	}
	return requireNeighborFSM(rows, map[string]string{
		addrLoopbackSecond: showNeighborEstablished,
		addrLoopbackThird:  showNeighborIdle,
		addrLoopbackFourth: showNeighborDisabled,
	})
}

func judgeNeighborSecondOnly(lines []string) error {
	line, err := neighborAnswerLine(lines)
	if err != nil {
		return err
	}
	_, err = neighborRows(line, addrLoopbackSecond)
	return err
}

// judgeNeighborUnacknowledged reads the answer of a script that turned its
// acknowledgments off: the array still comes, and no done follows it.
func judgeNeighborUnacknowledged(lines []string) error {
	if len(lines) != 1 {
		return fmt.Errorf("%d lines, want the array alone", len(lines))
	}
	_, err := neighborRows(lines[0], addrLoopbackSecond)
	return err
}

func judgeNeighborStatus(lines []string) error {
	line, err := neighborAnswerLine(lines)
	if err != nil {
		return err
	}
	document, err := decodeExaBGPLine(line)
	if err != nil {
		return err
	}
	member, found := exabgpMember(document, "peers")
	if !found {
		return errors.New("the status names no peers")
	}
	peers, isObject := member.(map[string]any)
	if !isObject {
		return errors.New("the peers of the status are no JSON object")
	}
	if len(peers) != 1 {
		return fmt.Errorf("the status shows %d peers, want 127.0.0.2 alone", len(peers))
	}
	for name := range peers {
		if !strings.Contains(name, "neighbor 127.0.0.2 ") {
			return fmt.Errorf("the status shows %q, want 127.0.0.2 alone", name)
		}
	}
	return nil
}
