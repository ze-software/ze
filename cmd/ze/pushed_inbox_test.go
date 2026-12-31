// Design: docs/architecture/appliance/device-config.md -- the boot inbox and the one try of its file

//go:build ze_core

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	inboxConfigName = "ze.conf"
	inboxStored     = "set system log level info\n"
	inboxPushed     = "set system log level err\n"
	inboxCommitted  = "set system log level warn\n"
	// inboxMalformed is the text TestBootWithInvalidPushedConfigFallsBack used.
	inboxMalformed = "this is { not { valid config syntax !!!"
)

// errInboxDenied is the cause a failing file operation gives.
var errInboxDenied = errors.New("permission denied by the test")

// inboxFixture is a store and an inbox folder, which outlive one start.
type inboxFixture struct {
	t        *testing.T
	storeDir string
	path     string
	store    storage.Storage
	inbox    *pushedInbox
}

// newInboxFixture answers a device that runs inboxStored: from its active
// version when pointed, or from the entry an image or the bootstrap leaves when
// not.
func newInboxFixture(t *testing.T, pointed bool) *inboxFixture {
	t.Helper()
	t.Setenv("ze.log", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	storeDir := t.TempDir()
	raw, err := storage.Create(storeDir)
	require.NoError(t, err)
	t.Cleanup(func() { raw.Close() }) //nolint:errcheck // a test can have closed it already
	f := &inboxFixture{
		t:        t,
		storeDir: storeDir,
		path:     filepath.Join(t.TempDir(), "config-pushed.conf"),
		store:    storage.BindConfigSource(raw, inboxConfigName, storage.ConfigSourceStored),
	}
	if pointed {
		f.commit(inboxStored)
	} else {
		require.NoError(t, raw.WriteFile(inboxConfigName, []byte(inboxStored), 0o600))
	}
	f.nextStart()
	return f
}

// nextStart makes f.inbox the inbox of the next start, whose file operations work.
func (f *inboxFixture) nextStart() {
	f.inbox = newPushedInbox(f.path, inboxConfigName, nil)
}

// commit makes text the active version, as an operator's commit does.
func (f *inboxFixture) commit(text string) {
	f.t.Helper()
	_, err := storage.WriteCandidateVersion(f.store, inboxConfigName, []byte(text), time.Now())
	require.NoError(f.t, err)
	require.NoError(f.t, storage.PromoteCandidate(f.store, inboxConfigName))
}

func (f *inboxFixture) push(text string) {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(f.path, []byte(text), 0o600))
}

// stored answers the configuration as a start reads it.
func (f *inboxFixture) stored() string {
	f.t.Helper()
	data, err := storage.ReadConfigSource(f.store, inboxConfigName)
	require.NoError(f.t, err)
	return string(data)
}

// rollback answers the version the rollback pointer names.
func (f *inboxFixture) rollback() string {
	f.t.Helper()
	stamp, err := f.store.ReadKey(zefs.KeyConfigRollback.Key(inboxConfigName))
	require.NoError(f.t, err)
	data, err := f.store.ReadVersion(inboxConfigName, strings.TrimSpace(string(stamp)))
	require.NoError(f.t, err)
	return string(data)
}

// take runs the step the hub runs, and answers the text this start runs, its
// try, and what the operator read.
func (f *inboxFixture) take() (runs string, try *hub.PushedTry, stderr string) {
	f.t.Helper()
	stored := f.stored()
	stderr = captureStderr(f.t, func() { try = f.inbox.take([]byte(stored)) })
	if try == nil {
		return stored, nil, stderr
	}
	return string(try.Text), try, stderr
}

// serve is what the hub does once Ze serves with the text of a try.
func (f *inboxFixture) serve(try *hub.PushedTry) (stderr string, err error) {
	f.t.Helper()
	try.MarkServed()
	stderr = captureStderr(f.t, func() { err = try.Record(f.store, inboxConfigName, try.Text) })
	return stderr, err
}

// files answers the names in the inbox folder, sorted.
func (f *inboxFixture) files() []string {
	f.t.Helper()
	entries, err := os.ReadDir(filepath.Dir(f.path))
	require.NoError(f.t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// configKeys answers every configuration key of the store with its value.
func (f *inboxFixture) configKeys() map[string]string {
	f.t.Helper()
	keys, err := f.store.ListKeys("")
	require.NoError(f.t, err)
	held := make(map[string]string, len(keys))
	for _, key := range keys {
		value, err := f.store.ReadKey(key)
		require.NoError(f.t, err)
		held[key] = string(value)
	}
	return held
}

// requireRefused checks a file that Ze did not keep: the operator has its bytes
// under the refused name, and nothing else is in the folder.
func (f *inboxFixture) requireRefused(text string) {
	f.t.Helper()
	require.Equal(f.t, []string{"config-pushed.conf.refused"}, f.files())
	kept, err := os.ReadFile(pushedRefusedPath(f.path))
	require.NoError(f.t, err)
	require.Equal(f.t, text, string(kept), "the operator's file keeps its bytes")
}

// VALIDATES: AC-1, AC-3. A pushed text runs, and the store does not change until
// the boot record. Then the text is the active version byte for byte, the text
// before it is the rollback, and none of the three names is left. A later commit
// stays.
// PREVENTS: a pushed file that is reported as used and never runs, and one that
// each start runs again over the operator's commits.
func TestPushedConfigBecomesTheActiveVersion(t *testing.T) {
	f := newInboxFixture(t, true)
	f.push(inboxPushed)
	before := f.configKeys()

	runs, try, _ := f.take()
	require.NotNil(t, try, "the pushed text runs in this start")
	require.Equal(t, inboxPushed, runs)
	require.Equal(t, before, f.configKeys(), "nothing is stored before Ze serves")
	require.Equal(t, []string{"config-pushed.conf.taken"}, f.files())

	said, err := f.serve(try)
	require.NoError(t, err)
	require.Equal(t, inboxPushed, f.stored(), "the next start reads the pushed text")
	require.Equal(t, inboxStored, f.rollback())
	require.Empty(t, f.files(), "the inbox folder holds none of the three names")
	require.Contains(t, said, "is now the active configuration, and the file was removed from the inbox")

	f.commit(inboxCommitted)
	f.nextStart()
	runs, try, _ = f.take()
	require.Nil(t, try)
	require.Equal(t, inboxCommitted, runs, "the commit made after the push stays")
}

// VALIDATES: AC-2. On a first start, with no active pointer, the pushed text
// becomes the active version and the configuration of the image is the rollback.
func TestPushedConfigFirstStart(t *testing.T) {
	f := newInboxFixture(t, false)
	f.push(inboxPushed)

	runs, try, _ := f.take()
	require.NotNil(t, try)
	require.Equal(t, inboxPushed, runs)
	_, err := f.serve(try)
	require.NoError(t, err)
	require.Equal(t, inboxPushed, f.stored())
	require.Equal(t, inboxStored, f.rollback(), "the configuration of the image stays in the history")
	require.Empty(t, f.files())
}

// VALIDATES: AC-4. One case for each row of "A stop between two steps". The next
// start runs the pushed text or the stored one, the text it runs is the active
// version, and neither the inbox file nor the taken file is left.
// PREVENTS: a second try of a file whose first start was cut.
func TestPushedConfigInterrupted(t *testing.T) {
	publish := func(f *inboxFixture, promote bool) {
		_, err := storage.StageMachineCandidate(f.store, inboxConfigName, []byte(inboxPushed), time.Now())
		require.NoError(f.t, err)
		if promote {
			require.NoError(f.t, storage.PromoteCandidate(f.store, inboxConfigName))
		}
	}
	for _, tc := range []struct {
		name string
		stop func(f *inboxFixture) // leaves what the stopped start left
		runs string
		left []string
	}{
		{name: "before the rename is durable", stop: func(*inboxFixture) {}, runs: inboxPushed, left: []string{}},
		{name: "before the active pointer, no candidate", stop: func(f *inboxFixture) {
			_, try, _ := f.take()
			require.NotNil(f.t, try)
		}, runs: inboxStored, left: []string{"config-pushed.conf.refused"}},
		{name: "before the active pointer, a candidate", stop: func(f *inboxFixture) {
			_, try, _ := f.take()
			require.NotNil(f.t, try)
			publish(f, false)
		}, runs: inboxStored, left: []string{"config-pushed.conf.refused"}},
		{name: "before the removal is durable", stop: func(f *inboxFixture) {
			_, try, _ := f.take()
			require.NotNil(f.t, try)
			publish(f, true)
		}, runs: inboxPushed, left: []string{}},
		{name: "after the removal is durable", stop: func(f *inboxFixture) {
			_, try, _ := f.take()
			require.NotNil(f.t, try)
			_, err := f.serve(try)
			require.NoError(f.t, err)
		}, runs: inboxPushed, left: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInboxFixture(t, true)
			f.push(inboxPushed)
			tc.stop(f)

			// The hub clears a half-made candidate before it calls the step.
			require.NoError(t, storage.ClearCandidate(f.store, inboxConfigName))
			f.nextStart()
			runs, try, _ := f.take()
			if try != nil {
				_, err := f.serve(try)
				require.NoError(t, err)
			}
			require.Equal(t, tc.runs, runs)
			require.Equal(t, tc.runs, f.stored(), "the text that runs is the active version")
			require.Equal(t, tc.left, f.files())
		})
	}
}

// inboxPeers is a BGP configuration whose peer paris is complete but for its remote
// AS, which more supplies.
func inboxPeers(more string) string {
	return "set bgp router-id 1.2.3.4\nset bgp session asn local 65000\n" +
		"set bgp peer paris connection remote ip 192.0.2.1\nset bgp peer paris connection local ip 127.0.0.1\n" + more
}

// VALIDATES: AC-5. A refused file, and one that sets nothing, is kept with its
// bytes, the start runs the stored configuration, which does not change, and
// the operator reads the reason, the path and the fix.
// PREVENTS: the deletion of the operator's only copy, and a start on an empty
// configuration.
func TestPushedConfigRefusedKeepsTheFile(t *testing.T) {
	for _, tc := range []struct {
		name, text, reason string
	}{
		{name: "malformed", text: inboxMalformed, reason: "this"},
		{name: "empty", text: "", reason: "holds no setting"},
		{name: "comments alone", text: "# ze-schema: 26.18.51\n\n# nothing here\n", reason: "holds no setting"},
		// A start accepts each one below and leaves something down, and every later commit is refused for it.
		{name: "two services on one port", reason: "bind to the same endpoint",
			text: "set environment ssh enabled true\nset environment ssh server main ip 127.0.0.1\nset environment ssh server main port 18099\n" +
				"set environment web enabled true\nset environment web server main ip 127.0.0.1\nset environment web server main port 18099\n"},
		{name: "a peer without its remote AS", text: inboxPeers(""), reason: "has no session asn remote"},
		{name: "two peers with one address", text: inboxPeers("set bgp peer paris session asn remote 65001\n") +
			"set bgp peer rome connection remote ip 192.0.2.1\nset bgp peer rome connection local ip 127.0.0.1\n" +
			"set bgp peer rome session asn remote 65001\n", reason: "duplicate remote IP 192.0.2.1"},
		{name: "MCP with a secret and no TLS off loopback", reason: "MCP",
			text: "set environment mcp enabled true\nset environment mcp bind-remote true\nset environment mcp auth-mode secret\n" +
				"set environment mcp secret s3cret-value\nset environment mcp server main ip 0.0.0.0\nset environment mcp server main port 18098\n"},
		{name: "gNMI without TLS off loopback", reason: "gNMI",
			text: "set environment gnmi enabled true\nset environment gnmi server main ip 0.0.0.0\nset environment gnmi server main port 18097\n"},
		{name: "looking glass with a login and no TLS off loopback", reason: "looking",
			text: "set environment looking-glass enabled true\nset environment looking-glass auth-mode user\n" +
				"set environment looking-glass server main ip 0.0.0.0\nset environment looking-glass server main port 18096\nset environment looking-glass server main tls false\n"},
		{name: "MCP with a certificate and no key", reason: "tls",
			text: "set environment mcp enabled true\nset environment mcp auth-mode secret\nset environment mcp secret s3cret-value\n" +
				"set environment mcp tls cert /perm/ze/mcp.pem\nset environment mcp server main ip 127.0.0.1\nset environment mcp server main port 18094\n"},
		{name: "a fault only a plugin sees", text: "set policy address-group uk country GB\n", reason: "country needs the files of"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInboxFixture(t, true)
			f.push(tc.text)
			before := f.configKeys()

			runs, try, stderr := f.take()
			require.Nil(t, try)
			require.Equal(t, inboxStored, runs, "this start runs the stored configuration")
			require.Equal(t, before, f.configKeys(), "the stored configuration is unchanged")
			f.requireRefused(tc.text)

			refused := pushedRefusedPath(f.path)
			require.Contains(t, stderr, "was not used: ")
			require.Contains(t, stderr, tc.reason)
			require.Contains(t, stderr, "The file is now "+refused)
			require.Contains(t, stderr, "mv "+refused+" "+f.path)
			require.Contains(t, stderr, hub.CodeDoctorConfigPushNotApplied, "the log line carries the code")
		})
	}
}

// VALIDATES: the one fault left to the start. The secret of an MCP listener can come
// from --mcp-secret, which the check of a file cannot see, so the file gets its try.
// PREVENTS: the refusal of a file that is right for the way this Ze is started.
func TestPushedConfigMissingCredentialGetsItsTry(t *testing.T) {
	f := newInboxFixture(t, true)
	f.push("set environment mcp enabled true\nset environment mcp server main ip 127.0.0.1\nset environment mcp server main port 18095\n")
	_, try, stderr := f.take()
	require.NotNil(t, try, stderr)
}

// VALIDATES: a setting that the environment of this Ze supplies counts, as it does at
// the start and in a commit: gNMI off loopback takes its certificate from there.
// PREVENTS: the refusal of a file that a commit accepts.
func TestPushedConfigReadsTheEnvironmentOfZe(t *testing.T) {
	f := newInboxFixture(t, true)
	for key, value := range map[string]string{"ze.gnmi.tls.cert": "/perm/ze/gnmi.pem", "ze.gnmi.tls.key": "/perm/ze/gnmi.key"} {
		require.NoError(t, env.Set(key, value))
		t.Cleanup(func() { require.NoError(t, env.Set(key, "")) })
	}
	f.push("set environment gnmi enabled true\nset environment gnmi server main ip 0.0.0.0\nset environment gnmi server main port 18097\n")
	_, try, stderr := f.take()
	require.NotNil(t, try, stderr)
}

// VALIDATES: AC-5 when the stored configuration declares an external plugin. The
// verdict is then the boot's, and an empty file must not get a try from that.
func TestPushedConfigEmptyBesideExternalPlugin(t *testing.T) {
	const external = "bus {\n\tendpoint probe {\n\t\texternal {\n\t\t\trun \"/bin/true\";\n\t\t}\n\t\tencoding json;\n\t}\n}\n"
	f := newInboxFixture(t, true)
	f.commit(external)
	f.push("")
	runs, try, _ := f.take()
	require.Nil(t, try, "an empty file is refused before the boot")
	require.Equal(t, external, runs)
	f.requireRefused("")
}

// VALIDATES: AC-6. One case for each of the first four rows of "When a file
// operation or the store fails", one for a file that Ze cannot read, and one for
// a refused text whose rename fails. Each start runs the text the row says, the
// operator reads the path and the cause, and the next start does what the row
// says.
// PREVENTS: a file that runs a second time because Ze could not move it.
func TestPushedConfigNotTaken(t *testing.T) {
	failRename := func(f *inboxFixture, target string) {
		f.inbox.files.rename = func(from, to string) error {
			if to == target {
				return errInboxDenied
			}
			return os.Rename(from, to)
		}
	}

	t.Run("rename to taken", func(t *testing.T) {
		f := newInboxFixture(t, true)
		f.push(inboxPushed)
		failRename(f, pushedTakenPath(f.path))
		runs, try, stderr := f.take()
		require.Nil(t, try)
		require.Equal(t, inboxStored, runs)
		require.Equal(t, []string{"config-pushed.conf"}, f.files(), "the file stays in the inbox")
		require.Contains(t, stderr, "Ze could not move "+f.path)
		require.Contains(t, stderr, errInboxDenied.Error())

		f.commit(inboxCommitted)
		f.nextStart()
		failRename(f, pushedTakenPath(f.path))
		runs, _, _ = f.take()
		require.Equal(t, inboxCommitted, runs, "a file that cannot move does not undo the commit")

		f.nextStart()
		runs, try, _ = f.take()
		require.NotNil(t, try, "the file never ran, so it still has its try")
		require.Equal(t, inboxPushed, runs)
	})

	t.Run("sync after that rename", func(t *testing.T) {
		f := newInboxFixture(t, true)
		f.push(inboxPushed)
		f.inbox.files.syncFolder = func(string) error { return errInboxDenied }
		runs, try, stderr := f.take()
		require.Nil(t, try)
		require.Equal(t, inboxStored, runs)
		f.requireRefused(inboxPushed)
		require.Contains(t, stderr, "Ze could not use the file from "+f.path)
		require.Contains(t, stderr, errInboxDenied.Error())

		f.commit(inboxCommitted)
		f.nextStart()
		runs, _, _ = f.take()
		require.Equal(t, inboxCommitted, runs)
	})

	t.Run("rename to refused", func(t *testing.T) {
		f := newInboxFixture(t, true)
		f.push(inboxMalformed)
		failRename(f, pushedRefusedPath(f.path))
		runs, try, stderr := f.take()
		require.Nil(t, try)
		require.Equal(t, inboxStored, runs)
		require.Equal(t, []string{"config-pushed.conf.taken"}, f.files())
		require.Contains(t, stderr, "Ze could not clear "+pushedTakenPath(f.path))
		require.Contains(t, stderr, errInboxDenied.Error())
		require.Contains(t, stderr, hub.CodeDoctorConfigPushNotCleared)

		// A second start takes no new file while the taken one cannot move,
		// and runs neither of the two.
		f.push(inboxPushed)
		f.nextStart()
		failRename(f, pushedRefusedPath(f.path))
		runs, try, _ = f.take()
		require.Nil(t, try)
		require.Equal(t, inboxStored, runs)
		require.Equal(t, []string{"config-pushed.conf", "config-pushed.conf.taken"}, f.files())
	})

	t.Run("removal after the text is active", func(t *testing.T) {
		for _, committed := range []bool{false, true} {
			f := newInboxFixture(t, true)
			f.push(inboxPushed)
			f.inbox.files.remove = func(string) error { return errInboxDenied }
			runs, try, _ := f.take()
			require.Equal(t, inboxPushed, runs)
			stderr, err := f.serve(try)
			require.NoError(t, err, "the record succeeds, so commits are possible")
			require.Equal(t, inboxPushed, f.stored())
			require.Equal(t, []string{"config-pushed.conf.taken"}, f.files())
			require.Contains(t, stderr, "Ze could not clear "+pushedTakenPath(f.path))
			require.Contains(t, stderr, errInboxDenied.Error())

			want, left := inboxPushed, []string{}
			if committed {
				f.commit(inboxCommitted)
				want, left = inboxCommitted, []string{"config-pushed.conf.refused"}
			}
			f.nextStart()
			runs, try, _ = f.take()
			require.Nil(t, try, "a taken file never runs")
			require.Equal(t, want, runs)
			require.Equal(t, left, f.files())
		}
	})

	t.Run("a file Ze cannot read", func(t *testing.T) {
		f := newInboxFixture(t, true)
		f.push(inboxPushed)
		f.inbox.files.read = func(name string) ([]byte, error) {
			if _, err := os.Stat(name); err != nil {
				return nil, err
			}
			return nil, errInboxDenied
		}
		runs, try, stderr := f.take()
		require.Nil(t, try)
		require.Equal(t, inboxStored, runs)
		f.requireRefused(inboxPushed)
		require.Contains(t, stderr, "Ze could not use the file from "+f.path)
		require.Contains(t, stderr, errInboxDenied.Error())
	})
}

// VALIDATES: AC-8. The boot refuses a pushed text on a device where no
// configuration has run. The launcher executes Ze again with no mark, prints the
// refusal and never NoRescueError, and the new process runs the configuration of
// the image and keeps the file.
// PREVENTS: an exit 1 while a configuration that works is stored, and a start
// that skips the inbox because it carries the mark.
func TestPushedConfigRefusedAtBootRunsTheStoredOne(t *testing.T) {
	savedExec, savedExe, savedPath := rescueExecFn, rescueExecutableFn, pushedConfigPath
	t.Cleanup(func() { rescueExecFn, rescueExecutableFn, pushedConfigPath = savedExec, savedExe, savedPath })
	f := newInboxFixture(t, false)
	pushedConfigPath = f.path
	f.push(inboxPushed)

	var executed [][]string
	rescueExecutableFn = func() (string, error) { return "/usr/local/bin/ze", nil }
	rescueExecFn = func(_ string, _, environ []string) error {
		executed = append(executed, environ)
		return nil
	}
	var code int
	stderr := captureStderr(t, func() {
		code = runOwnedDaemonStore(f.store, func(borrowed storage.Storage) int {
			stored, err := storage.ReadConfigSource(borrowed, inboxConfigName)
			require.NoError(t, err)
			try := f.inbox.take(stored)
			require.NotNil(t, try)
			hub.SetActivePushedTry(try)
			hub.ConfigRescue(hub.RescueRequest{
				ConfigPath: inboxConfigName,
				Reason:     hub.RescueReasonPluginSchema,
				Cause:      errors.New("refused"),
				Pushed:     true,
			})
			return 1
		})
	})
	require.Equal(t, 1, code)
	require.Len(t, executed, 1, "Ze executes itself once")
	require.Empty(t, env.LookupIn(executed[0], hub.EnvConfigRescueMark), "the new process is an ordinary start")
	require.Contains(t, stderr, "Ze refused the configuration in "+f.path)
	require.NotContains(t, stderr, "no earlier configuration is recorded")
	require.Nil(t, hub.ActivePushedTry(), "the launcher clears the try")

	reopened, err := storage.Open(f.storeDir)
	require.NoError(t, err)
	t.Cleanup(func() { reopened.Close() }) //nolint:errcheck // test cleanup
	f.store = storage.BindConfigSource(reopened, inboxConfigName, storage.ConfigSourceStored)
	f.nextStart()
	runs, try, _ := f.take()
	require.Nil(t, try)
	require.Equal(t, inboxStored, runs)
	f.requireRefused(inboxPushed)
}

// VALIDATES: the table "Messages", one case for each row that cmd/ze prints:
// the problem, the reason and the fix, and the code on the log line. AC-16: a
// start that served with the text and failed later says nothing about the file.
func TestPushedConfigMessages(t *testing.T) {
	const inbox = "/perm/ze/config-pushed.conf"
	in := newPushedInbox(inbox, inboxConfigName, nil)
	again := "mv " + inbox + ".refused " + inbox + ", then restart ze: "
	mark := hub.RescueMark{Line: 7, SettingPath: "system/log/level"}
	for _, tc := range []struct {
		name  string
		print func()
		code  string
		want  []string
	}{
		{name: "refused before the boot", code: hub.CodeDoctorConfigPushNotApplied,
			print: func() { reportPushed(in.refusedBeforeBoot(errPushedEmpty), hub.CodeDoctorConfigPushNotApplied) },
			want: []string{"the configuration in " + inbox + " was not used: the file holds no setting",
				"The file is now " + inbox + ".refused", "fix: ze config validate " + inbox + ".refused, correct what it reports, then " + again}},
		{name: "a taken file is found", code: hub.CodeDoctorConfigPushNotApplied,
			print: func() { reportPushed(in.earlierTryFailed(nil), hub.CodeDoctorConfigPushNotApplied) },
			want: []string{"Ze did not keep the configuration in " + inbox, "ended before Ze stored the configuration, or could not remove the file",
				"fix: ze config validate " + inbox + ".refused, correct what it reports, then " + again}},
		{name: "refused by the boot", code: hub.CodeDoctorConfigPushNotApplied,
			print: func() { reportPushed(pushedRefusedAtBoot(inbox, mark), hub.CodeDoctorConfigPushNotApplied) },
			want: []string{"Ze refused the configuration in " + inbox + " at line 7 (system/log/level)",
				"Ze starts again now with the configuration it already had", "fix: ze config validate " + inbox + ".refused, correct what it reports, then " + again}},
		{name: "ended before it served", code: hub.CodeDoctorConfigPushNotApplied,
			print: func() { reportPushed(pushedTryEnded(inbox), hub.CodeDoctorConfigPushNotApplied) },
			want: []string{"Ze did not start with the configuration in " + inbox, "the next start runs the configuration that Ze already had",
				"fix: ze start\n"}},
		{name: "cannot be read", code: hub.CodeDoctorConfigPushNotApplied,
			print: func() { reportPushed(in.unusable(errInboxDenied), hub.CodeDoctorConfigPushNotApplied) },
			want: []string{"Ze could not use the file from " + inbox, errInboxDenied.Error(),
				"fix: copy the file to " + inbox + " again, readable by the user Ze runs as, then restart ze: "}},
		{name: "cannot be taken", code: hub.CodeDoctorConfigPushNotApplied,
			print: func() { reportPushed(in.notTaken(errInboxDenied), hub.CodeDoctorConfigPushNotApplied) },
			want: []string{"Ze could not move " + inbox, errInboxDenied.Error(),
				"fix: ze config import --name " + inboxConfigName + " " + inbox + " && rm " + inbox + "\n"}},
		{name: "cannot be cleared", code: hub.CodeDoctorConfigPushNotCleared,
			print: func() { reportPushed(in.notCleared(errInboxDenied, nil), hub.CodeDoctorConfigPushNotCleared) },
			want: []string{"Ze could not clear " + inbox + ".taken", errInboxDenied.Error(),
				"the file never runs again, but Ze takes no new file while it is there", "fix: rm " + inbox + ".taken\n"}},
		{name: "not recorded", code: codePushedRecordFailed,
			print: func() { reportPushed(in.recordFailed(errInboxDenied), codePushedRecordFailed) },
			want: []string{"configuration changes are refused until ze restarts", errInboxDenied.Error(),
				"the next start runs the configuration that is stored", "fix: ze data check, then restart ze: ", again}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stderr := captureStderr(t, tc.print)
			for _, want := range tc.want {
				require.Contains(t, strings.ToLower(stderr), strings.ToLower(want))
			}
			require.Contains(t, stderr, "code="+tc.code)
		})
	}

	for _, served := range []bool{false, true} {
		f := newInboxFixture(t, true)
		stderr := captureStderr(t, func() {
			runOwnedDaemonStore(f.store, func(storage.Storage) int {
				try := &hub.PushedTry{}
				if served {
					try.MarkServed()
				}
				hub.SetActivePushedTry(try)
				return 1
			})
		})
		if served {
			require.NotContains(t, stderr, "Ze did not start with", "a later failure is no failed try")
			continue
		}
		require.Contains(t, stderr, "Ze did not start with the configuration in")
	}
}

// VALIDATES: the refusal before the boot names the setting and the line, and
// never the refused value, which can be a secret.
func TestPushedConfigReasonHoldsNoValue(t *testing.T) {
	f := newInboxFixture(t, true)
	f.push("system {\n\tlog {\n\t\tlevel hunter2;\n\t}\n}\n")
	_, try, stderr := f.take()
	require.Nil(t, try)
	require.Contains(t, stderr, "level")
	require.NotContains(t, stderr, "hunter2")
	require.Contains(t, stderr, "fix: ze config validate "+f.path+".refused", "the command that prints the whole reason")
}

// VALIDATES: AC-14. The check before the boot publishes no setting of the text
// it judges, so a refused file changes no log or environment setting of the
// stored configuration that runs in its place.
func TestJudgeConfigBeforeBootPublishesNothing(t *testing.T) {
	newInboxFixture(t, true)
	before := env.Get("ze.log")
	judgedAtBoot, err := judgeConfigBeforeBoot([]byte("set system log level debug\n"), []byte(inboxStored), nil, infra.ReadConfigToStore)
	require.NoError(t, err)
	require.False(t, judgedAtBoot, "the full verdict is given here, by a full load")
	require.Equal(t, before, env.Get("ze.log"))
}

// VALIDATES: an empty inbox is the ordinary start: no pushed text, and no file
// made.
func TestPushedInboxEmptyFolder(t *testing.T) {
	f := newInboxFixture(t, true)
	runs, try, stderr := f.take()
	require.Nil(t, try)
	require.Equal(t, inboxStored, runs)
	require.Equal(t, inboxStored, f.stored(), "the store changed with no pushed file")
	require.Empty(t, f.files())
	require.Empty(t, stderr)
}

// The variables that turn a run of this test binary into one `ze start`.
const (
	startChildInbox = "ZE_TEST_PUSHED_CHILD_INBOX"
	startChildArgs  = "ZE_TEST_PUSHED_CHILD_ARGS"
)

// inStartChild runs one real start when this process is the child of
// realStart, and answers whether it did.
func inStartChild() bool {
	inbox := os.Getenv(startChildInbox)
	if inbox == "" {
		return false
	}
	pushedConfigPath = inbox
	cmdStart(strings.Fields(os.Getenv(startChildArgs)), nil, 0, -1, "", "", "", false, false)
	return true
}

// realStart runs `ze start <args>` on the store at f.storeDir in a process of
// its own, because a start fixes state for the life of its process. When serves
// is set it stops the daemon once it serves. It answers all the output. The
// store of f MUST be closed.
func realStart(t *testing.T, f *inboxFixture, serves bool, args string, environ ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	ready := filepath.Join(t.TempDir(), "ready")
	name, _, _ := strings.Cut(t.Name(), "/")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+name+"$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(env.Without(os.Environ(), "ze.le.build.name", "ze.ready.file", "ze.config.dir"), startChildInbox+"="+f.path, startChildArgs+"="+args,
		"ZE_CONFIG_DIR="+f.storeDir, "ZE_READY_FILE="+ready)
	cmd.Env = append(cmd.Env, environ...)
	var output strings.Builder
	cmd.Stdout = &output
	cmd.Stderr = &output
	require.NoError(t, cmd.Start())
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	if serves {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for up := false; !up; {
			select {
			case err := <-exited:
				t.Fatalf("the start ended before it served: %v\n%s", err, output.String())
			case <-tick.C:
				_, err := os.Stat(ready)
				up = err == nil
			}
		}
		require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	}
	if err := <-exited; err != nil {
		t.Logf("the start ended with %v", err) // a refused start exits 1: the callers judge its output
	}
	require.NoError(t, ctx.Err(), "the start did not end")
	return output.String()
}

// VALIDATES: AC-17. A start with a good file, a refused file or no file writes
// none of the keys that went with the monitor. AC-1 and AC-5 through a real
// `ze start`: the good text is the active version afterwards, the refused one is
// kept.
// PREVENTS: a hash or a copy that Ze writes at each start and nothing reads.
func TestStartWritesNoRemovedKey(t *testing.T) {
	if inStartChild() {
		return
	}
	for _, tc := range []struct {
		name, text, stored string
		files              []string
	}{
		{name: "good file", text: inboxPushed, stored: inboxPushed, files: []string{}},
		{name: "refused file", text: inboxMalformed, stored: inboxStored, files: []string{"config-pushed.conf.refused"}},
		{name: "no file", stored: inboxStored, files: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInboxFixture(t, true)
			if tc.text != "" {
				f.push(tc.text)
			}
			require.NoError(t, f.store.Close())
			output := realStart(t, f, true, "")

			reopened, err := storage.Open(f.storeDir)
			require.NoError(t, err, output)
			defer reopened.Close() //nolint:errcheck // test cleanup
			f.store = storage.BindConfigSource(reopened, inboxConfigName, storage.ConfigSourceStored)
			for _, key := range []string{
				"meta/config/active-hash",
				"meta/config/last-known-good-pushed",
				"meta/config/health-revert-previous",
			} {
				_, err := reopened.ReadKey(key)
				require.ErrorIs(t, err, fs.ErrNotExist, "the start wrote %s", key)
			}
			require.Equal(t, tc.stored, f.stored(), output)
			require.Equal(t, tc.files, f.files(), output)
		})
	}
}

// VALIDATES: AC-11. A start with an explicit file, a managed start and a start
// that runs an earlier configuration leave the inbox as it is. Each runs a
// configuration that the boot refuses, so the start ends by itself after the
// point where an ordinary start takes the file, which the last case shows.
func TestPushedConfigNotReadByOtherStarts(t *testing.T) {
	if inStartChild() {
		return
	}
	for _, tc := range []struct {
		name  string
		setup func(f *inboxFixture) (args string, environ []string)
		files []string
	}{
		{name: "explicit file", setup: func(f *inboxFixture) (string, []string) {
			path := filepath.Join(f.storeDir, "router.conf")
			require.NoError(f.t, os.WriteFile(path, []byte(inboxMalformed), 0o600))
			return path, nil
		}, files: []string{"config-pushed.conf"}},
		{name: "managed", setup: func(f *inboxFixture) (string, []string) {
			f.commit(inboxMalformed)
			require.NoError(f.t, f.store.WriteKey(zefs.KeyInstanceManaged.Pattern, []byte("true")))
			return "", nil
		}, files: []string{"config-pushed.conf"}},
		{name: "earlier configuration", setup: func(f *inboxFixture) (string, []string) {
			f.commit(inboxMalformed)
			_, err := storage.RecordActiveAsRecovery(f.store, inboxConfigName)
			require.NoError(f.t, err)
			mark, err := hub.MarshalRescueMark(hub.RescueMark{ConfigPath: inboxConfigName, Reason: hub.RescueReasonLoadConfig})
			require.NoError(f.t, err)
			return "", []string{"ZE_INTERNAL_CONFIG_RESCUE=" + mark}
		}, files: []string{"config-pushed.conf"}},
		{name: "ordinary start", setup: func(f *inboxFixture) (string, []string) {
			f.commit(inboxMalformed)
			return "", nil
		}, files: []string{"config-pushed.conf.refused"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInboxFixture(t, true)
			f.push(inboxMalformed + " pushed")
			args, environ := tc.setup(f)
			require.NoError(t, f.store.Close())
			output := realStart(t, f, false, args, environ...)
			require.Equal(t, tc.files, slices.Clip(f.files()), output)
		})
	}
}
