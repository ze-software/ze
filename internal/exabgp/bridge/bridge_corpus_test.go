// Design: docs/architecture/exabgp-bridge.md -- every API corpus line yields a Ze command, a local answer, or an explicit error.
// Related: old_commands_test.go -- 4.2 and 5.0 wire comparison over the same corpora.

package bridge

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/core/slogutil"
)

const corpusErrorMarker = "error\n"

// corpusLineRunner records every Ze command dispatched for a corpus line
// without opening a daemon connection.
type corpusLineRunner struct {
	dispatched []string
	flushed    []string
}

func (r *corpusLineRunner) Dispatch(_ context.Context, command string) error {
	r.dispatched = append(r.dispatched, command)
	return nil
}

func (r *corpusLineRunner) Flush(_ context.Context, selector string) error {
	r.flushed = append(r.flushed, selector)
	return nil
}

func (r *corpusLineRunner) Status(_ context.Context, _ bool) ([]byte, BatchAnswer) {
	return []byte("ExaBGP Daemon Status\n"), BatchAnswer{}
}

func (r *corpusLineRunner) ShowNeighbor(_ context.Context, _ APIVersion, _ *ShowNeighborQuery) ([]byte, BatchAnswer) {
	return []byte("neighbor 127.0.0.1\n"), BatchAnswer{}
}

// VALIDATES: AC-8, every non-empty, non-comment command line in ExaBGP's 4.2,
// 5.0, and ported qa/api corpora yields either a translated Ze command, a local
// bridge action, a group answer, or an explicit error answer through both
// Translator.Line and ScriptLines.Batch.
// PREVENTS: an untranslated or unsupported ExaBGP API command being dropped in
// silence without a Ze command or an error answer to the script.
func TestBridgeCorpusEveryLineTranslatedOrAnswered(t *testing.T) {
	t.Run("commands-4.2", func(t *testing.T) {
		commands := loadCorpusReleaseCommands(t, "4.2")
		for _, line := range commands {
			checkCorpusLine(t, "commands-4.2", line)
		}
	})

	t.Run("commands-5.0", func(t *testing.T) {
		commands := loadCorpusReleaseCommands(t, "5.0")
		for _, line := range commands {
			checkCorpusLine(t, "commands-5.0", line)
		}
	})

	t.Run("qa-api-ci", func(t *testing.T) {
		commands := loadCorpusQACICommands(t)
		for _, line := range commands {
			checkCorpusLine(t, "qa-api-ci", line)
		}
	})

	t.Run("unsupported-lines-yield-error-answer", func(t *testing.T) {
		cases := []struct {
			name       string
			line       string
			wantNotTr  bool
			apiVersion APIVersion
			wantSubstr string
		}{
			{
				name:       "unknown-v4",
				line:       "unknown command foo",
				wantNotTr:  true,
				apiVersion: APIV4,
				wantSubstr: "error: ",
			},
			{
				name:       "unknown-v6",
				line:       "unknown command foo",
				wantNotTr:  true,
				apiVersion: APIV6,
				wantSubstr: `{"error": `,
			},
			{
				name:       "operational-v4",
				line:       "announce operational advisory afi ipv4 safi unicast advisory test",
				wantNotTr:  false,
				apiVersion: APIV4,
				wantSubstr: "error: ",
			},
			{
				name:       "operational-v6",
				line:       "announce operational advisory afi ipv4 safi unicast advisory test",
				wantNotTr:  false,
				apiVersion: APIV6,
				wantSubstr: `{"error": `,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tr, err := Translator{}.Line(tc.line)
				if err == nil {
					t.Fatalf("Translator.Line(%q) returned no error (translation=%+v)", tc.line, tr)
				}
				if tc.wantNotTr && !errors.Is(err, ErrLineNotTranslated) {
					t.Errorf("Translator.Line(%q) error = %v, want ErrLineNotTranslated", tc.line, err)
				}

				var setting atomic.Uint32
				setting.Store(uint32(tc.apiVersion))
				var out bytes.Buffer
				var group Group
				ack := AckMode{enabled: true}
				rec := &corpusLineRunner{}
				ScriptLines{
					Name:       tc.name,
					Log:        slogutil.DiscardLogger(),
					Translator: Translator{},
					API:        NewScriptVersion(tc.name, slogutil.DiscardLogger(), EncoderJSON, &setting),
					Ack:        &ack,
					Group:      &group,
				}.Batch(t.Context(), rec, &out, []string{tc.line})

				if len(rec.dispatched) != 0 {
					t.Errorf("unsupported line %q dispatched %q, want nothing dispatched", tc.line, rec.dispatched)
				}
				answer := out.String()
				if !strings.Contains(answer, tc.wantSubstr) {
					t.Errorf("answer = %q, want substring %q", answer, tc.wantSubstr)
				}
				if !strings.HasSuffix(answer, corpusErrorMarker) {
					t.Errorf("answer = %q, want trailing %q", answer, corpusErrorMarker)
				}
			})
		}
	})
}

// checkCorpusLine verifies that one non-empty, non-comment command line yields
// either a translation/local action or an explicit error in Translator.Line,
// and writes a concrete answer (or dispatches commands) through ScriptLines.Batch.
func checkCorpusLine(t *testing.T, corpus, line string) {
	t.Helper()
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	if strings.HasPrefix(trimmed, "#") {
		return
	}

	translation, err := Translator{}.Line(line)
	if err == nil {
		if translation.Local == LocalNone {
			if len(translation.Commands) == 0 {
				t.Errorf("%s: Translator.Line(%q) yielded neither commands, local action, nor error", corpus, line)
				return
			}
			for _, cmd := range translation.Commands {
				if strings.TrimSpace(cmd.Text) == "" {
					t.Errorf("%s: Translator.Line(%q) emitted an empty Ze command", corpus, line)
				}
			}
		}
	}

	var setting atomic.Uint32
	setting.Store(uint32(APIVersionAuto))
	var out bytes.Buffer
	var group Group
	ack := AckMode{enabled: true}
	rec := &corpusLineRunner{}
	ScriptLines{
		Name:       corpus,
		Log:        slogutil.DiscardLogger(),
		Translator: Translator{},
		API:        NewScriptVersion(corpus, slogutil.DiscardLogger(), EncoderJSON, &setting),
		Ack:        &ack,
		Group:      &group,
	}.Batch(t.Context(), rec, &out, []string{line})

	if translation.Local == LocalAckDisableNow {
		return
	}
	answer := out.String()
	if answer == "" {
		t.Errorf("%s: ScriptLines.Batch(%q) produced neither command output nor error answer", corpus, line)
		return
	}
	if len(rec.dispatched) > 0 {
		return
	}
	if translation.Local != LocalNone {
		return
	}
	if isGroupCommandLine(trimmed) {
		return
	}
	if !strings.HasSuffix(answer, corpusErrorMarker) {
		t.Errorf("%s: untranslated line %q answered %q, want trailing %q", corpus, line, answer, corpusErrorMarker)
	}
}

// isGroupCommandLine reports whether trimmed opens a group command handled by
// Group.read ahead of Translator.Line.
func isGroupCommandLine(trimmed string) bool {
	fields := strings.Fields(strings.ToLower(trimmed))
	if len(fields) < 2 {
		return false
	}
	if fields[0] == groupWord {
		return true
	}
	if fields[0] == peerWord {
		if len(fields) >= 3 {
			return slices.Contains(fields[2:], groupWord)
		}
	}
	return false
}

// loadCorpusReleaseCommands reads all recorded command lines from one
// commands-<release>.json.gz archive in sorted order.
func loadCorpusReleaseCommands(t *testing.T, release string) []string {
	t.Helper()
	path := filepath.Join("testdata", "exabgp-old", "commands-"+release+".json.gz")
	file, err := os.Open(path) //nolint:gosec // tracked repository test corpus
	if err != nil {
		t.Fatalf("open %s commands corpus: %v", release, err)
	}
	defer func() { _ = file.Close() }()

	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("gunzip %s commands corpus: %v", release, err)
	}
	defer func() { _ = reader.Close() }()

	recorded := map[string]json.RawMessage{}
	if err := json.NewDecoder(reader).Decode(&recorded); err != nil {
		t.Fatalf("decode %s commands corpus: %v", release, err)
	}
	if len(recorded) == 0 {
		t.Fatalf("the %s commands corpus holds no command", release)
	}
	commands := make([]string, 0, len(recorded))
	for command := range recorded {
		commands = append(commands, command)
	}
	slices.Sort(commands)
	return commands
}

// loadCorpusQACICommands extracts every `:cmd:` API command line recorded in
// test/exabgp-compat/*/*.ci fixtures.
func loadCorpusQACICommands(t *testing.T) []string {
	t.Helper()
	pattern := filepath.Join("..", "..", "..", "test", "exabgp-compat", "*", "*.ci")
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatalf("glob %s: %v", pattern, err)
	}
	if len(files) == 0 {
		t.Fatalf("glob %s matched no fixtures", pattern)
	}
	slices.Sort(files)

	const maxLineBytes = 512 * 1024
	var commands []string
	for _, path := range files {
		file, err := os.Open(path) //nolint:gosec // tracked repository test fixture
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(nil, maxLineBytes)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "#") {
				continue
			}
			fields := strings.SplitN(line, ":", 3)
			if len(fields) < 3 {
				continue
			}
			if fields[1] != "cmd" {
				continue
			}
			cmd := strings.TrimSpace(fields[2])
			if cmd != "" {
				commands = append(commands, cmd)
			}
		}
		scanErr := scanner.Err()
		_ = file.Close()
		if scanErr != nil {
			t.Fatalf("scan %s: %v", path, scanErr)
		}
	}
	if len(commands) == 0 {
		t.Fatalf("no :cmd: lines found under %s", pattern)
	}
	return commands
}
