// Design: docs/architecture/pki/pki-store.md -- what a local CA leaves in logs, in displays and on disk
// Related: register_pki_local_ca_cases.go -- the registration of these steps
// Related: misc_fixture_managed_ca_trust.go -- the export endpoint pkiLegacyExport runs

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pkiInlineNotice    = "anyone who can read the configuration or its backup can recover the local CA signing key from its $9$ value"
	pkiInlineProjected = "The external plugin received the named CA without the local signing block"
	pkiInlineMask      = "/* SECRET-DATA */"
	pkiInlinePrivate   = "PRIVATE KEY"
)

// pkiInlineCheck implements `le test fixture plugin/pki-inline-check
// <daemon-stderr> <running-json> <issuer-directory>`.
func pkiInlineCheck(_ context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: plugin/pki-inline-check <daemon-stderr> <running-json> <issuer-directory>")
	}
	log, err := os.ReadFile(args[0])
	if err != nil {
		return fmt.Errorf("read the daemon's stderr: %w", err)
	}
	running, err := os.ReadFile(args[1])
	if err != nil {
		return fmt.Errorf("read the running configuration: %w", err)
	}
	key, err := readLocalCAPEM(args[2], localCAKeyFile, pkiInlinePrivate)
	if err != nil {
		return err
	}
	if err := judgePKIInline(string(log), string(running), key); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("The daemon logged one inline CA notice and kept its signing key private\n").StdOut()
}

// judgePKIInline refuses a daemon that warned other than once, sent the signing
// block to its external plugin, or let the signing key reach its log or the
// configuration it displays.
func judgePKIInline(log, running, key string) error {
	if notices := strings.Count(log, pkiInlineNotice); notices != 1 {
		return fmt.Errorf("expected one inline CA startup notice, saw %d", notices)
	}
	if !strings.Contains(log, pkiInlineProjected) {
		return errors.New("the external plugin did not confirm its projected PKI configuration")
	}
	if strings.Contains(log, "ZE-OBSERVER-FAIL") {
		return errors.New("the external observer reported a failure")
	}
	var config struct {
		PKI struct {
			LocalCA struct {
				Blob string `json:"blob"`
			} `json:"local-ca"`
		} `json:"pki"`
	}
	if err := json.Unmarshal([]byte(running), &config); err != nil {
		return fmt.Errorf("decode the running configuration: %w", err)
	}
	if config.PKI.LocalCA.Blob != pkiInlineMask {
		return errors.New("the running configuration did not mask the inline CA bundle")
	}
	lines := strings.Split(key, "\n")
	if len(lines) < 2 {
		return errors.New("the signing key holds no body line to look for")
	}
	if lines[1] == "" {
		return errors.New("the signing key's first body line is empty")
	}
	for _, surface := range []struct{ name, text string }{{"daemon stderr", log}, {"running config", running}} {
		if strings.Contains(surface.text, pkiInlinePrivate) {
			return fmt.Errorf("the inline signing key reached %s", surface.name)
		}
		if strings.Contains(surface.text, lines[1]) {
			return fmt.Errorf("the body of the inline signing key reached %s", surface.name)
		}
	}
	return nil
}

// pkiLegacyRefused implements `le test fixture plugin/pki-legacy-refused
// <path> [<path>...]`: it passes when the refused boot created none of the paths.
func pkiLegacyRefused(_ context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: plugin/pki-legacy-refused <path> [<path>...]")
	}
	for _, path := range args {
		_, err := os.Lstat(path)
		if err == nil {
			return fmt.Errorf("the refused boot created %s", path)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("look for %s: %w", path, err)
		}
	}
	var tb textbuf.Buffer
	return tb.Str("OK: the refused boot created nothing\n").StdOut()
}

// pkiLegacyExport implements `le test fixture plugin/pki-legacy-export <marker>
// <out>`, the external endpoint of the recovery test. A live start writes the
// marker, then exports the CA. A declaration query writes nothing: validating a
// configuration is not a start, and the test reads the marker as one.
func pkiLegacyExport(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/pki-legacy-export <marker> <out>")
	}
	if !sdk.QueryModeRequested() {
		if err := busWriteAtomicFile(args[0], ""); err != nil {
			return err
		}
	}
	return managedHubCAExportDriver(ctx, []string{"-out", args[1]})
}
