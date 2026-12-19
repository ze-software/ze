// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_check_migrated.go -- the registration of this check

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	migratedVerbHas   = "has"
	migratedVerbLacks = "lacks"
)

// migratedJudge answers why the text of the checked file does not hold one
// check, or nil.
type migratedJudge func(content string) error

// migratedCheck is one parsed line of a checks file.
type migratedCheck struct {
	number int
	text   string
	judge  migratedJudge
}

// exabgpCheckMigratedDriver implements
// `le test fixture exabgp/check-migrated <file> <checks-file>`. It reads the file
// once: what a finished migration wrote does not change, so nothing is waited for.
func exabgpCheckMigratedDriver(_ context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: exabgp/check-migrated <file> <checks-file>")
	}
	path := args[0]
	content, err := os.ReadFile(path) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return fmt.Errorf("read the migrated file: %w", err)
	}
	rules, err := os.ReadFile(args[1])
	if err != nil {
		return fmt.Errorf("read the checks: %w", err)
	}
	checks, err := parseMigratedChecks(string(rules))
	if err != nil {
		return fmt.Errorf("%s: %w", args[1], err)
	}
	if err := judgeMigrated(string(content), checks); err != nil {
		return fmt.Errorf("%s: %w:\n%s", path, err, content)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: ").Str(path).Str(" holds ").Int(int64(len(checks))).Str(" checks\n").StdOut()
}

// judgeMigrated answers the first check content does not hold.
func judgeMigrated(content string, checks []migratedCheck) error {
	for _, check := range checks {
		if err := check.judge(content); err != nil {
			return fmt.Errorf("check on line %d %q: %w", check.number, check.text, err)
		}
	}
	return nil
}

// parseMigratedChecks reads every line of a checks file.
func parseMigratedChecks(rules string) ([]migratedCheck, error) {
	var checks []migratedCheck
	number := 0
	for line := range strings.Lines(rules) {
		number++
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		if strings.HasPrefix(text, "#") {
			continue
		}
		judge, err := parseMigratedCheck(text)
		if err != nil {
			return nil, fmt.Errorf("line %d %q: %w", number, text, err)
		}
		checks = append(checks, migratedCheck{number: number, text: text, judge: judge})
	}
	if len(checks) == 0 {
		return nil, errors.New("it holds no check, so nothing would be checked")
	}
	return checks, nil
}

func parseMigratedCheck(text string) (migratedJudge, error) {
	verb, rest, _ := strings.Cut(text, " ")
	rest = strings.TrimSpace(rest)
	switch verb {
	case migratedVerbHas, migratedVerbLacks:
		return migratedTextJudge(verb, rest)
	case "matches":
		return migratedPatternJudge(rest)
	case "endpoint":
		return migratedScopeJudge(rest, migratedEndpoint)
	case "section":
		return migratedScopeJudge(rest, migratedSection)
	default: // an author can write any word
		return nil, errors.New("unknown check: want has, lacks, matches, endpoint or section")
	}
}

// migratedTextJudge checks that a text is present or absent.
func migratedTextJudge(verb, want string) (migratedJudge, error) {
	if want == "" {
		return nil, fmt.Errorf("%s needs a text", verb)
	}
	switch verb {
	case migratedVerbHas:
		return func(content string) error {
			if strings.Contains(content, want) {
				return nil
			}
			return fmt.Errorf("%q is absent", want)
		}, nil
	case migratedVerbLacks:
		return func(content string) error {
			if strings.Contains(content, want) {
				return fmt.Errorf("%q is present", want)
			}
			return nil
		}, nil
	default: // the word comes from the author's line
		return nil, fmt.Errorf("want has or lacks, got %q", verb)
	}
}

func migratedPatternJudge(want string) (migratedJudge, error) {
	if want == "" {
		return nil, errors.New("matches needs a regular expression")
	}
	pattern, err := regexp.Compile(want)
	if err != nil {
		return nil, fmt.Errorf("the regular expression: %w", err)
	}
	return func(content string) error {
		if pattern.MatchString(content) {
			return nil
		}
		return errors.New("nothing matches")
	}, nil
}

// migratedScopeJudge applies a has or lacks to the part of the file that scope
// answers. A part that is not there fails a lacks too: an absent endpoint would
// otherwise prove that its block holds no forbidden leaf.
func migratedScopeJudge(rest string, scope func(content, name string) (string, error)) (migratedJudge, error) {
	name, condition, found := strings.Cut(rest, " ")
	if !found {
		return nil, errors.New("want a name, then has or lacks, then a text")
	}
	verb, want, _ := strings.Cut(strings.TrimSpace(condition), " ")
	judge, err := migratedTextJudge(verb, strings.TrimSpace(want))
	if err != nil {
		return nil, err
	}
	return func(content string) error {
		part, err := scope(content, name)
		if err != nil {
			return err
		}
		return judge(part)
	}, nil
}

// migratedEndpoint answers the body of `endpoint <name> { ... }`: the lines
// between the one that opens it and the closing brace at the same indentation,
// which is how the migration writes a block.
func migratedEndpoint(content, name string) (string, error) {
	opening := "endpoint " + name + " {"
	var body textbuf.Buffer
	closing := ""
	for line := range strings.Lines(content) {
		text := strings.TrimRight(line, "\r\n")
		if closing != "" {
			if text == closing {
				return body.String(), nil
			}
			body.Str(line)
			continue
		}
		if strings.TrimSpace(text) == opening {
			closing = strings.TrimSuffix(text, opening) + "}"
		}
	}
	if closing == "" {
		return "", fmt.Errorf("no endpoint %s", name)
	}
	return "", fmt.Errorf("endpoint %s is never closed", name)
}

// migratedSection answers the file from the line that opens the top-level block
// name to its end, so a text any later block holds is seen too.
func migratedSection(content, name string) (string, error) {
	_, after, found := strings.Cut("\n"+content, "\n"+name+" {")
	if !found {
		return "", fmt.Errorf("no top-level block %s", name)
	}
	return after, nil
}
