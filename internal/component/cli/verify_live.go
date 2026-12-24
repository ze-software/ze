// Design: docs/architecture/config/transaction-protocol.md -- live verify-only formatting helpers
// Related: model_commands_commit.go -- cmdCommitVerify renders live plugin verify warnings
// Related: ../web/editor_commit_window.go -- shared warning formatting for web commit verify

package cli

import (
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// FormatVerifyWarning renders a single structured VerifyWarning without
// dropping its code, severity, subject, message, or fix.
func FormatVerifyWarning(w rpc.VerifyWarning) string {
	var b textbuf.Buffer
	appendVerifyWarning(&b, w)
	return b.String()
}

// FormatVerifyWarnings renders structured VerifyWarning rows, one block per
// warning, suitable for SSH and web commit verify output.
func FormatVerifyWarnings(warnings []rpc.VerifyWarning) string {
	var b textbuf.Buffer
	for i, w := range warnings {
		if i > 0 {
			b.Byte('\n')
		}
		appendVerifyWarning(&b, w)
	}
	return b.String()
}

func appendVerifyWarning(b *textbuf.Buffer, w rpc.VerifyWarning) {
	severity := w.Severity
	if severity == "" {
		severity = rpc.VerifyWarningSeverityInfo
	}
	b.Byte('[').Str(severity).Str("] ")
	if w.Code != "" {
		b.Str(w.Code)
	}
	if w.Subject != "" {
		if w.Code != "" {
			b.Byte(' ')
		}
		b.Str(w.Subject)
	}
	if w.Code != "" || w.Subject != "" {
		b.Str(": ")
	}
	b.Str(w.Message)
	if w.Fix != "" {
		b.Str("\n  fix: ").Str(w.Fix)
	}
}
