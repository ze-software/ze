// Design: docs/architecture/provisioning/pxe-staging.md -- target password input and hash

package provision

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: a pipe supplies one password and the generated image server
// configuration authenticates only those bytes.
// PREVENTS: trimming a space, hashing a second line, or forwarding clear text.
func TestProvisionPasswordPipe(t *testing.T) {
	t.Parallel()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	defer reader.Close() //nolint:errcheck // test cleanup
	defer writer.Close() //nolint:errcheck // test cleanup
	const secret = "  synthetic test input  "
	_, err = writer.WriteString(secret + "\r\nignored\n")
	require.NoError(t, err)

	var output bytes.Buffer
	hash, err := hashPassword(reader, &output)
	require.NoError(t, err)
	require.Empty(t, output.String())
	config := generateConfig(configParams{
		network: "192.0.2.0/24", serverIP: "192.0.2.1", sshUsername: "admin", sshPassHash: hash,
	})
	require.NotContains(t, config, secret)
	_, block, found := strings.Cut(config, "    image-server {\n")
	require.True(t, found)
	_, value, found := strings.Cut(block, "        ssh-password-hash \"")
	require.True(t, found)
	staged, _, found := strings.Cut(value, "\";\n")
	require.True(t, found)
	require.Equal(t, hash, staged)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(staged), []byte(secret)))
	require.ErrorIs(t, bcrypt.CompareHashAndPassword([]byte(staged), []byte(strings.TrimSpace(secret))), bcrypt.ErrMismatchedHashAndPassword)
}

// VALIDATES: a password at the bcrypt byte limit survives redirection.
// PREVENTS: requiring a final newline or counting CRLF against the limit.
func TestProvisionPasswordRedirect(t *testing.T) {
	t.Parallel()
	secret := strings.Repeat("é", 36)
	for _, end := range []string{"", "\n", "\r\n"} {
		path := filepath.Join(t.TempDir(), "input")
		require.NoError(t, os.WriteFile(path, []byte(secret+end), 0o600))
		file, err := os.Open(path)
		require.NoError(t, err)
		data, err := readPassword(file, io.Discard)
		require.NoError(t, file.Close())
		require.NoError(t, err)
		require.Equal(t, secret, string(data))
	}
}

// VALIDATES: a broken stream and invalid data are refused with a safe remedy.
// PREVENTS: bcrypt accepting a truncated password or an error exposing input.
func TestProvisionPasswordRefusals(t *testing.T) {
	t.Parallel()
	const marker = "synthetic-input-marker"
	failure := iotest.ErrReader(errors.New(marker))
	for _, tc := range []struct {
		name  string
		input io.Reader
	}{
		{"empty", strings.NewReader("")},
		{"blank", strings.NewReader("\r\n" + marker)},
		{"nul", strings.NewReader(marker + "\x00\n")},
		{"too-long", strings.NewReader(strings.Repeat("a", 73))},
		{"too-long-crlf", strings.NewReader(strings.Repeat("a", 73) + "\r\n")},
		{"oversize", strings.NewReader(strings.Repeat(marker, 1000))},
		{"broken", io.MultiReader(strings.NewReader(marker), failure)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			hash, err := hashPassword(tc.input, &output)
			require.Empty(t, hash)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok)
			require.Contains(t, refusal.Fix(), "--ssh-password-stdin")
			require.NotContains(t, err.Error(), marker)
			require.NotContains(t, output.String(), marker)
		})
	}
}

// VALIDATES: the password never appears on the terminal and echo is restored.
// PREVENTS: treating an interactive login as a pipe.
func TestProvisionPasswordTerminal(t *testing.T) {
	t.Parallel()
	master, tty, err := pty.Open()
	require.NoError(t, err)
	defer tty.Close()    //nolint:errcheck // test cleanup
	defer master.Close() //nolint:errcheck // test cleanup
	fd := int(tty.Fd())
	before, err := term.GetState(fd)
	require.NoError(t, err)
	type answer struct {
		password []byte
		err      error
	}
	done := make(chan answer, 1)
	var prompt bytes.Buffer
	go func() {
		password, readErr := readPassword(tty, &prompt)
		done <- answer{password, readErr}
	}()
	require.Eventually(t, func() bool {
		current, stateErr := term.GetState(fd)
		return stateErr == nil && !reflect.DeepEqual(before, current)
	}, 5*time.Second, time.Millisecond)
	const marker = "synthetic-terminal-input"
	_, err = master.WriteString(marker + "\n")
	require.NoError(t, err)
	select {
	case result := <-done:
		require.NoError(t, result.err)
		require.Equal(t, marker, string(result.password))
	case <-time.After(5 * time.Second):
		t.Fatal("terminal password read did not return")
	}
	after, err := term.GetState(fd)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.NotContains(t, prompt.String(), marker)
	// An echo would have reached the master before this byte.
	_, err = tty.WriteString("!")
	require.NoError(t, err)
	var first [1]byte
	_, err = io.ReadFull(master, first[:])
	require.NoError(t, err)
	require.Equal(t, byte('!'), first[0])
}
