package fixture

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testBootstrapConfig = "environment { ssh { server main {\nip 127.0.0.1;\nport 2222;\n} } }\n"

// bootstrapTree makes what a first `ze init --automatic` leaves, and answers the
// path of its one configuration.
func bootstrapTree(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	config := filepath.Join("fresh", "database", "file", "active", "ze.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(config), 0o700))
	require.NoError(t, os.Mkdir(filepath.Join("fresh", "crash"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join("fresh", "database.lock"), nil, 0o600))
	require.NoError(t, os.WriteFile(config, []byte(testBootstrapConfig), 0o600))
	return config
}

// TestInitAutomaticBootstrap spoils one fact of a clean bootstrap at a time.
//
// VALIDATES: the modes of the four nodes, the loopback listener, the absence of
// a claimed interface, and that no other entry exists.
// PREVENTS: a bootstrap that listens elsewhere, or leaves a readable directory or
// a stray file, passing.
func TestInitAutomaticBootstrap(t *testing.T) {
	chmod := func(path string, mode fs.FileMode) func(*testing.T, string) {
		return func(t *testing.T, _ string) {
			t.Helper()
			require.NoError(t, os.Chmod(path, mode))
		}
	}
	write := func(content string) func(*testing.T, string) {
		return func(t *testing.T, config string) {
			t.Helper()
			require.NoError(t, os.WriteFile(config, []byte(content), 0o600))
		}
	}
	for _, test := range []struct {
		name  string
		spoil func(t *testing.T, config string)
		want  string
	}{
		{"clean", func(*testing.T, string) {}, ""},
		{"no crash directory", func(t *testing.T, _ string) { require.NoError(t, os.Remove("fresh/crash")) }, ""},
		{"readable directory", chmod("fresh", 0o755), "fresh mode=drwxr-xr-x"},
		{"readable crash directory", chmod("fresh/crash", 0o750), "fresh/crash mode="},
		{"readable lock", chmod("fresh/database.lock", 0o640), "database.lock mode="},
		{"linked crash directory", func(t *testing.T, _ string) {
			require.NoError(t, os.Remove("fresh/crash"))
			require.NoError(t, os.Symlink("/", "fresh/crash"))
		}, "fresh/crash mode="},
		{"hidden leftover", func(t *testing.T, _ string) {
			require.NoError(t, os.WriteFile("fresh/.left", nil, 0o600))
		}, "unexpected entry in fresh: .left"},
		{"no configuration", func(t *testing.T, config string) { require.NoError(t, os.Remove(config)) }, "no active configuration"},
		{"another address", write("ip 0.0.0.0;\nport 2222;\n"), `lacks "ip 127.0.0.1;"`},
		{"another port", write("ip 127.0.0.1;\nport 22;\n"), `lacks "port 2222;"`},
		{"claimed interface", write(testBootstrapConfig + "interface {\n}\n"), "claims a host interface"},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.spoil(t, bootstrapTree(t))
			err := initAutomaticBootstrap(t.Context(), []string{"fresh"})
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TestInitAutomaticSnapshot takes a snapshot before and after each change a
// second run must not make.
//
// VALIDATES: the same state gives the same octets, and a changed content, mode,
// or set of nodes gives others.
// PREVENTS: a diff of two snapshots that cannot see the change it is there for.
func TestInitAutomaticSnapshot(t *testing.T) {
	config := bootstrapTree(t)
	snapshot := func() string {
		t.Helper()
		require.NoError(t, initAutomaticSnapshot(t.Context(), []string{"fresh", "out.snap"}))
		return readRunFile(t, "out.snap")
	}
	before := snapshot()
	assert.Equal(t, before, snapshot())

	require.NoError(t, os.WriteFile(config, []byte(testBootstrapConfig+"\n"), 0o600))
	content := snapshot()
	assert.NotEqual(t, before, content)
	require.NoError(t, os.Chmod(config, 0o400))
	mode := snapshot()
	assert.NotEqual(t, content, mode)
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(config), "more"), nil, 0o600))
	nodes := snapshot()
	assert.NotEqual(t, mode, nodes)
	require.NoError(t, os.Chmod("fresh", 0o750)) //nolint:gosec // a change the snapshot must show
	assert.NotEqual(t, nodes, snapshot())
}

// TestInitAutomaticSafety runs the seven cases against a stand-in that fills a
// directory and then refuses it, and against ones that get it wrong.
//
// VALIDATES: a refusal with the fix text that changes nothing passes; an
// acceptance, a refusal without the fix and a repaired mode each fail.
// PREVENTS: the safety step passing because ze failed for any other reason.
func TestInitAutomaticSafety(t *testing.T) {
	const first = `#!/bin/sh
d=$ZE_CONFIG_DIR
if [ ! -e "$d" ]; then
	exec mkdir -p -m 700 "$d" "$d/crash" "$d/database/meta/ssh"
fi
`
	for _, test := range []struct{ name, then, want string }{
		{"refuses", "echo 'fix: chmod 0700 there' >&2\nexit 1\n", ""},
		{"accepts", "exit 0\n", "sym-dir: ze init --automatic accepted"},
		{"no fix", "echo broken >&2\nexit 1\n", `sym-dir: the refusal holds no "fix: "`},
		{"another fix", "echo 'fix: ze init' >&2\nexit 1\n", `bad-mode-dir: the refusal holds no "fix: chmod 0700 "`},
		{"repairs the mode", "chmod 700 \"$d\"\necho 'fix: chmod 0700 there' >&2\nexit 1\n", "bad-mode-dir: "},
		{"writes through the link", "touch \"$d/database\"\necho 'fix: chmod 0700 there' >&2\nexit 1\n", "sym-dir: the link's target received database"},
	} {
		t.Run(test.name, func(t *testing.T) {
			programs := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(programs, "ze"), []byte(first+test.then), 0o700)) //nolint:gosec // the stand-in must be executable
			t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Chdir(t.TempDir())
			err := initAutomaticSafety(t.Context(), nil)
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
		})
	}
	require.ErrorContains(t, initAutomaticSafety(t.Context(), []string{"fresh"}), "usage: install/init-automatic-safety")
}
