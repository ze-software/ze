package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/cliio"
	coreenv "github.com/ze-software/ze/internal/core/env"
)

// TestCmdEngineStepsValidatesFileAndStdin drives the real CLI handler through
// both input carriers. Unknown kinds must fail parsing, not a later TLS dial;
// valid kinds must pass parsing and reach the deliberately unconfigured dial.
func TestCmdEngineStepsValidatesFileAndStdin(t *testing.T) {
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.ReplaceAll(strings.ToLower(key), "_", ".") == "ze.plugin.hub.token" {
			t.Setenv(key, "")
		}
	}
	t.Setenv("ZE_PLUGIN_HUB_TOKEN", "")
	coreenv.ResetCache()
	t.Cleanup(coreenv.ResetCache)
	originalLog := slog.Default()
	t.Cleanup(func() { slog.SetDefault(originalLog) })
	for _, one := range []struct {
		name string
		data string
		want string
	}{
		{"missing", `[{}]`, "unknown kind 0"},
		{"zero", `[{"kind":0}]`, "unknown kind 0"},
		{"unknown", `[{"kind":255}]`, "unknown kind 255"},
		{"valid-command", `[{"kind":1,"text":"show version"}]`, "TLS connect-back failed"},
		{"valid-stream", `[{"kind":2,"text":"monitor events"}]`, "TLS connect-back failed"},
	} {
		for _, carrier := range []string{"file", "stdin"} {
			t.Run(one.name+"/"+carrier, func(t *testing.T) {
				var output bytes.Buffer
				slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
				path := "-"
				if carrier == "file" {
					path = filepath.Join(t.TempDir(), "steps.json")
					if err := os.WriteFile(path, []byte(one.data), 0o600); err != nil {
						t.Fatal(err)
					}
				} else {
					t.Cleanup(cliio.SwapStreams(strings.NewReader(one.data), &output))
				}
				if code := CmdEngineSteps([]string{path}); code != 1 {
					t.Fatalf("exit = %d, want 1: %s", code, output.String())
				}
				if !strings.Contains(output.String(), one.want) {
					t.Fatalf("output = %q, want %q", output.String(), one.want)
				}
				if strings.HasPrefix(one.want, "unknown kind") {
					if !strings.Contains(output.String(), "parse steps file") {
						t.Fatalf("unknown kind did not fail parsing: %s", output.String())
					}
					if strings.Contains(output.String(), "TLS connect-back") {
						t.Fatalf("unknown kind reached TLS dial: %s", output.String())
					}
				}
			})
		}
	}
}

// TestPipedEngineDispatchSendsTheLineAsTyped proves an engine step hands the
// daemon its line whole, pipe chain included, and reads the answer the daemon
// gives a caller that does not render the chain itself.
//
// VALIDATES: `show doctor config <file> | json` and `... | text` reach the
// daemon as typed, so its dispatcher partitions the chain; a JSON document
// answer is read unchanged, never rendered a second time here; the JSON
// string a chain ending in a text format answers is read as the text it
// carries, what `ze cli -c` prints; a line with no pipe keeps the answer byte
// for byte, a JSON string included.
// PREVENTS: the step partitioning the chain in its own process, whose
// registries hold no plugin's Stage 1 pipe declarations, and so refusing or
// splitting a line the daemon runs.
func TestPipedEngineDispatchSendsTheLineAsTyped(t *testing.T) {
	const document = `{"diagnostics":[{"code":"doctor-ipsec-unauthenticated-input","severity":"warning"}],"runtime-checked":true}`
	const table = "CODE                                  SEVERITY\ndoctor-ipsec-unauthenticated-input    warning\n"
	quotedTable, err := json.Marshal(table)
	if err != nil {
		t.Fatalf("fixture text: %v", err)
	}
	cases := []struct {
		line   string
		answer string
		want   string
	}{
		{line: "show doctor config daemon-2/ze-config.conf | json", answer: document, want: document},
		{line: "show doctor config daemon-2/ze-config.conf | text", answer: string(quotedTable), want: table},
		{line: "show doctor config daemon-2/ze-config.conf", answer: document, want: document},
		{line: "show doctor config daemon-2/ze-config.conf", answer: string(quotedTable), want: string(quotedTable)},
	}
	for _, tc := range cases {
		var sent []string
		dispatch := pipedEngineDispatch(func(_ context.Context, line string) (string, []byte, error) {
			sent = append(sent, line)
			return "done", []byte(tc.answer), nil
		})
		status, output, err := dispatch(context.Background(), tc.line)
		if err != nil {
			t.Fatalf("%q: dispatch failed: %v", tc.line, err)
		}
		if len(sent) != 1 || sent[0] != tc.line {
			t.Fatalf("%q: daemon received %q, want the line as typed", tc.line, sent)
		}
		if status != "done" {
			t.Fatalf("%q: status = %q, want the daemon's done", tc.line, status)
		}
		if output != tc.want {
			t.Fatalf("%q: step read %q, want %q", tc.line, output, tc.want)
		}
	}
}

// TestPipedEngineDispatchReturnsTheDaemonsRefusal proves a chain is judged by
// the daemon, and its refusal is the step's error, as `ze cli -c` exits 1 for
// it, so an expect=command-error step can read it.
//
// VALIDATES: an unknown operator, in a chain naming its format so no default
// stage is appended, reaches the daemon as typed and the daemon's refusal
// comes back as the error, naming the operator; an answer that claims to be a
// JSON string and does not decode is an error, never text.
// PREVENTS: a refusal swallowed into an empty answer, and a broken answer read
// as whatever bytes it held.
func TestPipedEngineDispatchReturnsTheDaemonsRefusal(t *testing.T) {
	const line = "show doctor | bogus | json"
	var sent []string
	dispatch := pipedEngineDispatch(func(_ context.Context, line string) (string, []byte, error) {
		sent = append(sent, line)
		return "error", nil, errors.New("unknown pipe operator: bogus")
	})
	_, _, err := dispatch(context.Background(), line)
	if err == nil {
		t.Fatal("the daemon's refusal was not returned")
	}
	if !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("refusal %q does not name the operator", err)
	}
	if len(sent) != 1 || sent[0] != line {
		t.Fatalf("daemon received %q, want the line as typed", sent)
	}

	broken := pipedEngineDispatch(func(context.Context, string) (string, []byte, error) {
		return "done", []byte(`"unterminated`), nil
	})
	if _, output, err := broken(context.Background(), "show doctor | text"); err == nil {
		t.Fatalf("an undecodable JSON string was read as %q", output)
	}
}
