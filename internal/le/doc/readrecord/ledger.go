// Design: docs/contributing/running-commands.md -- per-agent document and standards read ledger
package readrecord

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/le/standards"
)

// docLedgerPrefix starts the filename of every per-agent document read ledger
// under tmp/session. It shares the .doc-read- prefix with WholeReadMarker but
// omits the escaped key segment, so the two never collide while
// lepath.MarkerOwnedBy still reaps both by their trailing fingerprint.
const docLedgerPrefix = ".doc-read-"

// worktreePrefixLen is the 64-lowercase-hex SHA-256 prefix produced by
// CheckoutKey for reads in a linked worktree or external checkout.
const worktreePrefixLen = sha256.Size * 2

// DocLedgerPath names the per-agent append-only ledger recording every tracked
// Markdown file and normative standards/ full-text file the context identified
// by fingerprint has read. It returns "" when sessionDir or fingerprint is
// empty.
func DocLedgerPath(sessionDir, fingerprint string) string {
	if sessionDir == "" {
		return ""
	}
	if fingerprint == "" {
		return ""
	}
	return filepath.Join(sessionDir, docLedgerPrefix+fingerprint)
}

// AppendDocRead appends checkoutKey as one newline-terminated line to the
// per-agent document read ledger at ledgerPath, creating its parent directory
// if absent. It rejects empty paths and keys that are not clean repo-relative
// Markdown or tracked normative standards/ full-text paths (including newlines,
// control bytes, backslashes, traversal, or malformed worktree prefixes).
func AppendDocRead(ledgerPath, checkoutKey string) error {
	if ledgerPath == "" {
		return errors.New("doc read ledger: empty ledger path")
	}
	if !validDocLedgerKey(checkoutKey) {
		return fmt.Errorf("doc read ledger: invalid doc path key %q", checkoutKey)
	}
	if err := os.MkdirAll(filepath.Dir(ledgerPath), 0o750); err != nil {
		return fmt.Errorf("doc read ledger: create dir: %w", err)
	}
	file, err := os.OpenFile(ledgerPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // per-agent ledger under tmp/session named by DocLedgerPath
	if err != nil {
		return fmt.Errorf("doc read ledger: open %s: %w", ledgerPath, err)
	}
	if _, err := file.WriteString(checkoutKey + "\n"); err != nil {
		file.Close() //nolint:errcheck,gosec // the write error is the one reported
		return fmt.Errorf("doc read ledger: write %s: %w", ledgerPath, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("doc read ledger: close %s: %w", ledgerPath, err)
	}
	return nil
}

// ReadDocLedger returns the set of recorded checkout keys in ledgerPath.
// An empty path or a missing ledger file records nothing and returns an empty
// map with a nil error; any other open or scan error is returned. Blank lines
// and corrupted or non-path lines are skipped so a partial line never blocks
// subsequent reads.
func ReadDocLedger(ledgerPath string) (map[string]bool, error) {
	if ledgerPath == "" {
		return map[string]bool{}, nil
	}
	file, err := os.Open(ledgerPath) //nolint:gosec // per-agent ledger under tmp/session named by DocLedgerPath
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read doc ledger %s: %w", ledgerPath, err)
	}
	defer file.Close() //nolint:errcheck // read-only

	read := make(map[string]bool)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if !validDocLedgerKey(line) {
			continue
		}
		read[line] = true
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read doc ledger %s: %w", ledgerPath, err)
	}
	return read, nil
}

// validDocLedgerKey reports whether key is a clean, slash-separated,
// checkout-relative (or CheckoutKey-prefixed) Markdown path or tracked
// normative standards/ full-text path with no traversal, control bytes,
// leading/trailing whitespace, or backslashes.
func validDocLedgerKey(key string) bool {
	rel := stripWorktreePrefix(key)
	return standards.ValidLedgerPath(rel)
}

// stripWorktreePrefix strips one optional leading <64-lowercase-hex>/ prefix
// produced by CheckoutKey so validDocLedgerKey validates the underlying
// checkout-relative path. Malformed prefixes (wrong length or uppercase hex)
// remain unstripped and are rejected by standards.ValidLedgerPath.
func stripWorktreePrefix(key string) string {
	if len(key) <= worktreePrefixLen {
		return key
	}
	if key[worktreePrefixLen] != '/' {
		return key
	}
	if !isLowerHex(key[:worktreePrefixLen]) {
		return key
	}
	return key[worktreePrefixLen+1:]
}

func isLowerHex(text string) bool {
	for index := range len(text) {
		ch := text[index]
		if ch >= '0' && ch <= '9' {
			continue
		}
		if ch >= 'a' && ch <= 'f' {
			continue
		}
		return false
	}
	return true
}
