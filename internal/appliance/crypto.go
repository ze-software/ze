// Design: docs/architecture/appliance/builder.md -- Argon2id KDF + ChaCha20-Poly1305 AEAD encryption

package appliance

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unlockCommand starts the passphrase agent. A running agent is replaced.
const unlockCommand = kernelbuilder.HostDriver + " appliance unlock"

var (
	errCiphertextTooShort = errors.New("ciphertext too short")
	errDecryptionFailed   = opererr.New(
		"decryption failed: the passphrase in use does not open this file",
		"the file was encrypted with another passphrase, or it is damaged. A running passphrase agent is used first, then ZE_APPLIANCE_PASSPHRASE. Start the agent again in a second terminal, and type the passphrase the file was encrypted with",
		unlockCommand)
	errNoPassphrase = opererr.New(
		"no appliance passphrase is available",
		"the files this command reads or writes are encrypted, no passphrase agent is running, and ZE_APPLIANCE_PASSPHRASE is not set. Start the agent in a second terminal and type the passphrase there, or set ZE_APPLIANCE_PASSPHRASE to it",
		unlockCommand)
	errNoAgentRunning      = errors.New("no passphrase agent is running")
	errAgentAnswerNotWhole = errors.New("the answer was empty or cut short")
)

// The sources ResolvePassphrase answers.
const (
	passphraseFromAgent    = "agent"
	passphraseFromVariable = "env"
	passphraseFromPrompt   = "prompt"
)

const (
	saltSize        = 16
	argonTime       = 3
	argonMemory     = 64 * 1024 // 64 MiB
	argonThreads    = 4
	argonKeyLen     = 32
	encryptedMarker = ".encrypted"
	passphraseKey   = "ze.appliance.passphrase" //nolint:gosec // env var key name, not a credential
)

var _ = env.MustRegister(env.EnvEntry{
	Key: passphraseKey, Type: envTypeString,
	Description: "Appliance encryption passphrase (CI only, not recommended for production)",
	Secret:      true,
})

func DeriveKey(passphrase, salt []byte) []byte {
	return argon2.IDKey(passphrase, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
}

func Encrypt(plaintext, passphrase []byte) ([]byte, error) {
	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	key := DeriveKey(passphrase, salt)
	defer ZeroBytes(key)

	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, fmt.Errorf("create AEAD: %w", err)
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	ciphertext := aead.Seal(nil, nonce, plaintext, nil)

	// envelope: [salt][nonce][ciphertext+tag]
	envelope := make([]byte, 0, saltSize+len(nonce)+len(ciphertext))
	envelope = append(envelope, salt...)
	envelope = append(envelope, nonce...)
	envelope = append(envelope, ciphertext...)

	return envelope, nil
}

func Decrypt(envelope, passphrase []byte) ([]byte, error) {
	nonceSize := chacha20poly1305.NonceSizeX
	overhead := chacha20poly1305.Overhead
	minSize := saltSize + nonceSize + overhead

	if len(envelope) < minSize {
		return nil, errCiphertextTooShort
	}

	salt := envelope[:saltSize]
	nonce := envelope[saltSize : saltSize+nonceSize]
	ciphertext := envelope[saltSize+nonceSize:]

	key := DeriveKey(passphrase, salt)
	defer ZeroBytes(key)

	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, fmt.Errorf("create AEAD: %w", err)
	}

	plaintext, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errDecryptionFailed
	}

	return plaintext, nil
}

func isEncrypted(baseDir, name string) bool {
	marker := filepath.Join(SecretsDir(baseDir, name), encryptedMarker)
	_, err := os.Stat(marker)
	return err == nil
}

func writeEncryptedMarker(baseDir, name string) error {
	marker := filepath.Join(SecretsDir(baseDir, name), encryptedMarker)
	return os.WriteFile(marker, nil, 0o600)
}

func readSecret(path string, passphrase []byte) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // user-provided path
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(passphrase) == 0 {
		return data, nil
	}
	return Decrypt(data, passphrase)
}

func WriteSecret(path string, plaintext, passphrase []byte) error {
	var data []byte
	var err error

	if len(passphrase) > 0 {
		data, err = Encrypt(plaintext, passphrase)
		if err != nil {
			return fmt.Errorf("encrypt: %w", err)
		}
	} else {
		data = plaintext
	}

	var tb textbuf.Buffer
	tmpPath := tb.Str(path).Str(".tmp").String()
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup
		return fmt.Errorf("rename %s: %w", path, err)
	}
	return nil
}

func ZeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

const agentSocketName = "ze-appliance-agent.sock"

func agentSocketPath() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, agentSocketName)
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("ze-appliance-agent-%d.sock", os.Getuid()))
}

// ResolvePassphrase answers the appliance passphrase and its source: a running
// agent, then the environment variable, then prompt when it is not nil. An
// agent that runs and does not answer is an error, never a reason to use
// another source, because the operator would not know which one was used.
func ResolvePassphrase(prompt func() ([]byte, error)) ([]byte, string, error) {
	pass, err := requestPassphraseFromAgent()
	if err == nil {
		return pass, passphraseFromAgent, nil
	}
	if !errors.Is(err, errNoAgentRunning) {
		return nil, "", err
	}

	if envPass := env.Get(passphraseKey); envPass != "" {
		fmt.Fprintf(os.Stderr, "WARNING: passphrase from environment variable (not recommended for production)\n")
		return []byte(envPass), passphraseFromVariable, nil
	}

	if prompt == nil {
		return nil, "", errNoPassphrase
	}
	pass, err = prompt()
	if err != nil {
		return nil, "", fmt.Errorf("passphrase prompt: %w", err)
	}
	return pass, passphraseFromPrompt, nil
}

// resolveAppliancePassphrase answers the passphrase of an encrypted appliance
// after it opened one of the appliance's files. A command that writes a secret
// without reading one uses it, so a mistyped passphrase seals nothing.
//
// The refusal is a concrete type, so a caller MUST NOT assign it to an error
// variable: a nil one would compare unequal to nil there.
func resolveAppliancePassphrase(baseDir, name string) ([]byte, *opererr.Error) {
	passphrase, _, err := ResolvePassphrase(nil)
	if err == nil {
		err = checkAppliancePassphrase(baseDir, name, passphrase)
	}
	if err == nil {
		return passphrase, nil
	}
	ZeroBytes(passphrase)

	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return nil, refusal
	}
	return nil, opererr.Wrap(err, "cannot check the passphrase",
		"a file of the appliance is opened before one is written, so that a mistyped passphrase seals nothing. Nothing was changed. "+
			"Restore the file named here from an exported archive, then run this command again",
		kernelbuilder.HostDriver+" appliance import --help")
}

// checkAppliancePassphrase refuses a passphrase that does not open the update
// token, which every appliance has. An unencrypted appliance has no passphrase
// to compare with, so it accepts any.
func checkAppliancePassphrase(baseDir, name string, passphrase []byte) error {
	if !isEncrypted(baseDir, name) {
		return nil
	}
	token, err := readSecret(secretFilePath(baseDir, name, "update.token"), passphrase)
	if err != nil {
		return fmt.Errorf("check the passphrase of appliance %q: %w", name, err)
	}
	ZeroBytes(token)
	return nil
}

// requestPassphraseFromAgent answers errNoAgentRunning when nothing listens on
// the agent socket. Any other error means an agent may be running and gave no
// usable passphrase.
func requestPassphraseFromAgent() ([]byte, error) {
	sockPath := agentSocketPath()
	var d net.Dialer
	conn, err := d.Dial("unix", sockPath)
	if err != nil {
		// A refused connection is the socket file of an agent that was killed.
		if errors.Is(err, syscall.ECONNREFUSED) {
			return nil, errNoAgentRunning
		}
		if _, statErr := os.Lstat(sockPath); errors.Is(statErr, fs.ErrNotExist) {
			return nil, errNoAgentRunning
		}
		return nil, agentFailure(sockPath, err)
	}
	defer conn.Close() //nolint:errcheck // best-effort close

	if err := conn.SetReadDeadline(time.Now().Add(agentIOTimeout)); err != nil {
		return nil, agentFailure(sockPath, err)
	}
	answer, err := io.ReadAll(io.LimitReader(conn, agentAnswerMax))
	if err != nil {
		ZeroBytes(answer)
		return nil, agentFailure(sockPath, err)
	}
	passphrase, whole := bytes.CutSuffix(answer, []byte{agentAnswerEnd})
	if !whole {
		ZeroBytes(answer)
		return nil, agentFailure(sockPath, errAgentAnswerNotWhole)
	}
	if len(passphrase) == 0 {
		return nil, agentFailure(sockPath, errAgentAnswerNotWhole)
	}
	return passphrase, nil
}

func agentFailure(sockPath string, cause error) error {
	return opererr.Wrap(cause,
		"the passphrase agent did not hand over a passphrase",
		"the agent on "+sockPath+" is used before any other source, so this command stopped. Start the agent again in a second terminal",
		unlockCommand)
}
