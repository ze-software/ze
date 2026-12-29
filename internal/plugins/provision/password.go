// Design: docs/architecture/provisioning/pxe-staging.md -- remote install password input

package provision

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/core/opererr"
)

const passwordBytesMax = 72 // bcrypt rejects longer passwords.

func passwordInputError(problem, why string) error {
	return opererr.New(problem, why, "Run ze install remote again with --ssh-password-stdin and enter one password when prompted.")
}

// hashPassword keeps clear input out of the options and the serving child.
func hashPassword(input io.Reader, prompt io.Writer) (string, error) {
	password, err := readPassword(input, prompt)
	if err != nil {
		return "", err
	}
	defer clear(password)
	hash, err := bcrypt.GenerateFromPassword(password, bcrypt.DefaultCost)
	if err != nil {
		return "", passwordInputError("could not hash the administrator password", "The installer cannot create the target login.")
	}
	return string(hash), nil
}

func readPassword(input io.Reader, prompt io.Writer) ([]byte, error) {
	password, err := readPasswordLine(input, prompt)
	if err != nil {
		clear(password)
		if errors.Is(err, bufio.ErrBufferFull) {
			return nil, passwordTooLong()
		}
		// Input errors are untrusted. Do not echo them or partial input.
		return nil, passwordInputError("could not read the administrator password", "The installer needs one complete line from standard input.")
	}
	if len(password) == 0 {
		return nil, passwordInputError("the administrator password is empty", "The target needs a nonempty password.")
	}
	if len(password) > passwordBytesMax {
		clear(password)
		return nil, passwordTooLong()
	}
	if bytes.IndexByte(password, 0) >= 0 {
		clear(password)
		return nil, passwordInputError("the administrator password contains a NUL byte", "The target login cannot accept this byte.")
	}
	return password, nil
}

func passwordTooLong() error {
	return passwordInputError("the administrator password exceeds 72 bytes", "bcrypt cannot hash a longer password.")
}

func readPasswordLine(input io.Reader, prompt io.Writer) ([]byte, error) {
	if file, ok := input.(*os.File); ok {
		fd := int(file.Fd())
		if term.IsTerminal(fd) {
			io.WriteString(prompt, "Target administrator password: ") //nolint:errcheck // terminal prompt
			password, err := term.ReadPassword(fd)
			io.WriteString(prompt, "\n") //nolint:errcheck // terminal newline
			return password, err
		}
	}

	// Leave room for CRLF. ReadSlice refuses a longer line without collecting
	// it, and returns as soon as the first newline arrives on an open pipe.
	line, err := bufio.NewReaderSize(input, passwordBytesMax+2).ReadSlice('\n')
	if errors.Is(err, io.EOF) {
		return line, nil
	}
	if err != nil {
		return line, err
	}
	line = bytes.TrimSuffix(line, []byte("\n"))
	return bytes.TrimSuffix(line, []byte("\r")), nil
}
