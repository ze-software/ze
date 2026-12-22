// Design: docs/architecture/cli/plugin-modes.md — ze install local: config directory scaffold

package local

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var prefixChoices = []struct {
	path string
	desc string
}{
	{defaultPrefix, "recommended"},
	{distributionPrefix, "system"},
	{"/opt/ze", "self-contained"},
}

// cmdInstall prepares the configuration directory for a local installation.
// Release binaries and the launcher are placed by extracting a release tarball
// or via `ze install release <tarball>` (Q-1 (a), AC-52), so a prefix that
// holds no launcher or no version is refused before anything changes.
func cmdInstall(args []string) int {
	fs := flag.NewFlagSet("install local", flag.ContinueOnError)

	prefix := fs.String("prefix", "", "Installation prefix (e.g. /usr/local)")
	dryRun := fs.Bool("dry-run", false, "Print what would be done without making changes")

	fs.Usage = func() { installUsage() }

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}

	if *prefix != "" && strings.ContainsAny(*prefix, " \t\n") {
		fmt.Fprintf(os.Stderr, "error: --prefix must not contain whitespace\n")
		return exitError
	}

	selectedPrefix := *prefix
	if selectedPrefix == "" {
		p, err := promptPrefix(os.Stdin, os.Stderr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return exitError
		}
		selectedPrefix = p
	}

	binPath := installlayout.LauncherPath(selectedPrefix)

	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot find own binary: %v\n", err)
		return exitError
	}

	resolved, err := filepath.EvalSymlinks(self)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: resolving binary path: %v\n", err)
		return exitError
	}

	configDir := paths.ConfigDirFromBinary(binPath)

	if *dryRun {
		return dryRunInstall(selectedPrefix, binPath, configDir)
	}
	if err := packageOwnership(binPath, resolved); err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err, "Local installation cannot modify this prefix", "Resolve package ownership before changing the selected installation.", "ze help install"))
		return exitError
	}
	if err := requirePlacedZe(selectedPrefix); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitError
	}

	if configDir != "" {
		_, statErr := os.Stat(configDir)
		switch {
		case statErr == nil:
			var skipMsg textbuf.Buffer
			skipMsg.Str("config directory ").Str(configDir).Str(" already exists, skipping\n")
			_, _ = os.Stdout.WriteString(skipMsg.String())
		case os.IsNotExist(statErr):
			if mkErr := os.MkdirAll(configDir, 0o700); mkErr != nil {
				_, _ = fmt.Fprintln(os.Stderr, opererr.Wrap(
					mkErr,
					"cannot create config directory "+configDir,
					"Ze needs a writable config directory for this installation prefix",
					"sudo ze install local --prefix "+selectedPrefix,
				))
				return exitError
			}
			var createdMsg textbuf.Buffer
			createdMsg.Str("created ").Str(configDir).Byte('\n')
			_, _ = os.Stdout.WriteString(createdMsg.String())
		default:
			_, _ = fmt.Fprintln(os.Stderr, opererr.Wrap(
				statErr,
				"cannot inspect config directory "+configDir,
				"Ze must confirm whether the config directory already exists before initializing it",
				"ze doctor",
			))
			return exitError
		}
	}

	var doneMsg textbuf.Buffer
	doneMsg.Str("\nconfig directory ready for ").Str(binPath).Str(".\n").
		Str("next: run 'ze init' to bootstrap the database, then 'sudo ze install systemd' for service management.\n")
	_, _ = os.Stdout.WriteString(doneMsg.String())
	return exitOK
}

func promptPrefix(r io.Reader, w io.Writer) (string, error) {
	var b textbuf.Buffer
	b.Str("Select installation prefix:\n")
	for i, c := range prefixChoices {
		b.Str("  ").Int(int64(i + 1)).Str(") ").Str(c.path).Str("  (").Str(c.desc).Str(")\n")
	}
	b.Str("Choice [1]: ")
	fmt.Fprint(w, b.String()) //nolint:errcheck // terminal prompt

	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", err
		}
		return "", errors.New("no input")
	}

	text := strings.TrimSpace(scanner.Text())
	if text == "" {
		return prefixChoices[0].path, nil
	}

	n, err := strconv.Atoi(text)
	if err != nil {
		return "", errors.New("invalid choice: " + text)
	}
	if n < 1 {
		return "", errors.New("invalid choice: " + text)
	}
	if n > len(prefixChoices) {
		return "", errors.New("invalid choice: " + text)
	}
	return prefixChoices[n-1].path, nil
}

func dryRunInstall(prefix, binPath, configDir string) int {
	var msg textbuf.Buffer
	msg.Str("launcher path: ").Str(binPath).Str(" (placed by release tarball)\n")
	_, _ = os.Stdout.WriteString(msg.String())
	if configDir != "" {
		_, statErr := os.Stat(configDir)
		switch {
		case statErr == nil:
			var skipMsg textbuf.Buffer
			skipMsg.Str("would skip ").Str(configDir).Str(" (already exists)\n")
			_, _ = os.Stdout.WriteString(skipMsg.String())
		case os.IsNotExist(statErr):
			var createMsg textbuf.Buffer
			createMsg.Str("would create ").Str(configDir).Byte('\n')
			_, _ = os.Stdout.WriteString(createMsg.String())
		default:
			_, _ = fmt.Fprintln(os.Stderr, opererr.Wrap(
				statErr,
				"cannot inspect config directory "+configDir,
				"dry-run checks whether the config directory already exists",
				"ze doctor",
			))
			return exitError
		}
	}
	_, _ = os.Stdout.WriteString(placementNote(prefix))
	return exitOK
}

func installUsage() {
	p := helpfmt.Page{
		Command:   "ze install local",
		ShortHelp: "Create the config directory for a prefix that already holds Ze",
		Usage:     []string{"ze install local [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "--prefix <path>", Desc: "Installation prefix (default: interactive selection)"},
				{Name: flagDryRun, Desc: "Print what would be done without making changes"},
			}},
			{Title: "Installation paths", Entries: []helpfmt.HelpEntry{
				{Name: "/usr/local", Desc: "Launcher in /usr/local/bin/ze, versions in /usr/local/lib/ze, config in /etc/ze (recommended)"},
				{Name: "/opt/ze", Desc: "Launcher in /opt/ze/bin/ze, versions in /opt/ze/lib/ze, config in /opt/ze/etc/ze"},
			}},
		},
		Examples: []string{
			"ze install local                   Interactive prefix selection",
			"ze install local --prefix /usr/local",
			"ze install local --prefix /opt/ze",
			"ze install local --dry-run",
		},
	}
	p.WriteErr()
}
