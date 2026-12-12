package command

import (
	"strings"
	"testing"
)

// offlineCausePath is the command the tests below register a fallback under.
// It reuses the model of localDataArgsPath: one mandatory leaf of length 1..4.
const offlineCausePath = localDataArgsPath

// noListenerCause is the cause a route hands a fallback when nothing listens.
func noListenerCause() DaemonUnanswered {
	return NewDaemonUnanswered("no ze listens at 127.0.0.1:1 (connection refused)", "ze start")
}

// serveOfflineCause runs line through the offline route with cause, and
// answers the exit code and whether a fallback covered the line.
func serveOfflineCause(line string, cause DaemonUnanswered) (code int, served bool) {
	_, code, served = ServeOfflineDataWithOptions(line, "", RenderOptions{}, func() DaemonUnanswered { return cause })
	return code, served
}

// mustRegisterOffline registers handler as the fallback of offlineCausePath.
func mustRegisterOffline(t *testing.T, handler OfflineDataHandler) {
	t.Helper()
	if err := RegisterOfflineDataFallback(offlineCausePath, handler); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: an offline fallback receives the cause the route learned, whole:
// why the daemon did not answer and the command that gets its answer.
// PREVENTS: a fallback that words the cause itself, which is how show host
// trend came to print "no daemon answered" and `ze start` for every failure.
// Method: register a fallback, serve a line it covers with a cause, read what
// it was handed.
func TestOfflineFallbackReceivesTheCause(t *testing.T) {
	withLocalArgDefs(t)
	var received DaemonUnanswered
	mustRegisterOffline(t, func(_ ValidatedArgs, unanswered DaemonUnanswered) LocalAnswer {
		received = unanswered
		return LocalAnswer{Code: 1}
	})
	if path, covered := OfflineFallbackPath([]string{"show", "test", "local", "data", "args", "abcd"}); !covered || path != offlineCausePath {
		t.Fatalf("OfflineFallbackPath = %q %v, want %q true", path, covered, offlineCausePath)
	}
	cause := NewDaemonUnanswered(
		"a ze listens at 127.0.0.1:2222, but this account has no credentials to log in to it (no stored username)",
		`ze cli --user <name> -c "show test local data args abcd"`)
	if code, served := serveOfflineCause(offlineCausePath+" abcd", cause); !served || code != 1 {
		t.Fatalf("exit = %d served %v, want the fallback's own 1", code, served)
	}
	if received.Why() != cause.Why() || received.Fix() != cause.Fix() {
		t.Errorf("fallback was handed %q / %q, want %q / %q", received.Why(), received.Fix(), cause.Why(), cause.Fix())
	}
}

// VALIDATES: an answer a fallback gave from this process is followed, on
// stderr, by a note that says the answer is this process's, why the daemon
// gave none, and the command that gets the daemon's, on a fix line of its own.
// PREVENTS: a local answer read as the daemon's while a daemon runs and this
// account cannot reach it.
// Method: a fallback that answers with code 0, served with a cause, with
// stderr captured.
func TestOfflineFallbackAnswerIsMarkedAsThisProcess(t *testing.T) {
	withLocalArgDefs(t)
	mustRegisterOffline(t, func(ValidatedArgs, DaemonUnanswered) LocalAnswer {
		return LocalAnswer{Payload: map[string]any{"ok": true}}
	})
	var code int
	stderr := captureStderr(t, func() {
		code, _ = serveOfflineCause(offlineCausePath+" abcd", noListenerCause())
	})
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	want := "note: this ze process answered " + offlineCausePath + " itself, because the daemon did not\n" +
		"the daemon was asked first and gave no answer: no ze listens at 127.0.0.1:1 (connection refused)\n" +
		"fix: ze start\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

// VALIDATES: a fallback that refused (a non-zero exit) gets no note: it
// answered nothing, and its own refusal names the cause.
// PREVENTS: "this ze process answered ..." printed under a refusal.
// Method: a fallback that refuses and one whose arguments the model refuses,
// each served with stderr captured.
func TestOfflineFallbackRefusalGetsNoNote(t *testing.T) {
	withLocalArgDefs(t)
	ran := 0
	mustRegisterOffline(t, func(ValidatedArgs, DaemonUnanswered) LocalAnswer {
		ran++
		return LocalAnswer{Code: 1, Diagnostic: "error: refused\n"}
	})
	stderr := captureStderr(t, func() {
		if code, _ := serveOfflineCause(offlineCausePath+" abcd", noListenerCause()); code != 1 {
			t.Errorf("refusing fallback: exit %d, want 1", code)
		}
	})
	if strings.Contains(stderr, "note:") {
		t.Errorf("a refusal was followed by an answer note: %q", stderr)
	}
	if !strings.Contains(stderr, "error: refused") {
		t.Errorf("the fallback's refusal was not printed: %q", stderr)
	}
	stderr = captureStderr(t, func() {
		if code, _ := serveOfflineCause(offlineCausePath+" abcde", noListenerCause()); code != 1 {
			t.Errorf("over-long argument: exit %d, want 1", code)
		}
	})
	if ran != 1 {
		t.Errorf("the fallback ran %d times, want 1: a refused argument must not reach it", ran)
	}
	if strings.Contains(stderr, "note:") {
		t.Errorf("a refused argument was followed by an answer note: %q", stderr)
	}
	if stderr == "" {
		t.Error("a refused argument printed no refusal")
	}
}

// VALIDATES: a route that runs a fallback with no cause is a defect the
// program names, never a fallback that words an empty cause.
// Method: the zero DaemonUnanswered, and each empty part of the constructor.
func TestOfflineFallbackRefusesAMissingCause(t *testing.T) {
	withLocalArgDefs(t)
	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", name)
			}
		}()
		fn()
	}
	mustRegisterOffline(t, func(ValidatedArgs, DaemonUnanswered) LocalAnswer {
		t.Error("the fallback ran with no cause")
		return LocalAnswer{}
	})
	mustPanic("ServeOfflineDataWithOptions with the zero cause", func() {
		serveOfflineCause(offlineCausePath+" abcd", DaemonUnanswered{})
	})
	mustPanic("NewDaemonUnanswered with an empty why", func() { NewDaemonUnanswered("", "ze start") })
	mustPanic("NewDaemonUnanswered with an empty fix", func() { NewDaemonUnanswered("no ze listens", "") })
}
