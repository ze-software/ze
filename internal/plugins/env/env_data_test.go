package env

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	_ "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/env/yang"
)

func envGetPipeArgs(key string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, key}},
	})
}

// TestShowEnvMasksASecretInTheProducer proves `show env get` and
// `show env list` mask a secret variable inside the handler, so every route
// that runs it (the local CLI and any daemon route) answers the mask and never
// the value.
// PREVENTS: a secret masked only by one renderer, readable through `| json` or
// a remote surface.
// Method: set a value on a variable registered Secret, then read the row
// both handlers answer and the JSON encoding of each whole payload.
func TestShowEnvMasksASecretInTheProducer(t *testing.T) {
	const key = "ze.test.environ.token"
	const value = "hunter2-must-not-leak"
	if err := env.Set(key, value); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}

	answer := dataGet(envGetPipeArgs(key))
	if answer.Code != 0 || answer.Diagnostic != "" {
		t.Fatalf("show env get | limit name %s = code %d, diagnostic %q", key, answer.Code, answer.Diagnostic)
	}
	payload, ok := answer.Payload.(map[string]any)
	if !ok {
		t.Fatalf("show env get answers %T, want a map", answer.Payload)
	}
	rows, ok := payload[keyVariables].([]envRow)
	if !ok || len(rows) != 1 {
		t.Fatalf("show env get rows = %#v, want one row", payload[keyVariables])
	}
	if rows[0].Current != "****" {
		t.Errorf("secret current value = %q, want ****", rows[0].Current)
	}

	for name, tc := range map[string]struct {
		handler command.LocalDataHandler
		args    command.ValidatedArgs
	}{
		"get":  {dataGet, envGetPipeArgs(key)},
		"list": {dataList, commandtest.Args()},
	} {
		encoded, err := json.Marshal(tc.handler(tc.args).Payload)
		if err != nil {
			t.Fatalf("show env %s: encode: %v", name, err)
		}
		if strings.Contains(string(encoded), value) {
			t.Errorf("show env %s carries the secret value: %s", name, encoded)
		}
	}

	rendered, code, served := command.ServeLocal(cmdShowEnvGet+" | limit name "+key+" | json", "")
	if !served || code != 0 {
		t.Fatalf("ServeLocal(show env get | limit name %s) = (code=%d, served=%v, out=%q)", key, code, served, rendered)
	}
	if strings.Contains(rendered, value) || !strings.Contains(rendered, "****") {
		t.Errorf("ServeLocal rendered %q; want masked secret without plaintext", rendered)
	}
}

// TestShowEnvGetRefusalsAreReturned proves each refusal of `show env get`
// comes back in the answer as an operator error, and verifies the `| limit name`
// pipe filter registration.
func TestShowEnvGetRefusalsAreReturned(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowEnvGet)
	if len(filters) != 1 || filters[0].Name != pipeOpLimit || filters[0].Argument != command.ArgText ||
		len(filters[0].Keys) != 1 || filters[0].Keys[0] != limitKeyName {
		t.Fatalf("PipeFiltersForCommand(%q) = %+v; want single limit filter with key %q", cmdShowEnvGet, filters, limitKeyName)
	}

	tests := []struct {
		name         string
		args         command.ValidatedArgs
		wantContains []string
	}{
		{
			name:         "bare command",
			args:         commandtest.Args(),
			wantContains: []string{"an environment variable name is required", showEnvGetFix},
		},
		{
			name:         "unknown key",
			args:         envGetPipeArgs("ze.test.environ.absent"),
			wantContains: []string{"no environment variable named ze.test.environ.absent", "the registered names are ", "show env list"},
		},
		{
			name: "conflicting keys",
			args: commandtest.Args().WithPipeOperations([]command.PipeOperation{
				{Name: pipeOpLimit, Args: []string{limitKeyName, "ze.a"}},
				{Name: pipeOpLimit, Args: []string{limitKeyName, "ze.b"}},
			}),
			wantContains: []string{"conflicting variable names ze.a and ze.b"},
		},
		{
			name: "unknown pipe op",
			args: commandtest.Args().WithPipeOperations([]command.PipeOperation{
				{Name: "other", Args: []string{"x"}},
			}),
			wantContains: []string{"unknown pipe operation other", showEnvGetFix},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answer := dataGet(tt.args)
			if answer.Payload != nil || answer.Code != 1 {
				t.Errorf("answer = %+v, want nil payload and code 1", answer)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(answer.Diagnostic, want) {
					t.Errorf("diagnostic %q does not contain %q", answer.Diagnostic, want)
				}
			}
		})
	}
}

// VALIDATES: AC-9 on `show env get`: one word after the command is the
// variable name of the default `| limit name` key, and a second word is
// refused by the dispatcher with the `| limit name` fix, before dataGet runs.
// PREVENTS: the name typed positionally reaching the handler, which reads no
// positional word, or two words read as one name.
func TestShowEnvGetWordJudgedByDispatcher(t *testing.T) {
	if err := command.RegisterCommandPath(cmdShowEnvGet); err != nil {
		t.Fatalf("RegisterCommandPath(%q): %v", cmdShowEnvGet, err)
	}
	got, err := command.CanonicalLine("show env get ze.cli.format")
	if err != nil {
		t.Fatalf("CanonicalLine: %v", err)
	}
	if want := "show env get | limit name ze.cli.format"; got != want {
		t.Fatalf("CanonicalLine = %q, want %q", got, want)
	}
	_, err = command.CanonicalLine("show env get ze.cli.format ze.pid.file")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("two words: CanonicalLine = %v, want an operator refusal", err)
	}
	if !strings.Contains(refusal.Fix(), "| limit name") {
		t.Fatalf("two words: fix = %q, want the `| limit name` form", refusal.Fix())
	}
}
