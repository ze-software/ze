// Design: docs/architecture/cli/plugin-modes.md — ze uninstall local: remove config directory with --purge

package local

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// cmdUninstall removes the selected config directory when --purge is requested.
// Version directories and the launcher are removed by `ze uninstall version`
// and `ze uninstall all` through the launcher (Q-1 (a), AC-52).
func cmdUninstall(args []string) int {
	fs := flag.NewFlagSet("uninstall local", flag.ContinueOnError)

	prefix := fs.String("prefix", "", "Installation prefix to uninstall from")
	purge := fs.Bool("purge", false, "Also remove config directory and database")
	dryRun := fs.Bool("dry-run", false, "Print what would be done without making changes")
	yes := fs.Bool("yes", false, "Skip confirmation prompt")

	fs.Usage = func() { uninstallUsage() }

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}

	binPath, err := resolveBinPath(*prefix)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return exitError
	}

	configDir := paths.ConfigDirFromBinary(binPath)
	if configDir == "" && *prefix == "" {
		fmt.Fprintf(os.Stderr, "warning: %s is not in a standard system prefix, use --prefix to target a specific installation\n", binPath)
	}

	if *dryRun {
		return dryRunUninstall(binPath, configDir, *purge)
	}
	if err := packageOwnership(binPath); err != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(err, "Local removal cannot change this installation", "Resolve package ownership before removing the selected installation.", "ze help uninstall"))
		return exitError
	}
	if *purge {
		if err := packageStateOwnership(configDir); err != nil {
			fmt.Fprintln(os.Stderr, opererr.Wrap(err, "Local purge cannot remove this state", "Package-owned configuration and credentials must be removed by the package manager.", "ze help uninstall"))
			return exitError
		}
	}

	if !*yes {
		if !confirmUninstall(configDir, *purge) {
			fmt.Fprintf(os.Stderr, "aborted\n")
			return exitError
		}
	}

	if *purge && configDir != "" {
		if err := os.RemoveAll(configDir); err != nil {
			fmt.Fprintf(os.Stderr, "error: removing %s: %v\n", configDir, err)
			return exitError
		}
		fmt.Fprintf(os.Stderr, "removed %s\n", configDir)
	} else {
		_, _ = os.Stdout.WriteString("use 'ze uninstall version <release>' or 'ze uninstall all' to remove version directories and the launcher\n")
	}

	fmt.Fprintf(os.Stderr, "\nuninstall complete\n")
	return exitOK
}

func resolveBinPath(prefix string) (string, error) {
	if prefix != "" {
		return installlayout.LauncherPath(prefix), nil
	}

	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot find own binary: %w", err)
	}

	resolved, err := filepath.EvalSymlinks(self)
	if err != nil {
		return "", fmt.Errorf("resolving binary path: %w", err)
	}

	return resolved, nil
}

func confirmUninstall(configDir string, purge bool) bool {
	if purge && configDir != "" {
		fmt.Fprintf(os.Stderr, "will remove:\n")
		fmt.Fprintf(os.Stderr, "  %s (purge)\n", configDir)
	} else {
		_, _ = os.Stdout.WriteString("no local state will be removed without --purge\n")
	}
	fmt.Fprintf(os.Stderr, "continue? [y/N]: ")

	// A failed read is not consent. Scan returns false on EOF, on a read
	// error, and on an over-long line alike, and all three mean no uninstall.
	// A truncated answer is not "y" either.
	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		return false
	}
	answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
	if answer == "y" {
		return true
	}
	return answer == "yes"
}

func dryRunUninstall(binPath, configDir string, purge bool) int {
	var msg textbuf.Buffer
	msg.Str("launcher path: ").Str(binPath).Str(" (removed by 'ze uninstall all')\n")
	_, _ = os.Stdout.WriteString(msg.String())
	if purge && configDir != "" {
		var purgeMsg textbuf.Buffer
		purgeMsg.Str("would remove ").Str(configDir).Byte('\n')
		_, _ = os.Stdout.WriteString(purgeMsg.String())
	}
	return exitOK
}

func uninstallUsage() {
	p := helpfmt.Page{
		Command:   "ze uninstall local",
		ShortHelp: "Remove local config directory with --purge",
		Usage:     []string{"ze uninstall local [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "--prefix <path>", Desc: "Installation prefix (default: detect from running binary)"},
				{Name: flagPurge, Desc: "Remove config directory and database"},
				{Name: flagDryRun, Desc: "Print what would be done without making changes"},
				{Name: flagYes, Desc: "Skip confirmation prompt"},
			}},
		},
		Examples: []string{
			"ze uninstall local --purge         Remove config and database",
			"ze uninstall local --prefix /opt/ze --purge",
			"ze uninstall local --dry-run",
		},
	}
	p.WriteErr()
}
