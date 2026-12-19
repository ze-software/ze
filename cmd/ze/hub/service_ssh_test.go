//go:build ze_ssh

package hub

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a Response with Status=="done" (the common success case) never
// produces an error, regardless of its formatted content.
func TestResponseExecErr_DoneIsNil(t *testing.T) {
	resp := &plugin.Response{Status: plugin.StatusDone}
	if err := responseExecErr(resp, "some output"); err != nil {
		t.Fatalf("responseExecErr(done) = %v, want nil", err)
	}
}

// VALIDATES: a Response with Status=="error" and a populated Error field
// produces an error carrying that message -- this is the parse-failure
// shape (e.g. as112's handleAS112Health on a malformed "target" arg).
func TestResponseExecErr_UsesErrorField(t *testing.T) {
	resp := &plugin.Response{Status: plugin.StatusError, Error: "bad input"}
	err := responseExecErr(resp, "irrelevant")
	if err == nil || err.Error() != "bad input" {
		t.Fatalf("responseExecErr = %v, want error \"bad input\"", err)
	}
}

// VALIDATES: a Response with Status=="error" but an EMPTY Error field (the
// operational-failure shape many handlers use -- e.g. as112's
// handleAS112Health returns Status:StatusError with a nil Go error and no
// Error string when a health query legitimately fails, only Data carrying
// {"healthy":false,...}) still produces a non-nil error, using the
// formatted response content so the failure reason isn't silently lost.
// PREVENTS the bug this function fixes: cmd/ze/hub's SetExecutorFactory
// previously always returned (formatted, nil) whenever d.Dispatch itself
// didn't return a Go error, so a Status:StatusError response over the real
// SSH `ze cli -c "..."` path always produced a ZERO exit code -- silently
// breaking any script (a BGP healthcheck probe, in particular) that relies
// on the process exit code to detect an operational failure.
func TestResponseExecErr_EmptyErrorFallsBackToFormatted(t *testing.T) {
	resp := &plugin.Response{Status: plugin.StatusError}
	err := responseExecErr(resp, `{"healthy":false,"target":"127.0.0.1:53"}`)
	if err == nil || err.Error() != `{"healthy":false,"target":"127.0.0.1:53"}` {
		t.Fatalf("responseExecErr = %v, want error using the formatted content", err)
	}
}

// VALIDATES: Status=="error" with both Error and formatted content empty
// still produces SOME non-nil error (a generic fallback), never silently
// succeeding.
func TestResponseExecErr_BothEmptyStillErrors(t *testing.T) {
	resp := &plugin.Response{Status: plugin.StatusError}
	if err := responseExecErr(resp, ""); err == nil {
		t.Fatal("responseExecErr = nil, want a non-nil fallback error")
	}
}

// TestASessionShowsAPluginAnswerThatFailedOnce: an SSH session shows the
// document of a plugin's failed answer once, and an error that is not that
// document. Method: cliExecutor, the session's executor, runs over an answer
// completed with each outcome and mapped by responseExecErr, as the SSH
// server's executor maps it.
//
// VALIDATES: an answer that stopped over a record gives its message, and one
// whose rows were all refused gives an error that says so. The session's text
// is the document in both.
// PREVENTS: a stopped answer shown as a success, and the JSON of a refused one
// written a second time as the error.
func TestASessionShowsAPluginAnswerThatFailedOnce(t *testing.T) {
	const document = `{"errors":[{"message":"refused"}]}`
	cases := []struct {
		name    string
		outcome rpc.ExecuteCommandRecordAnswer
		failure string
	}{
		{"an answer that stopped", rpc.ExecuteCommandRecordAnswer{Count: 1, Message: "the walk stopped"}, "the walk stopped"},
		{"an answer whose rows were all refused", rpc.ExecuteCommandRecordAnswer{Faults: 1}, "command answer is error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &plugin.Response{Data: plugin.RawJSON(document)}
			if err := resp.CompleteRecordAnswer(&tc.outcome); err != nil {
				t.Fatalf("CompleteRecordAnswer: %v", err)
			}
			output, err := cliExecutor(func(string) (*plugin.RenderedResponse, error) {
				return &plugin.RenderedResponse{Output: document, Response: resp}, responseExecErr(resp, document)
			})("show fixture")
			if err == nil {
				t.Fatal("the session got no error for a failed answer")
			}
			if !strings.Contains(err.Error(), tc.failure) {
				t.Errorf("error %q, want it to say %q", err, tc.failure)
			}
			if strings.Contains(err.Error(), document) {
				t.Errorf("error %q holds the answer, which the session shows above it", err)
			}
			if output.Text != document {
				t.Errorf("text %q, want the document %q", output.Text, document)
			}
		})
	}
}

// TestASessionShowsAnAnswerStreamedAsRows: an SSH session shows the rows of an
// answer that is a row generator. Method: cliExecutor runs over what the SSH
// server's executor answers for one, which is no Output and the generator. The
// walk states its outcome at its end, as a plugin's walk does.
//
// VALIDATES: the session's text holds the rows, and a warning or a failure the
// walk ended on reaches the session.
// PREVENTS: `system command list` showing nothing in an SSH session.
func TestASessionShowsAnAnswerStreamedAsRows(t *testing.T) {
	cases := []struct {
		name    string
		outcome rpc.ExecuteCommandRecordAnswer
		warning string
		failure string
	}{
		{"a warning", rpc.ExecuteCommandRecordAnswer{Count: 1, Warning: true, Warnings: []string{"one peer did not answer"}}, "one peer did not answer", ""},
		{"a failure", rpc.ExecuteCommandRecordAnswer{Count: 1, Message: "the walk stopped"}, "", "the walk stopped"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			walks := 0
			resp := &plugin.Response{Status: plugin.StatusDone}
			resp.Data = plugin.Records{Key: "commands", Rows: func(yield func(rpc.RowRecord) bool) {
				walks++
				row := rpc.RawRow(`{"value":"show version"}`)
				if !yield(rpc.RowRecord{Item: &row}) {
					return
				}
				if err := resp.CompleteRecordAnswer(&tc.outcome); err != nil {
					t.Errorf("CompleteRecordAnswer: %v", err)
				}
			}}
			output, err := cliExecutor(func(string) (*plugin.RenderedResponse, error) {
				return &plugin.RenderedResponse{Response: resp}, responseExecErr(resp, "")
			})("system command list")
			failure := ""
			if err != nil {
				failure = err.Error()
			}
			if failure != tc.failure {
				t.Errorf("error %q, want %q", failure, tc.failure)
			}
			if want := `{"commands":[{"value":"show version"}]}`; output.Text != want {
				t.Errorf("text %q, want %q", output.Text, want)
			}
			if output.Warning != tc.warning {
				t.Errorf("warning %q, want %q", output.Warning, tc.warning)
			}
			if walks != 1 {
				t.Errorf("the rows were walked %d times, want once", walks)
			}
		})
	}
}
