// Design: docs/architecture/wire/nlri.md -- SR-Policy NLRI decode for `ze plugin bgp-nlri-srpolicy`
// RFC: standards/rfc/short/rfc9830.md -- SR-Policy NLRI wire format
// Related: decode.go -- decodeHexSection and sectionJSON, whose answer this command prints
// Related: register.go -- the CLIHandler that reaches RunCLIDecode

package srpolicy

import (
	"encoding/json"
	"io"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// RunCLIDecode answers `ze plugin bgp-nlri-srpolicy --nlri <hex>`: it decodes
// one SAFI 73 NLRI section, without Path Identifiers, and writes it to out as
// JSON or, with textOutput, as one line for each NLRI. It returns the exit
// code. A refusal goes to errOut and leaves out empty.
func RunCLIDecode(hexData, familyName string, textOutput bool, out, errOut io.Writer) int {
	var answer textbuf.Buffer
	entries, err := decodeHexSection(familyName, hexData, false)
	if err != nil {
		return writeCLI(errOut, answer.Str("error: ").Err(err).Byte('\n').String(), 1)
	}

	if textOutput {
		for _, entry := range entries {
			answer.Str(entry.policy.String()).Byte('\n')
		}
		return writeCLI(out, answer.String(), 0)
	}

	object, err := json.MarshalIndent(sectionJSON(entries, false), "", "  ")
	if err != nil {
		return writeCLI(errOut, answer.Str("error: cannot render the decoded NLRI as JSON: ").Err(err).Byte('\n').String(), 1)
	}
	return writeCLI(out, answer.Str(string(object)).Byte('\n').String(), 0)
}

// writeCLI writes text to w and answers code, or 1 when the write failed: a
// caller that reads a closed pipe got no answer.
func writeCLI(w io.Writer, text string, code int) int {
	if _, err := io.WriteString(w, text); err != nil {
		return 1
	}
	return code
}
