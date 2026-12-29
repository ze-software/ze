// Design: docs/architecture/testing/ci-format.md — test runner framework
// Related: decoding_ci.go — the .ci reader for the decode suite

package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errMissingTypeLine                  = errors.New("missing type line")
	errMissingHexLine                   = errors.New("missing hex line")
	errMissingJsonLine                  = errors.New("missing json line")
	errMissingHexPayloadUseStdinPayload = errors.New("missing hex payload (use stdin=payload:hex= or decode=)")
	errMissingExpectJsonLine            = errors.New("missing expect=json: line")
)

// Message type constants.
// enumeration: exempt (the legacy decode test language permits these modes, including standalone nlri; it is not the show bgp decode type leaf)
const (
	msgTypeUpdate       = "update"
	msgTypeOpen         = "open"
	msgTypeNLRI         = "nlri"
	msgTypeNotification = "notification"
	msgTypeKeepalive    = "keepalive"
)

// decodingTest holds a single decoding test case.
type decodingTest struct {
	BaseTest // Embeds Name, Nick, Active, Error
	File     string
	// Label is what List shows: the exec= text, or a legacy file's type.
	Label string
	// Args is the argv run after the ze binary: an exec= line's words after
	// "ze", or the command a legacy .test or decode= file asks for.
	Args []string
	// Stdin is piped to the process; empty for a legacy file, whose payload is
	// the last word of Args.
	Stdin        string
	HexPayload   string
	ExpectedJSON string

	// ParseError marks a test file that could not be parsed at discovery time.
	// Discover records the file as a permanent failure and continues, so a
	// malformed file fails loudly instead of vanishing from the suite. The
	// runner short-circuits such tests without executing them.
	ParseError error

	// Results
	ActualJSON string
}

// DecodingTests manages decoding test discovery and execution.
type DecodingTests struct {
	*TestSet[*decodingTest]
	baseDir string
}

// NewDecodingTests creates a new decoding test manager.
func NewDecodingTests(baseDir string) *DecodingTests {
	return &DecodingTests{
		TestSet: NewTestSet[*decodingTest](),
		baseDir: baseDir,
	}
}

// Discover finds all .test and .ci files in the directory.
func (dt *DecodingTests) Discover(dir string) error {
	// Find both .test (legacy) and .ci (new format) files
	var files []string
	for _, ext := range []string{"*.test", "*.ci"} {
		pattern := filepath.Join(dir, ext)
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return err
		}
		files = append(files, matches...)
	}

	slices.Sort(files)
	ResetNickCounter()

	for _, testFile := range files {
		var test *decodingTest
		var err error

		if strings.HasSuffix(testFile, ".ci") {
			test, err = dt.parseCIFile(testFile)
		} else {
			test, err = dt.parseTestFile(testFile)
		}
		if err != nil {
			// A malformed file used to `continue` here: it disappeared from the
			// suite with no warning and no failure, so its coverage was silently
			// lost. Warn and record it as a permanent failure instead -- a guard
			// that neither denies nor speaks does not exist
			// (ai/rules/evidence.md). Mirrors EncodingTests.Discover.
			recordLogger().Warn("unparseable test file recorded as failure; continuing discovery",
				"file", filepath.Base(testFile), "error", err)
			base := filepath.Base(testFile)
			name := strings.TrimSuffix(base, filepath.Ext(base))
			test = &decodingTest{
				Name:       name,
				Nick:       GenerateNick(name),
				File:       testFile,
				ParseError: fmt.Errorf("parse %s: %w", testFile, err),
			}
		}
		dt.Add(test)
	}

	return nil
}

// parseTestFile parses a 3-line .test file.
func (dt *DecodingTests) parseTestFile(filePath string) (*decodingTest, error) {
	f, err := os.Open(filePath) //nolint:gosec // Test files from known directory
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)

	// Line 1: type [fam]
	if !scanner.Scan() {
		return nil, errMissingTypeLine
	}
	typeLine := strings.TrimSpace(scanner.Text())

	// Line 2: hex payload
	if !scanner.Scan() {
		return nil, errMissingHexLine
	}
	hexPayload := strings.TrimSpace(scanner.Text())

	// Line 3: expected JSON
	if !scanner.Scan() {
		return nil, errMissingJsonLine
	}
	expectedJSON := strings.TrimSpace(scanner.Text())

	// Parse type line: "update l2vpn/evpn" or "open"
	msgType, fam := parseTypeLine(typeLine)

	args, err := legacyDecodeArgs(msgType, fam, hexPayload)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSuffix(filepath.Base(filePath), ".test")
	return &decodingTest{
		Name:         name,
		Nick:         GenerateNick(name),
		File:         filePath,
		Label:        msgType,
		Args:         args,
		HexPayload:   hexPayload,
		ExpectedJSON: expectedJSON,
	}, nil
}

// parseTypeLine parses "update l2vpn/evpn" into type and family.
func parseTypeLine(line string) (msgType, family string) {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return msgTypeUpdate, ""
	}

	msgType = strings.ToLower(parts[0])
	if len(parts) >= 2 {
		family = textbuf.Join(parts[1:], " ")
	}
	return msgType, family
}

// List prints the tests Listed answers for sel, on the terms of Tests.List
// (overrides TestSet.List to show Label).
func (dt *DecodingTests) List(sel Selection) error {
	listed, err := dt.Listed(sel)
	if err != nil {
		return err
	}
	writeTestListHeader(sel, "decoding tests")
	total := len(listed)
	for i, t := range listed {
		var suffix textbuf.Buffer
		writeTestListLine(i+1, total, t.Nick, t.Name, suffix.Str(" (").Str(t.Label).Byte(')').String())
	}
	writeTestListFooter()
	return nil
}

// decodingRunner executes decoding tests.
type decodingRunner struct {
	tests   *DecodingTests
	baseDir string
	zePath  string
	colors  *Colors
	verdict RunVerdict
}

// NewDecodingRunner creates a decoding test runner.
func NewDecodingRunner(tests *DecodingTests, baseDir, zePath string) *decodingRunner {
	return &decodingRunner{
		tests:   tests,
		baseDir: baseDir,
		zePath:  zePath,
		colors:  NewColors(),
	}
}

// Verdict returns the three-way verdict from the last Run / RunVerdict call.
func (r *decodingRunner) Verdict() RunVerdict {
	return r.verdict
}

// Run executes selected tests in parallel with real-time progress display.
func (r *decodingRunner) Run(ctx context.Context, verbose, quiet bool) bool {
	return r.RunVerdict(ctx, verbose, quiet) == VerdictPass
}

// RunVerdict executes selected tests and returns the three-way RunVerdict.
func (r *decodingRunner) RunVerdict(ctx context.Context, verbose, quiet bool) RunVerdict {
	selected := r.tests.Selected()
	if len(selected) == 0 {
		fmt.Fprintln(os.Stdout, "examined nothing: 0 selected, 0 skipped") //nolint:errcheck // user output
		r.verdict = VerdictExaminedNothing
		return VerdictExaminedNothing
	}

	// Create parallel runner with generic type for direct test access
	runner := NewParallelRunner[*decodingTest](r.colors)
	runner.SetQuiet(quiet)
	runner.SetVerbose(verbose)
	runner.SetLabel("decode")
	runner.setNoHeader(true) // header managed by caller
	runner.SetBaseDir(r.baseDir)

	// Add tests to runner
	for _, test := range selected {
		runner.AddTestWithNick(test.Name, test.Nick, test, func(runCtx context.Context, t *decodingTest) (bool, error) {
			success := r.runTest(runCtx, t)
			if !success {
				return false, t.Error
			}
			return true, nil
		})
	}

	// Set failure callback for verbose output
	runner.SetOnFail(func(test *decodingTest, _ error) {
		fmt.Fprintf(os.Stdout, "%s %s: %v\n", r.colors.Red("✗"), test.Name, test.Error) //nolint:errcheck // user output
		if test.ActualJSON != "" {
			r.printJSONDiff(test)
		}
	})

	_ = runner.Run(ctx)
	r.verdict = runner.Verdict()
	return r.verdict
}

// runTest executes a single decoding test.
func (r *decodingRunner) runTest(ctx context.Context, test *decodingTest) bool {
	// A test file that failed to parse at discovery has no payload to decode.
	// Report the parse error as a hard failure without attempting execution
	// (see DecodingTests.Discover).
	if test.ParseError != nil {
		test.Error = test.ParseError
		return false
	}

	// Run command
	cmd := exec.CommandContext(ctx, r.zePath, test.Args...) //nolint:gosec // Test runner, argv from the suite's own .ci files
	if test.Stdin != "" {
		cmd.Stdin = strings.NewReader(test.Stdin)
	}
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err := cmd.Run()
	if err != nil {
		test.Error = fmt.Errorf("command failed: %w: %s", err, stderrBuf.String())
		return false
	}

	event, err := decodedEvent(stdoutBuf.Bytes())
	if err != nil {
		test.Error = err
		return false
	}
	test.ActualJSON = string(event)

	// Compare JSON (ignoring volatile fields)
	return r.compareJSON(test)
}

// decodedEvent answers the Ze event of the one message a
// `show bgp decode ... | json` answer carries: the `decoded` member of the
// only entry of `bgp-decode.messages`. An answer that is not that envelope,
// that holds other than one message, or whose message did not decode is
// refused with what it held, so a decode test never compares an answer it
// could not have read.
func decodedEvent(answer []byte) (json.RawMessage, error) {
	var envelope struct {
		Decode *struct {
			Messages []struct {
				Decoded json.RawMessage `json:"decoded"`
				Error   string          `json:"error"`
			} `json:"messages"`
		} `json:"bgp-decode"`
	}
	if err := json.Unmarshal(answer, &envelope); err != nil {
		return nil, fmt.Errorf("the decode answer is not JSON; the command must end in | json: %w: %s", err, answer)
	}
	if envelope.Decode == nil {
		return nil, fmt.Errorf("the decode answer holds no bgp-decode envelope: %s", answer)
	}
	messages := envelope.Decode.Messages
	if len(messages) != 1 {
		return nil, fmt.Errorf("the decode answer holds %d messages where one was decoded: %s", len(messages), answer)
	}
	if messages[0].Error != "" {
		return nil, fmt.Errorf("the message did not decode: %s", messages[0].Error)
	}
	if len(messages[0].Decoded) == 0 {
		return nil, fmt.Errorf("the decode answer's message carries no decoded event: %s", answer)
	}
	return messages[0].Decoded, nil
}

// compareJSON compares actual vs expected JSON, ignoring volatile fields.
func (r *decodingRunner) compareJSON(test *decodingTest) bool {
	// Parse both JSONs
	var actual, expected map[string]any
	if err := json.Unmarshal([]byte(test.ActualJSON), &actual); err != nil {
		test.Error = fmt.Errorf("invalid actual JSON: %w", err)
		return false
	}
	if err := json.Unmarshal([]byte(test.ExpectedJSON), &expected); err != nil {
		test.Error = fmt.Errorf("invalid expected JSON: %w", err)
		return false
	}

	// Remove volatile fields
	volatileFields := []string{"exabgp", "ze-bgp", "time", "host", "pid", "ppid", "counter"}
	for _, field := range volatileFields {
		delete(actual, field)
		delete(expected, field)
	}

	// Normalize neighbor section (ExaBGP uses "neighbor", we might use "peer")
	normalizeNeighborSection(actual)
	normalizeNeighborSection(expected)

	// Compare
	actualBytes, _ := json.Marshal(actual)
	expectedBytes, _ := json.Marshal(expected)

	if !bytes.Equal(actualBytes, expectedBytes) {
		diff := ColoredCharDiff(string(expectedBytes), string(actualBytes))
		test.Error = fmt.Errorf("JSON mismatch\n%s", diff)
		return false
	}

	return true
}

// normalizeNeighborSection handles "neighbor" vs "peer" differences.
func normalizeNeighborSection(m map[string]any) {
	// If "peer" exists but "neighbor" doesn't, rename it
	if peer, ok := m["peer"]; ok {
		if _, hasNeighbor := m["neighbor"]; !hasNeighbor {
			m["neighbor"] = peer
			delete(m, "peer")
		}
	}

	// Also normalize within neighbor section
	if neighbor, ok := m["neighbor"].(map[string]any); ok {
		// Remove direction field (not always present in expected)
		delete(neighbor, "direction")

		// Normalize address section
		if addr, ok := neighbor["address"].(map[string]any); ok {
			// ExaBGP test files may have different local/peer addresses
			// For now, we skip address comparison
			_ = addr
		}
	}
}

// printJSONDiff prints a diff between actual and expected JSON.
func (r *decodingRunner) printJSONDiff(test *decodingTest) {
	fmt.Println("  Expected:")
	var expected map[string]any
	if err := json.Unmarshal([]byte(test.ExpectedJSON), &expected); err == nil {
		prettyExpected, _ := json.MarshalIndent(expected, "    ", "  ")
		fmt.Printf("    %s\n", prettyExpected)
	}

	fmt.Println("  Actual:")
	var actual map[string]any
	if err := json.Unmarshal([]byte(test.ActualJSON), &actual); err == nil {
		prettyActual, _ := json.MarshalIndent(actual, "    ", "  ")
		fmt.Printf("    %s\n", prettyActual)
	}
}
