// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- the secrets of a text that does not parse
// Related: mask.go -- MaskSecrets, for a text that parses, and SecretKeys
// Related: template_mask.go -- MaskTemplateSource, which hides a text it cannot read

package config

import (
	"regexp"
	"strings"

	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unreadWord matches what can be a keyword of a configuration text.
var unreadWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`)

// storedSecret matches a $9$ text and a password hash.
var storedSecret = regexp.MustCompile(`\$(?:9|1|5|6|7|y|2[abxy]?)\$[^\s";{}\]]+`)

// privateKeyBegin matches the first line of a private key in PEM form.
var privateKeyBegin = regexp.MustCompile(`-{5}BEGIN [A-Z ]*PRIVATE KEY`)

// unreadTail matches what can follow a value at the end of a line.
var unreadTail = regexp.MustCompile(`[\s;{}\]]*$`)

// privateKeyEnd starts the last line of a private key in PEM form.
const privateKeyEnd = "-----END "

// MaskUnreadText answers text, a configuration that no parser can read, as a
// display may print it for its repair. Each line stays on its own number.
//
// No tree says where a value ends, and the damage can be in the value itself: a
// password that holds a semicolon or a quote. So everything after a keyword that
// can name a secret is hidden up to the end of the line, and further when the
// value opens a quote or a bracket that the line does not close. That can hide a
// setting that is no secret. A keyword is a name of SecretKeys, or a word that
// redact.IsCredentialKeyword knows. Every other $9$ text, password hash and PEM
// private key is hidden too.
//
// Any other secret after a misspelled keyword looks like any other word, and is
// shown. The text is for display: the caller MUST NOT write it to a file.
func MaskUnreadText(text string, schema *Schema) string {
	secrets := SecretKeys(schema)
	var out textbuf.Buffer
	open := ""    // What ends a value that began on a line above, or empty.
	next := false // The value of the keyword that ended a line above comes next.
	for number, line := range strings.Split(text, "\n") {
		if number > 0 {
			out.Byte('\n')
		}
		if open != "" {
			out.Str(SecretDataPlaceholder)
			if closesValue(line, open) {
				open = ""
			}
			continue
		}
		start := 0
		if !next {
			start = secretValueStart(line, secrets)
		}
		if start < 0 {
			out.Str(storedSecret.ReplaceAllLiteralString(line, SecretDataPlaceholder))
			continue
		}
		value := strings.TrimLeft(line[start:], " \t\r")
		before := line[:len(line)-len(value)]
		out.Str(storedSecret.ReplaceAllLiteralString(before, SecretDataPlaceholder))
		if value == "" {
			next = true
			continue
		}
		next = false
		tail := unreadTail.FindString(value)
		if len(tail) < len(value) {
			out.Str(SecretDataPlaceholder)
		}
		out.Str(tail)
		open = opensValue(value)
	}
	return out.String()
}

// secretValueStart answers where the first secret of line begins, after its
// keyword or at a private key, or -1 when line has none.
func secretValueStart(line string, secrets map[string]bool) int {
	for _, at := range unreadWord.FindAllStringIndex(line, -1) {
		word := line[at[0]:at[1]]
		if secrets[word] {
			return at[1]
		}
		if redact.IsCredentialKeyword(word) {
			return at[1]
		}
	}
	if at := privateKeyBegin.FindStringIndex(line); at != nil {
		return at[0]
	}
	return -1
}

// opensValue answers what ends value on a later line, or empty when value ends on
// its own line.
func opensValue(value string) string {
	end := ""
	switch value[0] {
	case '"', '\'':
		end = value[:1]
	case '[':
		end = "]"
	case '-':
		if privateKeyBegin.MatchString(value) {
			end = privateKeyEnd
		}
	}
	if end == "" {
		return ""
	}
	if closesValue(value[1:], end) {
		return ""
	}
	return end
}

// closesValue reports whether line holds end with no backslash before it.
func closesValue(line, end string) bool {
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' {
			i++
			continue
		}
		if strings.HasPrefix(line[i:], end) {
			return true
		}
	}
	return false
}
