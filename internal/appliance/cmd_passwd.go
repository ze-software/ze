// Design: docs/architecture/appliance/builder.md -- password rotation

package appliance

import (
	"fmt"
	"os"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func init() {
	cmdPasswd = runPasswd
}

func runPasswd(args []string) int {
	if len(args) < 1 {
		textbuf.New().Str("usage: ").Str(kernelbuilder.HostDriver).Str(" appliance passwd <name>\n").StdErr() //nolint:errcheck // usage text
		return exitError
	}
	name := args[0]
	dir := getBaseDir()

	if _, err := os.Stat(ConfigPath(dir, name)); err != nil {
		fmt.Fprintf(os.Stderr, "error: appliance %q not found at %s\n", name, AppliancePath(dir, name))
		return exitError
	}

	var passphrase []byte
	if isEncrypted(dir, name) {
		opened, refusal := resolveAppliancePassphrase(dir, name)
		if refusal != nil {
			fmt.Fprintln(os.Stderr, refusal)
			return exitError
		}
		passphrase = opened
		defer ZeroBytes(passphrase)
	}

	password := readNewPassword()
	if password == "" {
		fmt.Fprintf(os.Stderr, "error: password is required\n")
		return exitError
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: hash password: %v\n", err)
		return exitError
	}

	if err := WriteSecret(secretFilePath(dir, name, "password.hash"), hashed, passphrase); err != nil {
		fmt.Fprintf(os.Stderr, "error: write password hash: %v\n", err)
		return exitError
	}

	fmt.Printf("password updated for appliance %q\n", name)
	return exitOK
}

func readNewPassword() string {
	if envPass := env.Get(sshPasswordKey); envPass != "" {
		fmt.Fprintf(os.Stderr, "WARNING: password from environment variable\n")
		return envPass
	}
	if !isTerminal(os.Stdin) {
		return ""
	}
	fmt.Fprint(os.Stderr, "New SSH password: ") //nolint:errcheck // prompt
	pass, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return ""
	}
	return string(pass)
}
