// Design: docs/architecture/core-design.md -- telemetry for compilation outside job admission
// Related: registry.go -- appendDuration writes tmp/.ze-verify-duration.txt for admitted jobs

package job

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// UnadmittedDurationFile records compilation and lint work that intentionally
// runs outside job admission (post-edit lint, commit compile/lint, push lint,
// and ./le HEAD or --name builds), one tab-separated line per run:
//
//	<kind>\t<seconds>\t<utc-rfc3339>\t<detail>
//
// It sits beside DurationFile so load analyses can measure admitted and
// unadmitted compilation work together without altering job admission counts.
const UnadmittedDurationFile = "tmp/.ze-unadmitted-duration.txt"

// RecordUnadmitted appends one row to UnadmittedDurationFile under root.
// Logging is best-effort and never fails the caller.
func RecordUnadmitted(root, kind, detail string, took time.Duration) {
	if root == "" {
		return
	}
	if kind == "" {
		return
	}
	if took < 0 {
		took = 0
	}
	path := filepath.Join(root, filepath.FromSlash(UnadmittedDurationFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return
	}
	var tb textbuf.Buffer
	line := tb.Str(sanitizeDurationField(kind)).Byte('\t').
		Int(int64(took / time.Second)).Byte('\t').
		Str(time.Now().UTC().Format("2006-01-02T15:04:05Z")).Byte('\t').
		Str(sanitizeDurationField(detail)).Byte('\n').String()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // fixed telemetry path under checkout tmp/
	if err != nil {
		return
	}
	_, _ = file.WriteString(line)
	_ = file.Close()
}

func sanitizeDurationField(value string) string {
	replaced := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(value)
	return strings.TrimSpace(replaced)
}
