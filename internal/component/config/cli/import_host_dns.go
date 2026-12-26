// Design: docs/architecture/resolve.md -- explicit one-shot host DNS import into local ze.conf
// Design: docs/architecture/config/syntax.md -- config import-host-dns command
// Overview: main.go -- dispatch and exit codes

package cli

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const hostResolvConfPath = "/etc/resolv.conf"

var importBroadcastIPv4 = netip.AddrFrom4([4]byte{255, 255, 255, 255})

func cmdImportHostDNS(args []string) int {
	return runImportHostDNS(hostResolvConfPath, args, os.Stdout, os.Stderr)
}

func runImportHostDNS(resolvPath string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("config import-host-dns", flag.ContinueOnError)
	fs.SetOutput(errOut)
	dryRun := fs.Bool("dry-run", false, "show what would change without writing")
	fs.Usage = func() {
		importHostDNSUsage(errOut)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}

	if fs.NArg() > 0 {
		var tb textbuf.Buffer
		tb.Str("error: unexpected arguments: ").Str(textbuf.Join(fs.Args(), " ")).Byte('\n')
		_, _ = io.WriteString(errOut, tb.String())
		importHostDNSUsage(errOut)
		return exitError
	}

	usable, warnings, readErr := readHostResolvConf(resolvPath)
	for _, w := range warnings {
		writeLine(errOut, "warning: ", w)
	}
	if readErr != nil {
		writeLine(errOut, "error: ", readErr.Error())
		return exitError
	}
	if len(usable) == 0 {
		refusal := opererr.New(
			"no usable non-loopback nameservers found in "+resolvPath,
			"Ze only imports non-loopback unicast IP addresses as system name-server entries",
			"ze config set ze.conf system name-server 192.0.2.53 source-address auto",
		)
		writeLine(errOut, "error: ", refusal.Error())
		return exitError
	}

	targetPath, isStored, store, targetErr := resolveImportHostDNSTarget()
	if targetErr != nil {
		writeLine(errOut, "error: ", targetErr.Error())
		return exitError
	}

	ed, openErr := openImportHostDNSEditor(targetPath, isStored, store)
	if openErr != nil {
		writeLine(errOut, "error: ", openErr.Error())
		return exitError
	}
	defer ed.Close() //nolint:errcheck // best-effort cleanup

	for _, ip := range usable {
		if setErr := applyConfigSet(ed, []string{"system", "name-server", ip, "source-address", "auto"}); setErr != nil {
			writeLine(errOut, "error: ", setErr.Error())
			return exitError
		}
	}

	if *dryRun {
		var tb textbuf.Buffer
		tb.Str("dry-run: would import ").Int(int64(len(usable))).Str(" DNS server(s) into ").
			Str(targetPath).Str(": ").Str(textbuf.Join(usable, ", ")).Byte('\n')
		_, _ = io.WriteString(out, tb.String())
		if diff := ed.Diff(); diff != "" {
			_, _ = io.WriteString(out, diff)
		}
		return exitOK
	}

	commitWarnings, saveErr := ed.Save()
	if saveErr != nil {
		writeLine(errOut, "error: save failed: ", saveErr.Error())
		return exitError
	}
	for _, w := range commitWarnings {
		writeLine(errOut, "warning: ", w)
	}
	var tb textbuf.Buffer
	tb.Str("imported ").Int(int64(len(usable))).Str(" DNS server(s) into ").
		Str(targetPath).Str(": ").Str(textbuf.Join(usable, ", ")).Byte('\n')
	_, _ = io.WriteString(out, tb.String())
	return exitOK
}

func writeLine(w io.Writer, prefix, msg string) {
	var tb textbuf.Buffer
	tb.Str(prefix).Str(msg).Byte('\n')
	_, _ = io.WriteString(w, tb.String())
}

func importHostDNSUsage(errOut io.Writer) {
	p := helpfmt.Page{
		Command:   "ze config import-host-dns",
		ShortHelp: "Import non-loopback DNS servers from /etc/resolv.conf into local ze.conf",
		Usage:     []string{"ze config import-host-dns [options]"},
		Sections: []helpfmt.HelpSection{
			{Title: helpSectionDescription, Entries: []helpfmt.HelpEntry{
				{Name: "", Desc: "Explicit one-shot helper that reads /etc/resolv.conf and writes each valid"},
				{Name: "", Desc: "non-loopback nameserver IP as system { name-server <ip> { source-address auto; } }"},
				{Name: "", Desc: "in the standard local ze.conf (located via --config-file, --config-dir, or default)."},
				{Name: "", Desc: "Loopback stub resolvers such as 127.0.0.53, 127.0.0.1, and ::1 are skipped with a warning."},
			}},
			{Title: helpSectionOptions, Entries: []helpfmt.HelpEntry{
				{Name: helpFlagDryRun, Desc: "Show planned config changes and warnings without writing"},
			}},
		},
		Examples: []string{
			"ze config import-host-dns --dry-run",
			"ze config import-host-dns",
			"ze --config-file /etc/ze/ze.conf config import-host-dns",
		},
	}
	p.WriteTo(errOut, slogutil.UseColor(errOut))
}

func readHostResolvConf(resolvPath string) (usable, warnings []string, err error) {
	data, err := os.ReadFile(resolvPath) //nolint:gosec // G304: explicit one-shot host resolv.conf path (allowlisted by arch/nameresolution)
	if err != nil {
		return nil, nil, opererr.Wrap(
			err,
			"cannot read "+resolvPath,
			"ze config import-host-dns imports nameserver entries from the host resolver file",
			"ze config set ze.conf system name-server 192.0.2.53 source-address auto",
		)
	}

	seen := make(map[string]bool)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := stripResolvComment(scanner.Text())
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] != "nameserver" {
			continue
		}
		rawAddr := fields[1]
		addr, parseErr := netip.ParseAddr(rawAddr)
		if parseErr != nil {
			var tb textbuf.Buffer
			tb.Str("skipping invalid nameserver ").Str(strconv.Quote(rawAddr)).Str(" from ").Str(resolvPath)
			warnings = append(warnings, tb.String())
			continue
		}
		if addr.Zone() != "" {
			var tb textbuf.Buffer
			tb.Str("skipping zone-scoped nameserver ").Str(rawAddr).Str(" from ").Str(resolvPath)
			warnings = append(warnings, tb.String())
			continue
		}
		addr = addr.Unmap()
		if addr.IsLoopback() {
			var tb textbuf.Buffer
			tb.Str("skipping loopback stub nameserver ").Str(addr.String()).Str(" from ").Str(resolvPath).
				Str(" (unreachable as a router resolver; configure a real upstream DNS server IP instead)")
			warnings = append(warnings, tb.String())
			continue
		}
		if isUnusableResolvAddr(addr) {
			var tb textbuf.Buffer
			tb.Str("skipping unusable nameserver ").Str(addr.String()).Str(" from ").Str(resolvPath)
			warnings = append(warnings, tb.String())
			continue
		}
		ip := addr.String()
		if seen[ip] {
			continue
		}
		seen[ip] = true
		usable = append(usable, ip)
	}
	if scanErr := scanner.Err(); scanErr != nil {
		return nil, warnings, fmt.Errorf("read %s: %w", resolvPath, scanErr)
	}
	return usable, warnings, nil
}

func stripResolvComment(line string) string {
	if idx := strings.IndexAny(line, "#;"); idx >= 0 {
		return line[:idx]
	}
	return line
}

func isUnusableResolvAddr(addr netip.Addr) bool {
	if addr.IsUnspecified() {
		return true
	}
	if addr.IsMulticast() {
		return true
	}
	return addr == importBroadcastIPv4
}

func resolveImportHostDNSTarget() (targetPath string, isStored bool, store storage.Storage, err error) {
	if explicit := strings.TrimSpace(paths.DefaultConfigFile()); explicit != "" {
		resolved, resErr := resolve.DefaultConfig(nil)
		if resErr != nil {
			return "", false, nil, resErr
		}
		if resolved == "" {
			return "", false, nil, opererr.New(
				"cannot resolve --config-file path",
				"the configured file path resolved to empty",
				"ze --config-file /etc/ze/ze.conf config import-host-dns",
			)
		}
		folder, openErr := resolve.StorageFor(resolved)
		if openErr == nil {
			stored, checkErr := fileNamesStoredConfig(folder, resolved)
			if checkErr == nil && stored {
				return resolved, true, folder, nil
			}
			_ = folder.Close()
		}
		return resolved, false, nil, nil
	}

	dir := resolve.StoreDir("")
	if dir == "" {
		return "", false, nil, opererr.New(
			"cannot locate local ze.conf",
			"no --config-file, ze.config.file, --config-dir, or ze.config.dir is set and no default config directory is known",
			"ze --config-file /etc/ze/ze.conf config import-host-dns",
		)
	}

	folder, openErr := storage.Open(dir)
	if openErr == nil {
		name, nameErr := resolve.DefaultConfig(folder)
		if nameErr == nil {
			stored, checkErr := fileNamesStoredConfig(folder, name)
			if checkErr == nil && stored {
				return name, true, folder, nil
			}
		}
		_ = folder.Close()
		return filepath.Join(dir, resolve.DefaultConfigName), false, nil, nil
	}
	if !errors.Is(openErr, storage.ErrNoStore) {
		return "", false, nil, openErr
	}
	return filepath.Join(dir, resolve.DefaultConfigName), false, nil, nil
}

func openImportHostDNSEditor(targetPath string, isStored bool, store storage.Storage) (*editor.Editor, error) {
	if isStored {
		return openStoredConfig(store, targetPath)
	}

	fileMode := os.FileMode(0o600)
	var existing []byte
	data, readErr := os.ReadFile(targetPath) //nolint:gosec // G304: operator-selected local ze.conf path
	if readErr != nil {
		if !errors.Is(readErr, os.ErrNotExist) {
			return nil, fmt.Errorf("read %s: %w", targetPath, readErr)
		}
	} else {
		existing = data
		if info, statErr := os.Stat(targetPath); statErr == nil {
			fileMode = info.Mode().Perm()
		}
	}

	ed, err := editor.NewEditorFromContent(existing, targetPath)
	if err != nil {
		return nil, err
	}
	ed.SetValidationContext(config.LocalFileValidationContext())
	ed.SetCommitWriter(writeConfigFileAtomically(targetPath, fileMode))
	return ed, nil
}

func writeConfigFileAtomically(targetPath string, mode os.FileMode) func(expected, content []byte) error {
	return func(_, content []byte) error {
		dir := filepath.Dir(targetPath)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create config directory %s: %w", dir, err)
		}
		tmp, err := os.CreateTemp(dir, ".ze.conf.import-*.tmp")
		if err != nil {
			return fmt.Errorf("create temporary config in %s: %w", dir, err)
		}
		tmpPath := tmp.Name()
		committed := false
		defer func() {
			if !committed {
				_ = os.Remove(tmpPath)
			}
		}()

		if err := tmp.Chmod(mode); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("chmod temporary config %s: %w", tmpPath, err)
		}
		if _, err := tmp.Write(content); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write temporary config %s: %w", tmpPath, err)
		}
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("sync temporary config %s: %w", tmpPath, err)
		}
		if err := tmp.Close(); err != nil {
			return fmt.Errorf("close temporary config %s: %w", tmpPath, err)
		}
		if err := os.Rename(tmpPath, targetPath); err != nil {
			return fmt.Errorf("publish %s: %w", targetPath, err)
		}
		committed = true
		parent, err := os.Open(dir) //nolint:gosec // G304: parent directory of operator-selected local ze.conf path for post-rename fsync
		if err != nil {
			return fmt.Errorf("open config directory %s: %w", dir, err)
		}
		if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
			return fmt.Errorf("sync config directory %s: %w", dir, err)
		}
		return nil
	}
}
