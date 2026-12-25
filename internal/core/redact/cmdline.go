// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- Linux kernel command-line redaction
// Related: redact.go -- Placeholder, IsPasswordHash, PrivateKeyPEM, URL, isSecretConfigKey

package redact

import "strings"

var secretCmdlinePrefixes = [...]string{
	"luks.",
	"rd.luks.",
	"systemd.credential",
	"systemd.set_credential",
	"systemd.set-credential",
}

var secretCmdlineSuffixes = [...]string{
	"-token",
	"-passwd",
	"-psk",
	"-cryptkey",
	"-sshkey",
}

// KernelCmdline returns a copy of a Linux kernel command line (such as
// /proc/cmdline) with sensitive parameter values, password hashes, URL
// userinfo, and PEM private-key blocks replaced by Placeholder, plus a boolean
// reporting whether any token was redacted.
//
// Tokenization follows Linux kernel parameter quoting rules (double-quoted
// values may contain whitespace) without panicking on unterminated quotes,
// empty strings, or control characters. When nothing is redacted, raw is
// returned verbatim with redacted == false.
func KernelCmdline(raw string) (string, bool) {
	scrubbed := PrivateKeyPEM(raw)
	pemRedacted := scrubbed != raw

	var out strings.Builder
	written := 0
	tokenRedacted := false

	i := 0
	n := len(scrubbed)
	for i < n {
		for i < n && isCmdlineSpace(scrubbed[i]) {
			i++
		}
		if i >= n {
			break
		}
		start := i
		inQuote := false
		for i < n {
			c := scrubbed[i]
			if c == '"' {
				inQuote = !inQuote
				i++
				continue
			}
			if !inQuote && isCmdlineSpace(c) {
				break
			}
			i++
		}
		end := i
		tok := scrubbed[start:end]
		replaced, changed := redactCmdlineToken(tok)
		if !changed {
			continue
		}
		if !tokenRedacted {
			out.Grow(n)
			tokenRedacted = true
		}
		if start > written {
			out.WriteString(scrubbed[written:start])
		}
		out.WriteString(replaced)
		written = end
	}

	if !tokenRedacted {
		return scrubbed, pemRedacted
	}
	if written < n {
		out.WriteString(scrubbed[written:])
	}
	return out.String(), true
}

// redactCmdlineToken inspects one tokenized kernel parameter and returns its
// redacted form plus whether it changed. Whole-token hash and URL checks run
// before '=' splitting so SHA-crypt `rounds=` and URL query parameters cannot
// split a secret token apart.
func redactCmdlineToken(tok string) (string, bool) {
	unquoted := stripOuterQuotes(tok)
	if IsPasswordHash(unquoted) {
		return Placeholder, true
	}
	if hasURLScheme(unquoted) {
		if cleaned := URL(unquoted); cleaned != unquoted {
			return cleaned, true
		}
		return tok, false
	}

	rawKey, rawVal, hasEq := strings.Cut(tok, "=")
	if !hasEq {
		return tok, false
	}

	key := stripOuterQuotes(rawKey)
	if isKernelCmdlineSecretKey(key) {
		return key + "=" + Placeholder, true
	}

	val := rawVal
	if tok != "" && tok[0] == '"' && val != "" && val[len(val)-1] == '"' {
		val = val[:len(val)-1]
	}
	unquotedVal := stripOuterQuotes(val)

	if IsPasswordHash(unquotedVal) {
		return key + "=" + Placeholder, true
	}
	if hasURLScheme(unquotedVal) {
		if cleaned := URL(unquotedVal); cleaned != unquotedVal {
			return key + "=" + cleaned, true
		}
		return tok, false
	}

	// Inspect one nested assignment such as `systemd.setenv=API_TOKEN=secret`
	// or `systemd.setenv=URL=https://user:pass@host/path`.
	subKey, subVal, hasSubEq := strings.Cut(unquotedVal, "=")
	if !hasSubEq {
		return tok, false
	}
	cleanSubKey := stripOuterQuotes(subKey)
	if isKernelCmdlineSecretKey(cleanSubKey) {
		return key + "=" + cleanSubKey + "=" + Placeholder, true
	}
	unquotedSubVal := stripOuterQuotes(subVal)
	if IsPasswordHash(unquotedSubVal) {
		return key + "=" + cleanSubKey + "=" + Placeholder, true
	}
	if hasURLScheme(unquotedSubVal) {
		if cleaned := URL(unquotedSubVal); cleaned != unquotedSubVal {
			return key + "=" + cleanSubKey + "=" + cleaned, true
		}
	}
	return tok, false
}

// isKernelCmdlineSecretKey reports whether a Linux kernel command-line key
// names a credential or secret parameter. It extends isSecretConfigKey with
// Linux boot/initramfs/systemd credential parameter names while keeping bare
// "key" and non-sensitive boot parameters untouched.
func isKernelCmdlineSecretKey(key string) bool {
	if isSecretConfigKey(key) {
		return true
	}
	lower := strings.ToLower(key)
	for _, prefix := range secretCmdlinePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	norm := normalizeCmdlineKey(lower)
	if isSecretConfigKey(norm) {
		return true
	}
	switch norm {
	case "passwd", "cryptkey", "sshkey":
		return true
	}
	if strings.HasPrefix(norm, "plaintext-") {
		return true
	}
	return hasSecretCmdlineSuffix(norm)
}

func hasSecretCmdlineSuffix(norm string) bool {
	for _, suffix := range secretCmdlineSuffixes {
		if strings.HasSuffix(norm, suffix) {
			return true
		}
	}
	return false
}

// normalizeCmdlineKey maps '_' and '.' separators in a lowercased kernel
// parameter name to '-' so dotted and underscored spellings match the shared
// hyphenated suffixes in isSecretConfigKey.
func normalizeCmdlineKey(lower string) string {
	if !strings.ContainsAny(lower, "_.") {
		return lower
	}
	var b strings.Builder
	b.Grow(len(lower))
	for i := range len(lower) {
		c := lower[i]
		switch c {
		case '_', '.':
			b.WriteByte('-')
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// stripOuterQuotes removes matching double quotes around s, or a single
// leading double quote when an input token has an unterminated quote.
func stripOuterQuotes(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	if len(s) >= 1 && s[0] == '"' {
		return s[1:]
	}
	return s
}

// hasURLScheme reports whether s starts with an RFC 3986 scheme followed by
// "://". Scoping URL parsing to explicit authority URLs prevents feeding
// non-URL kernel parameters (such as "ip=192.0.2.1::...") to URL, whose
// fail-closed parse fallback would over-redact them.
func hasURLScheme(s string) bool {
	scheme, _, ok := strings.Cut(s, "://")
	if !ok {
		return false
	}
	if scheme == "" {
		return false
	}
	for i := range len(scheme) {
		c := scheme[i]
		if i == 0 {
			if !isASCIIAlpha(c) {
				return false
			}
			continue
		}
		if !isSchemeChar(c) {
			return false
		}
	}
	return true
}

func isASCIIAlpha(c byte) bool {
	if c >= 'a' && c <= 'z' {
		return true
	}
	return c >= 'A' && c <= 'Z'
}

func isSchemeChar(c byte) bool {
	if isASCIIAlpha(c) {
		return true
	}
	if c >= '0' && c <= '9' {
		return true
	}
	switch c {
	case '+', '-', '.':
		return true
	default:
		return false
	}
}

func isCmdlineSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0:
		return true
	default:
		return false
	}
}
