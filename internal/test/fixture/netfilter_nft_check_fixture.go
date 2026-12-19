// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- judges one kernel nftables table against a file of checks
// Related: register_netfilter_nft_check.go -- the registration of this fixture
// Related: netfilter_fixture_firewall.go -- nftBlockLines and nftCounterPackets, which read the listing
// Related: netfilter_fixture_policy.go -- fwmarkOf, which reads an ip rule

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	nftCheckUsage = "netfilter/nft-check takes the kernel name of an inet table and a checks file"

	// The words of a checks file. nftTable, nftChain and nftRule open a line too.
	nftCheckSet      = "set"
	nftCheckIPRule   = "ip-rule"
	nftCheckHas      = "has"
	nftCheckLacks    = "lacks"
	nftCheckEmpty    = "empty"
	nftCheckOrder    = "order"
	nftCheckCount    = "count"
	nftCheckAtLeast  = "at-least"
	nftCheckPackets  = "packets"
	nftCheckZero     = "zero"
	nftCheckNonzero  = "nonzero"
	nftCheckSave     = "save"
	nftCheckEquals   = "equals"
	nftCheckAbove    = "above"
	nftCheckLookup   = "lookup"
	nftCheckMarkOf   = "mark-of"
	nftCheckAbsent   = "absent"
	nftCheckAnyOf    = "any-of "
	nftCheckNot      = "not "
	nftCheckAnd      = " && "
	nftCheckOr       = " || "
	nftCheckBefore   = " < "
	nftMarkStatement = "meta mark set "
	nftElements      = "elements ="
)

// nftSnapshot is the kernel state one run judges. The table is read once, so
// every check of a file sees the same ruleset and the same counters.
type nftSnapshot struct {
	listing string
	// ipRules answers the `ip rule` listing of family 4 or 6.
	ipRules func(family string) (string, error)
}

// nftCheck is one line of a checks file: where it stands, what it says, and the
// judgment it stands for.
type nftCheck struct {
	line  int
	text  string
	judge func(*nftSnapshot) error
}

// nftCheckTable lists one inet table of the kernel and judges the listing
// against the checks file. It reads once and never polls: a check that must
// hold when the step runs is red when it does not hold yet.
//
// The checks file holds one check a line; a blank line and a line opening with
// # are skipped, and a file with no check is refused. `has` finds whole words,
// so `80` is not found in `8080-8090`; `lacks` refuses any substring.
//
//	table has|lacks <text>
//	set <name> has|lacks <text>
//	set <name> empty
//	chain <name> has <match>
//	chain <name> order <match> < <match>
//	rule <match> count|at-least <n>
//	rule <match> packets zero|nonzero
//	rule <match> packets save|equals|above <file>
//	ip-rule 4|6 lookup <table> mark-of <match>
//	ip-rule 4|6 lookup <table> absent
//
// A <match> selects rules: clauses joined by &&, each a text the rule holds,
// `any-of <text> || <text>`, or `not <text>`. `order` requires every rule of
// the left match to stand before every rule of the right one. `packets` judges
// every selected rule; with a file it requires exactly one, because a file
// holds one count. `mark-of` requires an ip rule to the table whose fwmark is
// the mark the one selected rule sets.
func nftCheckTable(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(nftCheckUsage)
	}
	table, checksFile := args[0], args[1]
	raw, err := os.ReadFile(checksFile) //nolint:gosec // the .ci names its own file
	if err != nil {
		return fmt.Errorf("read the checks: %w", err)
	}
	checks, err := parseNFTChecks(string(raw))
	if err != nil {
		return fmt.Errorf("%s: %w", checksFile, err)
	}
	listing, err := nftCheckRead(ctx, "nft", "-n", "list", nftTable, nftFamilyInet, table)
	if err != nil {
		return err
	}
	var out textbuf.Buffer
	if err := out.Str(listing).StdOut(); err != nil {
		return fmt.Errorf("print the listing: %w", err)
	}
	snapshot := nftSnapshot{listing: listing, ipRules: func(family string) (string, error) {
		return nftCheckRead(ctx, "ip", "-"+family, nftRule, "show")
	}}
	if err := judgeNFTChecks(&snapshot, checks); err != nil {
		return fmt.Errorf("%s: %w", checksFile, err)
	}
	return out.Reset().Str("OK: ").Int(int64(len(checks))).Str(" checks of ").Str(checksFile).Byte('\n').StdOut()
}

// nftCheckRead runs nft or ip and answers what it printed. A failure carries
// what the tool said on standard error.
func nftCheckRead(ctx context.Context, name string, args ...string) (string, error) {
	out, err := netfilterCommandOutput(ctx, name, args...)
	if err == nil {
		return out, nil
	}
	command := name + " " + strings.Join(args, " ")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return "", fmt.Errorf("%s: %w: %s", command, err, strings.TrimSpace(string(exit.Stderr)))
	}
	return "", fmt.Errorf("%s: %w", command, err)
}

// judgeNFTChecks answers the first check that does not hold.
func judgeNFTChecks(snapshot *nftSnapshot, checks []nftCheck) error {
	for i := range checks {
		if err := checks[i].judge(snapshot); err != nil {
			return fmt.Errorf("line %d, %q does not hold: %w", checks[i].line, checks[i].text, err)
		}
	}
	return nil
}

func parseNFTChecks(text string) ([]nftCheck, error) {
	var checks []nftCheck
	number := 0
	for line := range strings.Lines(text) {
		number++
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		judge, err := parseNFTCheck(line)
		if err != nil {
			return nil, fmt.Errorf("line %d, %q: %w", number, line, err)
		}
		checks = append(checks, nftCheck{line: number, text: line, judge: judge})
	}
	if len(checks) == 0 {
		return nil, errors.New("the file holds no check")
	}
	return checks, nil
}

func parseNFTCheck(line string) (func(*nftSnapshot) error, error) {
	subject, rest, _ := strings.Cut(line, " ")
	switch subject {
	case nftTable:
		return parseNFTTableCheck(rest)
	case nftCheckSet:
		return parseNFTSetCheck(rest)
	case nftChain:
		return parseNFTChainCheck(rest)
	case nftRule:
		return parseNFTRuleCheck(rest)
	case nftCheckIPRule:
		return parseNFTIPRuleCheck(rest)
	}
	return nil, fmt.Errorf("a check opens with table, set, chain, rule or ip-rule, not %q", subject)
}

func parseNFTTableCheck(rest string) (func(*nftSnapshot) error, error) {
	judge, err := parseNFTTextCheck(rest)
	if err != nil {
		return nil, err
	}
	return func(s *nftSnapshot) error { return judge(strings.Split(s.listing, "\n")) }, nil
}

func parseNFTSetCheck(rest string) (func(*nftSnapshot) error, error) {
	name, words, _ := strings.Cut(rest, " ")
	judge := judgeNFTSetEmpty
	if words != nftCheckEmpty {
		var err error
		if judge, err = parseNFTTextCheck(words); err != nil {
			return nil, err
		}
	}
	return func(s *nftSnapshot) error {
		lines, err := nftBlockLines(s.listing, nftCheckSet, name)
		if err != nil {
			return err
		}
		return judge(lines)
	}, nil
}

func judgeNFTSetEmpty(lines []string) error {
	for _, line := range lines {
		if strings.Contains(line, nftElements) {
			return fmt.Errorf("the set holds %q", line)
		}
	}
	return nil
}

// parseNFTTextCheck reads `has <text>` or `lacks <text>`.
func parseNFTTextCheck(words string) (func([]string) error, error) {
	verb, text, _ := strings.Cut(words, " ")
	if text == "" {
		return nil, errors.New("want has or lacks, then a text")
	}
	switch verb {
	case nftCheckHas:
		return func(lines []string) error {
			for _, line := range lines {
				if nftHoldsWords(line, text) {
					return nil
				}
			}
			return fmt.Errorf("no line holds it in:\n%s", strings.Join(lines, "\n"))
		}, nil
	case nftCheckLacks:
		return func(lines []string) error {
			for _, line := range lines {
				if strings.Contains(line, text) {
					return fmt.Errorf("this line holds it: %q", line)
				}
			}
			return nil
		}, nil
	}
	return nil, fmt.Errorf("want has or lacks, not %q", verb)
}

// nftHoldsWords reports whether line holds text with no character of an
// address, a port or a name touching either end.
func nftHoldsWords(line, text string) bool {
	for start := 0; start < len(line); {
		at := strings.Index(line[start:], text)
		if at < 0 {
			return false
		}
		at += start
		end := at + len(text)
		opens := at == 0 || !nftWordOctet(line[at-1])
		closes := end == len(line) || !nftWordOctet(line[end])
		if opens && closes {
			return true
		}
		start = at + 1
	}
	return false
}

func nftWordOctet(octet byte) bool {
	switch {
	case octet >= '0' && octet <= '9', octet >= 'a' && octet <= 'z', octet >= 'A' && octet <= 'Z':
		return true
	}
	return strings.IndexByte("./:-_", octet) >= 0
}

func parseNFTChainCheck(rest string) (func(*nftSnapshot) error, error) {
	name, words, _ := strings.Cut(rest, " ")
	verb, text, _ := strings.Cut(words, " ")
	switch verb {
	case nftCheckHas:
		match, err := parseNFTMatch(text)
		if err != nil {
			return nil, err
		}
		return func(s *nftSnapshot) error {
			rules, err := nftChainRules(s.listing, name)
			if err != nil {
				return err
			}
			if len(match.selectFrom(rules)) == 0 {
				return fmt.Errorf("no rule of chain %s matches", name)
			}
			return nil
		}, nil
	case nftCheckOrder:
		sides := strings.Split(text, nftCheckBefore)
		if len(sides) != 2 {
			return nil, errors.New("order takes two matches with one < between them")
		}
		before, err := parseNFTMatch(sides[0])
		if err != nil {
			return nil, err
		}
		after, err := parseNFTMatch(sides[1])
		if err != nil {
			return nil, err
		}
		return func(s *nftSnapshot) error {
			rules, err := nftChainRules(s.listing, name)
			if err != nil {
				return err
			}
			return judgeNFTOrder(rules, before, after)
		}, nil
	}
	return nil, fmt.Errorf("chain takes has or order, not %q", verb)
}

func judgeNFTOrder(rules []string, before, after nftMatch) error {
	left, right := before.selectFrom(rules), after.selectFrom(rules)
	if len(left) == 0 {
		return errors.New("no rule matches the left side")
	}
	if len(right) == 0 {
		return errors.New("no rule matches the right side")
	}
	last, first := left[len(left)-1], right[0]
	if last >= first {
		return fmt.Errorf("rule %d %q does not stand before rule %d %q", last+1, rules[last], first+1, rules[first])
	}
	return nil
}

func parseNFTRuleCheck(rest string) (func(*nftSnapshot) error, error) {
	head, last := nftCutLastWord(rest)
	matchText, verb := nftCutLastWord(head)
	switch verb {
	case nftCheckCount, nftCheckAtLeast:
		return parseNFTRuleNumber(matchText, verb, last)
	case nftCheckPackets:
		return parseNFTRulePackets(matchText, last)
	case nftCheckSave, nftCheckEquals, nftCheckAbove:
		matchText, word := nftCutLastWord(matchText)
		if word != nftCheckPackets {
			return nil, fmt.Errorf("want packets before %s", verb)
		}
		return parseNFTRulePacketsFile(matchText, verb, last)
	}
	return nil, errors.New("a rule check ends with count <n>, at-least <n>, packets zero|nonzero, or packets save|equals|above <file>")
}

// nftCutLastWord answers the text before the last word, and the last word.
func nftCutLastWord(text string) (head, word string) {
	at := strings.LastIndexByte(text, ' ')
	if at < 0 {
		return "", text
	}
	return text[:at], text[at+1:]
}

func parseNFTRuleNumber(matchText, verb, number string) (func(*nftSnapshot) error, error) {
	match, err := parseNFTMatch(matchText)
	if err != nil {
		return nil, err
	}
	want, err := strconv.Atoi(number)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", verb, err)
	}
	if want < 1 {
		return nil, fmt.Errorf("%s takes 1 or more; write table lacks for an absence", verb)
	}
	return func(s *nftSnapshot) error {
		rules, err := nftTableRules(s.listing)
		if err != nil {
			return err
		}
		got := len(match.selectFrom(rules))
		holds := got == want
		if verb == nftCheckAtLeast {
			holds = got >= want
		}
		if !holds {
			return fmt.Errorf("%d rules match", got)
		}
		return nil
	}, nil
}

func parseNFTRulePackets(matchText, want string) (func(*nftSnapshot) error, error) {
	if want != nftCheckZero && want != nftCheckNonzero {
		return nil, fmt.Errorf("packets takes zero, nonzero, or save, equals or above with a file, not %q", want)
	}
	match, err := parseNFTMatch(matchText)
	if err != nil {
		return nil, err
	}
	return func(s *nftSnapshot) error {
		rules, err := nftTableRules(s.listing)
		if err != nil {
			return err
		}
		selected := match.selectFrom(rules)
		if len(selected) == 0 {
			return errors.New("no rule matches")
		}
		for _, index := range selected {
			packets, err := nftCounterPackets(rules[index])
			if err != nil {
				return err
			}
			if (packets == 0) != (want == nftCheckZero) {
				return fmt.Errorf("this rule counted %d packets: %q", packets, rules[index])
			}
		}
		return nil
	}, nil
}

func parseNFTRulePacketsFile(matchText, verb, path string) (func(*nftSnapshot) error, error) {
	match, err := parseNFTMatch(matchText)
	if err != nil {
		return nil, err
	}
	return func(s *nftSnapshot) error {
		rule, err := match.only(s.listing)
		if err != nil {
			return err
		}
		packets, err := nftCounterPackets(rule)
		if err != nil {
			return err
		}
		if verb == nftCheckSave {
			return writeAtomicFile(path, strconv.AppendUint(nil, packets, 10), 0o600)
		}
		raw, err := os.ReadFile(path) //nolint:gosec // the checks file names a file an earlier step saved
		if err != nil {
			return fmt.Errorf("read the saved count: %w", err)
		}
		saved, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
		if err != nil {
			return fmt.Errorf("read the saved count in %s: %w", path, err)
		}
		holds := packets == saved
		if verb == nftCheckAbove {
			holds = packets > saved
		}
		if !holds {
			return fmt.Errorf("the rule counted %d packets and %s holds %d", packets, path, saved)
		}
		return nil
	}, nil
}

func parseNFTIPRuleCheck(rest string) (func(*nftSnapshot) error, error) {
	family, words, _ := strings.Cut(rest, " ")
	if family != "4" && family != "6" {
		return nil, fmt.Errorf("ip-rule takes family 4 or 6, not %q", family)
	}
	lookup, words, _ := strings.Cut(words, " ")
	if lookup != nftCheckLookup {
		return nil, fmt.Errorf("want lookup after the family, not %q", lookup)
	}
	table, words, _ := strings.Cut(words, " ")
	if _, err := strconv.ParseUint(table, 10, 32); err != nil {
		return nil, fmt.Errorf("lookup table: %w", err)
	}
	if words == nftCheckAbsent {
		return func(s *nftSnapshot) error {
			rules, err := s.ipRulesTo(family, table)
			if err != nil {
				return err
			}
			if len(rules) != 0 {
				return fmt.Errorf("the kernel holds %q", rules[0])
			}
			return nil
		}, nil
	}
	verb, matchText, _ := strings.Cut(words, " ")
	if verb != nftCheckMarkOf {
		return nil, fmt.Errorf("want mark-of or absent after the table, not %q", verb)
	}
	match, err := parseNFTMatch(matchText)
	if err != nil {
		return nil, err
	}
	return func(s *nftSnapshot) error { return judgeNFTIPRuleMark(s, family, table, match) }, nil
}

func judgeNFTIPRuleMark(s *nftSnapshot, family, table string, match nftMatch) error {
	rule, err := match.only(s.listing)
	if err != nil {
		return err
	}
	_, statement, found := strings.Cut(rule, nftMarkStatement)
	if !found {
		return fmt.Errorf("the rule sets no mark: %q", rule)
	}
	word, _, _ := strings.Cut(statement, " ")
	want, err := strconv.ParseUint(word, 0, 32)
	if err != nil {
		return fmt.Errorf("the mark of %q: %w", rule, err)
	}
	rules, err := s.ipRulesTo(family, table)
	if err != nil {
		return err
	}
	for _, line := range rules {
		mark := fwmarkOf(line)
		if mark == "" {
			continue
		}
		got, err := strconv.ParseUint(mark, 0, 32)
		if err != nil {
			return fmt.Errorf("the fwmark of %q: %w", line, err)
		}
		if got == want {
			return nil
		}
	}
	return fmt.Errorf("no ip rule to table %s carries fwmark %s; the rules to it are %q", table, word, rules)
}

// ipRulesTo answers the ip rules of one family that look up the table.
func (s *nftSnapshot) ipRulesTo(family, table string) ([]string, error) {
	listing, err := s.ipRules(family)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(listing) == "" {
		// The kernel always holds the rule to the main table, so an empty
		// listing is a read that failed and proves no absence.
		return nil, errors.New("ip rule show printed nothing")
	}
	var rules []string
	for line := range strings.Lines(listing) {
		fields := strings.Fields(line)
		for i := 1; i < len(fields); i++ {
			if fields[i-1] == nftCheckLookup && fields[i] == table {
				rules = append(rules, strings.TrimSpace(line))
			}
		}
	}
	return rules, nil
}

// nftClause is one condition on a rule: it holds any of the texts, or none of
// them when negated.
type nftClause struct {
	texts   []string
	negated bool
}

// nftMatch selects the rules that meet every clause.
type nftMatch []nftClause

func parseNFTMatch(text string) (nftMatch, error) {
	var match nftMatch
	for part := range strings.SplitSeq(text, nftCheckAnd) {
		var clause nftClause
		if alternatives, found := strings.CutPrefix(part, nftCheckAnyOf); found {
			clause.texts = strings.Split(alternatives, nftCheckOr)
		} else {
			part, clause.negated = strings.CutPrefix(part, nftCheckNot)
			clause.texts = []string{part}
		}
		for _, want := range clause.texts {
			if strings.TrimSpace(want) == "" {
				return nil, errors.New("a match holds an empty text")
			}
			if strings.Contains(want, strings.TrimSpace(nftCheckOr)) {
				return nil, errors.New("|| stands only after any-of, with a space on both sides")
			}
			if strings.Contains(want, strings.TrimSpace(nftCheckAnd)) {
				return nil, errors.New("&& stands between two clauses, with a space on both sides")
			}
		}
		match = append(match, clause)
	}
	return match, nil
}

func (m nftMatch) holds(rule string) bool {
	for _, clause := range m {
		found := false
		for _, text := range clause.texts {
			if strings.Contains(rule, text) {
				found = true
				break
			}
		}
		if found == clause.negated {
			return false
		}
	}
	return true
}

// selectFrom answers the indexes of the rules that match, in order.
func (m nftMatch) selectFrom(rules []string) []int {
	var selected []int
	for i, rule := range rules {
		if m.holds(rule) {
			selected = append(selected, i)
		}
	}
	return selected
}

// only answers the one rule of the table that matches. A second one would make
// its counter or its mark a choice.
func (m nftMatch) only(listing string) (string, error) {
	rules, err := nftTableRules(listing)
	if err != nil {
		return "", err
	}
	selected := m.selectFrom(rules)
	if len(selected) != 1 {
		return "", fmt.Errorf("%d rules match, want exactly one", len(selected))
	}
	return rules[selected[0]], nil
}

// nftTableRules answers the rules of every chain in the listing, in its order.
func nftTableRules(listing string) ([]string, error) {
	var rules []string
	for line := range strings.Lines(listing) {
		header, opens := strings.CutSuffix(strings.TrimSpace(line), " {")
		if !opens {
			continue
		}
		name, isChain := strings.CutPrefix(header, nftChain+" ")
		if !isChain {
			continue
		}
		chain, err := nftChainRules(listing, name)
		if err != nil {
			return nil, err
		}
		rules = append(rules, chain...)
	}
	return rules, nil
}

// nftChainRules answers the rules of one chain, without the line that declares
// a base chain's hook and policy, which holds a verdict word and is no rule.
func nftChainRules(listing, chain string) ([]string, error) {
	lines, err := nftChainLines(listing, chain)
	if err != nil {
		return nil, err
	}
	rules := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "type ") && strings.Contains(line, " hook ") {
			continue
		}
		rules = append(rules, line)
	}
	return rules, nil
}
