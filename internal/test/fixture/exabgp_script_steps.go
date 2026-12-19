// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_script_fixture.go -- what each step does
// Related: after_files_fixture.go -- awaitFiles, the wait of a wait-file step

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

const (
	// exabgpLinesMax bounds how many lines one `lines` step reads.
	exabgpLinesMax = 1000
	// exabgpStatusMax is the largest status a process can exit with.
	exabgpStatusMax = 255
	// exabgpWaitPercent is the share of the budget of the test that the
	// `wait-file` steps of one script take together.
	exabgpWaitPercent = 80

	exabgpWordInto  = "into"
	exabgpWordElse  = "else"
	exabgpWordAlone = "alone"
)

// exabgpStepRun performs one step of a running script.
type exabgpStepRun func(ctx context.Context, s *exabgpScript) error

// exabgpStep is one parsed line of a steps file.
type exabgpStep struct {
	number int
	text   string
	run    exabgpStepRun
	// last marks a step that ends the script, so no step may follow it.
	last bool
	// marker and elseFile are the words of a `once` step, empty for any other.
	// parseExaBGPStepsFile leaves its run nil, and loadExaBGPSteps sets it.
	marker   string
	elseFile string
}

// loadExaBGPSteps reads a steps file, and the file each of its `once` steps
// names, before any step runs, so a misspelled line fails at the start and not
// after the steps above it. A file that a `once` step names holds no `once` of
// its own.
func loadExaBGPSteps(path string) ([]exabgpStep, error) {
	steps, err := parseExaBGPStepsFile(path)
	if err != nil {
		return nil, err
	}
	for index := range steps {
		marker, elseFile := steps[index].marker, steps[index].elseFile
		if elseFile == "" {
			continue
		}
		later, err := parseExaBGPStepsFile(elseFile)
		if err != nil {
			return nil, err
		}
		for _, step := range later {
			if step.elseFile != "" {
				return nil, fmt.Errorf("%s: line %d is a once step, and a once step starts this file", elseFile, step.number)
			}
		}
		steps[index].run = func(_ context.Context, s *exabgpScript) error { return s.once(marker, later) }
	}
	return steps, nil
}

// parseExaBGPStepsFile reads every line of one steps file.
func parseExaBGPStepsFile(path string) ([]exabgpStep, error) {
	content, err := os.ReadFile(path) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return nil, fmt.Errorf("read the steps: %w", err)
	}
	var steps []exabgpStep
	number := 0
	for line := range strings.Lines(string(content)) {
		number++
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		if strings.HasPrefix(text, "#") {
			continue
		}
		if len(steps) > 0 && steps[len(steps)-1].last {
			return nil, fmt.Errorf("%s line %d %q never runs: line %d ends the script", path, number, text, steps[len(steps)-1].number)
		}
		step, err := parseExaBGPStep(text)
		if err != nil {
			return nil, fmt.Errorf("%s line %d %q: %w", path, number, text, err)
		}
		step.number, step.text = number, text
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("%s holds no step; write drain for a script that only reads", path)
	}
	return steps, nil
}

// parseExaBGPStep reads one line. The verb is the text before the first space.
func parseExaBGPStep(text string) (exabgpStep, error) {
	verb, rest, _ := strings.Cut(text, " ")
	rest = strings.TrimSpace(rest)
	switch verb {
	case "wait-file":
		return parseExaBGPPath(rest, func(ctx context.Context, s *exabgpScript, path string) error { return s.awaitFile(ctx, path) })
	case "touch-file":
		return parseExaBGPPath(rest, func(_ context.Context, _ *exabgpScript, path string) error { return busWriteAtomicFile(path, "go\n") })
	case "send":
		if rest == "" {
			return exabgpStep{}, errors.New("want `send <line>`")
		}
		return exabgpStep{run: func(_ context.Context, s *exabgpScript) error { return s.send(rest) }}, nil
	case "answer":
		return parseExaBGPAnswer(rest)
	case "lines":
		return parseExaBGPLines(rest)
	case "until":
		return parseExaBGPUntil(rest)
	case "until-update":
		return parseExaBGPUntilUpdate(rest)
	case "ppid":
		return parseExaBGPParent(rest)
	case "record":
		return parseExaBGPRecord(rest)
	case "once":
		return parseExaBGPOnce(rest)
	case "exit":
		return parseExaBGPExit(rest)
	case "drain":
		if rest != "" {
			return exabgpStep{}, errors.New("drain takes no word")
		}
		return exabgpStep{last: true, run: func(ctx context.Context, s *exabgpScript) error { return s.drain(ctx) }}, nil
	default: // an author can write any word
		return exabgpStep{}, errors.New("unknown step: want wait-file, touch-file, send, answer, lines, until, until-update, ppid, record, once, exit or drain")
	}
}

func parseExaBGPPath(rest string, act func(ctx context.Context, s *exabgpScript, path string) error) (exabgpStep, error) {
	words := strings.Fields(rest)
	if len(words) != 1 {
		return exabgpStep{}, errors.New("want one file name")
	}
	return exabgpStep{run: func(ctx context.Context, s *exabgpScript) error { return act(ctx, s, words[0]) }}, nil
}

// exabgpInto reads the closing `into <file>` of a step that stores what it read.
func exabgpInto(words []string) (string, error) {
	if len(words) != 2 {
		return "", errors.New("want `into <file>` at the end")
	}
	if words[0] != exabgpWordInto {
		return "", fmt.Errorf("want `into <file>` at the end, got %q", words[0])
	}
	return words[1], nil
}

// cutLast splits text around the last separator, so a separator inside the part
// before it stays there.
func cutLast(text, separator string) (before, after string, found bool) {
	index := strings.LastIndex(text, separator)
	if index < 0 {
		return text, "", false
	}
	return strings.TrimSpace(text[:index]), strings.TrimSpace(text[index+len(separator):]), true
}

// exabgpAnswer is what one `answer` step accepts.
type exabgpAnswer struct {
	// want is the terminator that ends the answer: done or error.
	want string
	// alone refuses any line before the terminator.
	alone bool
	// into is the file that takes every line of the answer, or empty for none.
	into string
}

func parseExaBGPAnswer(rest string) (exabgpStep, error) {
	words := strings.Fields(rest)
	if len(words) == 0 {
		return exabgpStep{}, errors.New("want `answer done|error [alone] [into <file>]`")
	}
	answer := exabgpAnswer{want: words[0]}
	if !exabgpTerminator(answer.want) {
		return exabgpStep{}, fmt.Errorf("an answer ends with done or error, never with %q", answer.want)
	}
	words = words[1:]
	if len(words) > 0 && words[0] == exabgpWordAlone {
		answer.alone = true
		words = words[1:]
	}
	if len(words) > 0 {
		file, err := exabgpInto(words)
		if err != nil {
			return exabgpStep{}, err
		}
		answer.into = file
	}
	return exabgpStep{run: func(ctx context.Context, s *exabgpScript) error { return s.answer(ctx, answer) }}, nil
}

func parseExaBGPLines(rest string) (exabgpStep, error) {
	words := strings.Fields(rest)
	if len(words) == 0 {
		return exabgpStep{}, errors.New("want `lines <count> into <file>`")
	}
	count, err := strconv.Atoi(words[0])
	if err != nil {
		return exabgpStep{}, fmt.Errorf("the count of lines: %w", err)
	}
	if count < 1 {
		return exabgpStep{}, fmt.Errorf("a count of %d reads nothing", count)
	}
	if count > exabgpLinesMax {
		return exabgpStep{}, fmt.Errorf("a count of %d is above %d", count, exabgpLinesMax)
	}
	file, err := exabgpInto(words[1:])
	if err != nil {
		return exabgpStep{}, err
	}
	return exabgpStep{run: func(ctx context.Context, s *exabgpScript) error { return s.storeLines(ctx, count, file) }}, nil
}

func parseExaBGPUntil(rest string) (exabgpStep, error) {
	text, file, found := cutLast(rest, " into ")
	if !found {
		return exabgpStep{}, errors.New("want `until <text> into <file>`")
	}
	accept := func(line string) (bool, error) { return strings.Contains(line, text), nil }
	return exabgpStep{run: func(ctx context.Context, s *exabgpScript) error { return s.until(ctx, accept, file) }}, nil
}

func parseExaBGPUntilUpdate(rest string) (exabgpStep, error) {
	usage := errors.New("want `until-update <text> from <address> into <file>`")
	event, file, found := cutLast(rest, " into ")
	if !found {
		return exabgpStep{}, usage
	}
	text, sender, found := cutLast(event, " from ")
	if !found {
		return exabgpStep{}, usage
	}
	peer, err := netip.ParseAddr(sender)
	if err != nil {
		return exabgpStep{}, fmt.Errorf("the peer: %w", err)
	}
	accept := func(line string) (bool, error) { return exabgpUpdateFrom(line, text, peer) }
	return exabgpStep{run: func(ctx context.Context, s *exabgpScript) error { return s.until(ctx, accept, file) }}, nil
}

func parseExaBGPParent(rest string) (exabgpStep, error) {
	file, err := exabgpInto(strings.Fields(rest))
	if err != nil {
		return exabgpStep{}, err
	}
	return exabgpStep{run: func(_ context.Context, _ *exabgpScript) error { return appendParentPID(file) }}, nil
}

// exabgpRecord is what one `record` step stores, and the marker it writes.
type exabgpRecord struct {
	file string
	// marks are the texts that must arrive in this order, each on a line of its
	// own, before touch is written. None means no marker.
	marks []string
	touch string
}

func parseExaBGPRecord(rest string) (exabgpStep, error) {
	target, marks, marked := strings.Cut(rest, " mark ")
	file, err := exabgpInto(strings.Fields(target))
	if err != nil {
		return exabgpStep{}, err
	}
	record := exabgpRecord{file: file}
	if marked {
		texts, touch, found := cutLast(marks, " touch ")
		if !found {
			return exabgpStep{}, errors.New("want `record into <file> [mark <text> [then <text>] touch <file>]`")
		}
		first, second, two := strings.Cut(texts, " then ")
		record.marks, record.touch = []string{strings.TrimSpace(first)}, touch
		if two {
			record.marks = append(record.marks, strings.TrimSpace(second))
		}
	}
	return exabgpStep{last: true, run: func(ctx context.Context, s *exabgpScript) error { return s.record(ctx, record) }}, nil
}

func parseExaBGPOnce(rest string) (exabgpStep, error) {
	usage := errors.New("want `once <file> else <steps-file>`")
	words := strings.Fields(rest)
	if len(words) != 3 {
		return exabgpStep{}, usage
	}
	if words[1] != exabgpWordElse {
		return exabgpStep{}, usage
	}
	return exabgpStep{marker: words[0], elseFile: words[2]}, nil
}

func parseExaBGPExit(rest string) (exabgpStep, error) {
	status, err := strconv.Atoi(rest)
	if err != nil {
		return exabgpStep{}, fmt.Errorf("the exit status: %w", err)
	}
	if status < 0 {
		return exabgpStep{}, fmt.Errorf("exit status %d is below 0", status)
	}
	if status > exabgpStatusMax {
		return exabgpStep{}, fmt.Errorf("exit status %d is above %d", status, exabgpStatusMax)
	}
	return exabgpStep{last: true, run: func(_ context.Context, s *exabgpScript) error {
		s.status = status
		return nil
	}}, nil
}
