package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

type dataCatAuthPolicy struct{ edit bool }

func (p dataCatAuthPolicy) Authorize(_, _, _ string, readOnly bool) bool {
	if readOnly {
		return true
	}
	return p.edit
}

func dataCatPipeArgs(key string, extra ...string) command.ValidatedArgs {
	return commandtest.Args(extra...).WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keywordKey, key}},
	})
}

// captureCatStdio runs fn with stdout and stderr redirected to pipes and
// answers its exit code and what it wrote to each. Not safe for parallel tests.
func captureCatStdio(t *testing.T, fn func() int) (code int, stdout, stderr string) {
	t.Helper()
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errRead, errWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	savedOut, savedErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outWrite, errWrite
	code = fn()
	os.Stdout, os.Stderr = savedOut, savedErr
	if closeErr := outWrite.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if closeErr := errWrite.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	out, _ := io.ReadAll(outRead)    //nolint:errcheck // a short read shows as a mismatch
	errOut, _ := io.ReadAll(errRead) //nolint:errcheck // a short read shows as a mismatch
	outRead.Close()                  //nolint:errcheck // test pipe
	errRead.Close()                  //nolint:errcheck // test pipe
	return code, string(out), string(errOut)
}

// TestShowDataCatAnswersTheStoredBytes proves `show data cat` answers the
// bytes of a stored key as a value, binary included, writing nothing itself,
// and that `ze data cat` prints exactly those bytes, as os.Stdout.Write(data)
// did before the conversion.
//
// VALIDATES: the payload is a command.Blob equal to the stored bytes; the
// handler writes nothing; the printing route writes the bytes unchanged with
// no newline added; a missing key and a missing argument come back as the old
// error line and usage line with their old exit codes; a `--path` with no
// store after it is refused as an unexpected argument.
// PREVENTS: the bytes landing on the daemon's stdout when it serves the
// command, and a binary file gaining or losing a byte on the local route.
func TestShowDataCatAnswersTheStoredBytes(t *testing.T) {
	dir := t.TempDir()
	owner, err := storage.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	stored := []byte("certificate\n\xff\x00\x01")
	if err := owner.WriteKey("meta/blob", stored); err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "database")

	var answer command.LocalAnswer
	_, stdout, stderr := captureCatStdio(t, func() int {
		answer = dataCat(dataCatPipeArgs("meta/blob", "--path", path))
		return 0
	})
	if stdout != "" || stderr != "" {
		t.Errorf("dataCat wrote stdout %q stderr %q; a handler writes nothing", stdout, stderr)
	}
	blob, isBlob := answer.Payload.(command.Blob)
	if !isBlob || string(blob) != string(stored) || answer.Code != 0 || answer.Diagnostic != "" {
		t.Errorf("dataCat = %+v; want Blob of the stored bytes", answer)
	}

	code, stdout, stderr := captureCatStdio(t, func() int { return Run([]string{"--path", path, "cat", "meta/blob"}) })
	if code != 0 || stdout != string(stored) || stderr != "" {
		t.Errorf("ze data cat: code %d stdout %q stderr %q; want the stored bytes", code, stdout, stderr)
	}

	usage := dataCat(commandtest.Args("--path", path))
	if usage.Payload != nil || usage.Code != 1 || !strings.Contains(usage.Diagnostic, showDataCatFix) {
		t.Errorf("cat with no key = %+v; want refusal naming %q and code 1", usage, showDataCatFix)
	}
	// A bare trailing `--path` with no store after it is the one leftover the
	// dispatcher still leaves to the handler (a typed key is rewritten into
	// `| limit key <key>` before dataCat runs): it is refused, never dropped.
	danglingPath := dataCat(commandtest.Args("--path"))
	if danglingPath.Payload != nil || danglingPath.Code != 1 ||
		!strings.Contains(danglingPath.Diagnostic, "unexpected argument") ||
		!strings.Contains(danglingPath.Diagnostic, `"--path"`) ||
		!strings.Contains(danglingPath.Diagnostic, showDataCatFix) {
		t.Errorf("--path with no store = %+v; want refusal naming \"--path\" and %q, code 1", danglingPath, showDataCatFix)
	}
	missing := dataCat(dataCatPipeArgs("meta/absent", "--path", path))
	if missing.Payload != nil || missing.Code != 2 || len(missing.Diagnostic) < len("error: ") ||
		missing.Diagnostic[:len("error: ")] != "error: " {
		t.Errorf("cat of a missing key = %+v; want an error line and code 2", missing)
	}
}

// TestShowDataCatBoundedOnDaemonRoute reads a value larger than one remote
// answer carries.
//
// VALIDATES: R-7. On the daemon route the read is refused, naming the key,
// its size, the bound and the local `ze data cat <key>`; on the local route
// the same value is answered whole.
// PREVENTS: one `show data cat` response carrying an unbounded value, base64
// inflated, to a remote caller.
func TestShowDataCatBoundedOnDaemonRoute(t *testing.T) {
	dir := t.TempDir()
	owner, err := storage.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	large := make([]byte, command.BlobRemoteOctetsMax+1)
	if err := owner.WriteKey("meta/large", large); err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "database")

	remote := command.AnswerRemote(dataCat, dataCatPipeArgs("meta/large", "--path", path))
	if remote.Payload != nil || remote.Code == 0 {
		t.Fatalf("daemon route answered code %d with a payload %T, want a refusal", remote.Code, remote.Payload)
	}
	for _, want := range []string{"meta/large", strconv.Itoa(len(large)), strconv.Itoa(command.BlobRemoteOctetsMax), "'ze data cat meta/large'"} {
		if !strings.Contains(remote.Diagnostic, want) {
			t.Errorf("refusal %q does not name %q", remote.Diagnostic, want)
		}
	}

	local := command.AnswerLocal(dataCat, dataCatPipeArgs("meta/large", "--path", path))
	blob, isBlob := local.Payload.(command.Blob)
	if !isBlob || len(blob) != len(large) || local.Code != 0 {
		t.Errorf("local route answered code %d and %d bytes, want the whole value", local.Code, len(blob))
	}
}

// TestShowDataCatPipeRegistrationAndNotReadOnly proves `show data cat`
// declares `| limit key <key>`, refuses conflicting keys and unknown pipe ops,
// and preserves NotReadOnly edit authorization on the daemon dispatcher.
func TestShowDataCatPipeRegistrationAndNotReadOnly(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowDataCat)
	if len(filters) != 1 || filters[0].Name != pipeOpLimit || filters[0].Argument != command.ArgText ||
		len(filters[0].Keys) != 1 || filters[0].Keys[0] != keywordKey {
		t.Fatalf("PipeFiltersForCommand(%q) = %+v; want single limit filter with key %q", cmdShowDataCat, filters, keywordKey)
	}

	conflict := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keywordKey, "meta/a"}},
		{Name: pipeOpLimit, Args: []string{keywordKey, "meta/b"}},
	})
	conflictAns := dataCat(conflict)
	if conflictAns.Payload != nil || conflictAns.Code != 1 || !strings.Contains(conflictAns.Diagnostic, "conflicting storage keys") {
		t.Errorf("conflicting keys = %+v; want conflict refusal", conflictAns)
	}

	badOp := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: "other", Args: []string{"x"}}})
	badOpAns := dataCat(badOp)
	if badOpAns.Payload != nil || badOpAns.Code != 1 || !strings.Contains(badOpAns.Diagnostic, "unknown pipe operation other") {
		t.Errorf("unknown pipe op = %+v; want unknown op refusal", badOpAns)
	}

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)

	deniedResp, deniedErr := srv.Dispatcher().Dispatch(&plugindispatch.CommandContext{
		Server: srv, Username: "reader", Authorizer: dataCatAuthPolicy{edit: false},
		RequestContext: t.Context(), Sender: plugin.OperatorSender(),
	}, "show data cat | limit key meta/blob")
	if deniedErr == nil || deniedResp == nil || deniedResp.Status != plugin.StatusError || deniedResp.Data != nil {
		t.Fatalf("read-only dispatch = (%+v, %v); want ErrUnauthorized with no data", deniedResp, deniedErr)
	}

	editResp, editErr := srv.Dispatcher().Dispatch(&plugindispatch.CommandContext{
		Server: srv, Username: "editor", Authorizer: dataCatAuthPolicy{edit: true},
		RequestContext: t.Context(), Sender: plugin.OperatorSender(),
	}, "show data cat")
	if errors.Is(editErr, plugindispatch.ErrUnauthorized) || editResp == nil || editResp.Status != plugin.StatusError || !strings.Contains(editResp.Error, showDataCatFix) {
		t.Fatalf("edit-authorized bare dispatch = (%+v, %v); want handler refusal naming %q", editResp, editErr, showDataCatFix)
	}
}
