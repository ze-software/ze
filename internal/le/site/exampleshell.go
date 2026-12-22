// Design: docs/contributing/gh-pages.md -- validate configurations embedded in shell examples.
package site

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// siteExpandedExample reads a single unquoted here-document. Only the
// documented, quoted placeholders can change. Never evaluate shell code or
// read credentials, paths or variables from the machine running the check.
func siteExpandedExample(body, command string, placeholders ...string) (string, error) {
	if strings.Count(body, "<<") != 1 {
		return "", errors.New("expected one configuration here-document")
	}
	input, err := siteHereDocument(body, command)
	if err != nil {
		return "", err
	}
	remaining := input
	for _, name := range placeholders {
		quoted := `"` + name + `"`
		if strings.Count(input, quoted) != 1 {
			return "", fmt.Errorf("expected exactly one %s placeholder", quoted)
		}
		remaining = strings.Replace(remaining, quoted, "", 1)
	}
	// A trailing dollar before the closing quote is a literal regex anchor.
	remaining = strings.ReplaceAll(remaining, `$"`, `"`)
	if strings.ContainsAny(remaining, "$`\\") {
		return "", errors.New("unsupported shell expansion or escape in the configuration")
	}
	for _, name := range placeholders {
		switch name {
		case "$token":
			var token [32]byte
			if _, err := rand.Read(token[:]); err != nil {
				return "", fmt.Errorf("generate example MCP token: %w", err)
			}
			input = strings.Replace(input, name, hex.EncodeToString(token[:]), 1)
		case "$ALICE_KEY":
			key, err := siteEd25519PublicKey()
			if err != nil {
				return "", err
			}
			input = strings.Replace(input, name, key, 1)
		case "$ADMIN_HASH", "$NOC_HASH", "$OPERATOR_HASH":
			hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
			if err != nil {
				return "", fmt.Errorf("generate example password hash: %w", err)
			}
			input = strings.Replace(input, name, string(hash), 1)
		default:
			return "", fmt.Errorf("unknown configuration placeholder %q", name)
		}
	}
	return siteStandaloneExample(input)
}
