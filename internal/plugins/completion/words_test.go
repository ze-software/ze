package completion

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	cli "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
)

func TestWordsShowProducesTabSeparatedOutput(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, []string{"show"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}

	output := buf.String()
	if output == "" {
		t.Fatal("expected non-empty output for 'show' tree")
	}

	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			t.Errorf("expected tab-separated pair, got: %q", line)
		}
		if parts[0] == "" {
			t.Errorf("empty word in line: %q", line)
		}
		if parts[1] == "" {
			t.Errorf("empty description in line: %q", line)
		}
	}
}

func TestWordsShowProducesOutput(t *testing.T) {
	var buf bytes.Buffer

	writeWords(&buf, []string{"show"})

	if strings.TrimSpace(buf.String()) == "" {
		t.Fatal("expected non-empty output for show context")
	}
}

func TestWordsDeepPath(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, []string{"show", "bgp", "rib", "rpf"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}

	output := buf.String()
	if output == "" {
		t.Fatal("expected non-empty output for 'show bgp rib rpf' keywords")
	}
	for _, want := range []string{"family\t", "address\t"} {
		if !strings.Contains(output, want) {
			t.Errorf("expected %q in show bgp rib rpf completions, got: %s", want, output)
		}
	}

	// Verify the show bgp subjects are offered and retired subcommands stay
	// absent. The BGP peers are their own subject, `show bgp peer`
	// (docs/architecture/api/commands.md, Design decisions, the 2026-12-14
	// rows), so `peer` is a child of `show bgp` beside `rib`.
	buf.Reset()
	code = writeWords(&buf, []string{"show", "bgp"})
	if code != 0 {
		t.Fatalf("expected exit 0 for 'show bgp', got %d", code)
	}
	bgpOut := buf.String()
	for _, subject := range []string{"rib\t", "peer\t"} {
		if !strings.Contains(bgpOut, subject) {
			t.Errorf("expected subject %q in show bgp subcommands, got: %s", subject, bgpOut)
		}
	}
	for _, retired := range []string{"family\t", "health\t"} {
		if strings.Contains(bgpOut, retired) {
			t.Errorf("retired subcommand %q must not appear in show bgp completions, got: %s", retired, bgpOut)
		}
	}

	// The word after `show bgp peer` is its peer selector (`show bgp peer edge1`
	// runs as `show bgp peer | limit peer edge1`), a name only the running
	// daemon knows. The subject declares no child command, leaf or value hint,
	// so offline shell completion offers nothing after it.
	buf.Reset()
	code = writeWords(&buf, []string{"show", "bgp", "peer"})
	if code != 0 {
		t.Fatalf("expected exit 0 for 'show bgp peer', got %d", code)
	}
	if buf.String() != "" {
		t.Errorf("expected empty output after 'show bgp peer', whose next word is a peer selector, got: %q", buf.String())
	}
}

func TestWordsInvalidPath(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, []string{"show", "nonexistent"})
	if code != 0 {
		t.Fatalf("expected exit 0 for invalid path, got %d", code)
	}

	if buf.String() != "" {
		t.Errorf("expected empty output for invalid path, got: %q", buf.String())
	}
}

func TestWordsEmptyArgs(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, nil)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
}

func TestWordsUnknownContext(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, []string{"unknown"})
	if code != 0 {
		t.Fatalf("expected exit 0 for unknown context, got %d", code)
	}

	if buf.String() != "" {
		t.Errorf("expected empty output for unknown context, got: %q", buf.String())
	}
}

// TestWordsShowBGPRibOffersFamiliesOnlyAtLimitFamily asks where the address
// families are offered for `show bgp rib`: at the value position of its
// `| limit family` key, from the address-family value kind, and never as a
// positional word after the command.
//
// VALIDATES: AC-12 (spec-cli-command-rationalization-families): Tab after
// `show bgp rib | limit family ` offers the registered family names
// (ipv4/mpls-vpn, l2vpn/evpn), filtered by the typed prefix, to the
// interactive line over the `show` verb tree (the tree `ze completion words`
// builds; a shell has no pipe stage, the bar being its own metacharacter);
// `ze completion words show bgp rib` keeps its surviving child `rpf`, offers
// no retired subcommand, and offers no family, because a word after `show bgp
// rib` is the value of its default `| limit prefix` key, which a family name
// is not.
// PREVENTS: a positional family hint beside the `| limit family` value
// completion (a word the command refuses), and a family that the registry
// holds missing from the value position.
func TestWordsShowBGPRibOffersFamiliesOnlyAtLimitFamily(t *testing.T) {
	families := []string{"ipv4/mpls-vpn", "l2vpn/evpn"}
	// Control: the families this test looks for are registered, so their
	// absence from the positional words below is the completer's answer.
	for _, name := range families {
		if _, registered := family.LookupFamily(name); !registered {
			t.Fatalf("family %q is not registered in this test binary", name)
		}
	}

	var buf bytes.Buffer
	code := writeWords(&buf, []string{"show", "bgp", "rib"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	output := buf.String()

	// Surviving static child should be present, and retired subcommands absent.
	if !strings.Contains(output, "rpf\t") {
		t.Error("show bgp rib output missing static child 'rpf'")
	}
	for _, retired := range []string{"best\t", "status\t", "protocol\t"} {
		if strings.Contains(output, retired) {
			t.Errorf("show bgp rib output must not include retired subcommand %q", retired)
		}
	}
	for _, name := range families {
		if strings.Contains(output, name+"\t") {
			t.Errorf("show bgp rib offers the family %q as a positional word", name)
		}
	}

	tree, err := cli.BuildVerbCommandTree(command.VerbShow)
	if err != nil {
		t.Fatalf("BuildVerbCommandTree(show): %v", err)
	}
	completer := command.NewTreeCompleter(tree)
	offered := make(map[string]string)
	for _, s := range completer.Complete("show bgp rib | limit family ") {
		offered[s.Text] = s.Type
	}
	for _, name := range families {
		kind, found := offered[name]
		if !found {
			t.Errorf("show bgp rib | limit family <TAB> does not offer %q; offered %v", name, offered)
			continue
		}
		if kind != command.SuggestionValue {
			t.Errorf("show bgp rib | limit family <TAB> offers %q as %q, want %q", name, kind, command.SuggestionValue)
		}
	}

	var narrowed []string
	for _, s := range completer.Complete("show bgp rib | limit family l2vpn/") {
		narrowed = append(narrowed, s.Text)
	}
	if !slices.Contains(narrowed, "l2vpn/evpn") {
		t.Errorf("show bgp rib | limit family l2vpn/<TAB> = %v; want l2vpn/evpn", narrowed)
	}
	if slices.Contains(narrowed, "ipv4/mpls-vpn") {
		t.Errorf("show bgp rib | limit family l2vpn/<TAB> = %v; the typed prefix must filter out ipv4/mpls-vpn", narrowed)
	}
}

// VALIDATES: pipe operators are filtered from words output.
// PREVENTS: shell completion showing pipe operators as command suggestions.
// VALIDATES: AC-2 — ze completion words env get returns public env keys.
// PREVENTS: env context missing from shell completion path.
func TestWordsEnvGetIncludesPublicKeys(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, []string{"env", "get"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}

	output := buf.String()
	if output == "" {
		t.Fatal("expected non-empty output for 'env get' completion")
	}

	if !strings.Contains(output, "ze.log\t") {
		t.Error("env get output should contain 'ze.log' as a completable key")
	}

	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			t.Errorf("expected tab-separated pair, got: %q", line)
		}
	}
}

// VALIDATES: AC-3 — ze completion words show env get returns same catalog.
// PREVENTS: show-tree env path diverging from env context.
func TestWordsShowEnvGetIncludesPublicKeys(t *testing.T) {
	var buf bytes.Buffer
	code := writeWords(&buf, []string{"show", "env", "get"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}

	output := buf.String()
	if output == "" {
		t.Fatal("expected non-empty output for 'show env get' completion")
	}

	if !strings.Contains(output, "ze.log\t") {
		t.Error("show env get output should contain 'ze.log' as a completable key")
	}
}

// VALIDATES: AC-7 — env completion words never include Private entries.
// PREVENTS: private env vars leaking through shell completion.
func TestWordsEnvGetExcludesPrivate(t *testing.T) {
	var buf bytes.Buffer
	writeWords(&buf, []string{"env", "get"})
	output := buf.String()

	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) > 0 && strings.Contains(parts[0], "<") {
			t.Errorf("env completion should not contain angle-bracket key: %q", parts[0])
		}
	}
}

func TestWordsPipeOperatorsFiltered(t *testing.T) {
	var buf bytes.Buffer
	// "show" with no further path lists top-level commands.
	// TreeCompleter.Complete("") returns commands, not pipes.
	// But to be thorough, verify no pipe operators appear in any output.
	code := writeWords(&buf, []string{"show"})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}

	// Each record is `<candidate>\t<summary>`, and a candidate is judged whole.
	// `log` and `status` are pipe operators and also `show` children (`show
	// log`, `show status`): writeWords drops a suggestion by its type, never by
	// its name, so each of those children is offered once, as a command, and
	// no operator is offered.
	pipes := []string{"match", "count", "table", "no-more"}
	offered := map[string]int{}
	for record := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		candidate, _, _ := strings.Cut(record, "\t")
		offered[candidate]++
		if slices.Contains(pipes, candidate) {
			t.Errorf("words output should not contain pipe operator %q: record %q", candidate, record)
		}
	}
	for _, child := range []string{"log", "status"} {
		if offered[child] != 1 {
			t.Errorf("the show child %q, named like a pipe operator, is offered %d times, want once", child, offered[child])
		}
	}
}

// TestCompletionTreeCoversEveryCanonicalVerb asserts that `ze completion words
// <verb>` walks the tree rooted at that verb, for every verb command.Verbs
// holds, and consumes the verb from the path it returns. This is what the
// shell asks when an operator types `ze <verb> <TAB>`.
//
// The assertion is against the registry rather than a list of words. Until
// 2026-11-20 only `show` was answered here and every other verb completed
// solely behind the removed `ze run` wrapper, so `ze clear <TAB>` offered
// nothing.
func TestCompletionTreeCoversEveryCanonicalVerb(t *testing.T) {
	for verb := range command.Verbs {
		// A registered root of the same spelling owns the word, as in dispatch.
		if _, found, err := rootCommandTree(verb); err != nil {
			t.Fatalf("rootCommandTree(%q): %v", verb, err)
		} else if found {
			continue
		}
		tree, rest, err := completionTree([]string{verb, "alpha"})
		if err != nil {
			t.Fatalf("completionTree(%q): %v", verb, err)
		}
		if tree == nil {
			t.Errorf("completionTree(%q) returned no tree", verb)
			continue
		}
		if len(rest) != 1 || rest[0] != "alpha" {
			t.Errorf("completionTree(%q) rest = %v, want [alpha]: the verb roots the tree, so it leaves the path", verb, rest)
		}
	}
}

// VALIDATES: `ze clear <TAB>` offers nouns under clear through the real
// entry point, writeWords, with no `run` word in front.
// PREVENTS: a verb other than show completing nothing in the shell.
func TestWordsCompletesAVerbOtherThanShow(t *testing.T) {
	var buf bytes.Buffer
	if code := writeWords(&buf, []string{command.VerbClear, ""}); code != 0 {
		t.Fatalf("writeWords(clear): exit %d", code)
	}
	// The nouns under clear depend on which plugins this binary registers, so
	// the assertion is that the verb's tree answers, not which noun it holds.
	if !strings.Contains(buf.String(), "\t") {
		t.Errorf("`ze completion words clear` offers nothing:\n%s", buf.String())
	}
}

// VALIDATES: `run` is no completion subject. `ze run` was replaced by direct
// verb dispatch, so the shell has nothing to offer after it.
// PREVENTS: completion leading an operator into a command that only prints a
// deprecation error. A word that is neither a root nor a verb answers nothing.
func TestCompletionTreeAnswersNothingForRun(t *testing.T) {
	for _, word := range []string{"run", "not-a-verb"} {
		tree, _, err := completionTree([]string{word, command.VerbShow})
		if err != nil {
			t.Fatalf("completionTree(%q): %v", word, err)
		}
		if tree != nil {
			t.Errorf("completionTree(%q) returned a tree: the word names no command", word)
		}
	}
}
