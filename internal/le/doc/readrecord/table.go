// Design: docs/architecture/core-design.md -- the Markdown design tables read by native gates

package readrecord

import (
	"strings"
	"unicode/utf8"
)

// TableCell is a trimmed Markdown table cell and its byte offset in the source line.
type TableCell struct {
	Text  string
	Start int
}

// TableCells reads a design table row. Backslash-escaped pipes and pipes in
// inline code belong to their cell. A final delimiter does not add a cell.
func TableCells(line string) []TableCell {
	trimmed := strings.TrimSpace(line)
	text := strings.TrimPrefix(trimmed, "|")
	start := strings.Index(line, trimmed) + len(trimmed) - len(text)
	var cells []TableCell
	cellStart := 0
	inCode, escaped := false, false
	for pos, char := range text {
		if escaped {
			escaped = false
			continue
		}
		switch char {
		case '\\':
			escaped = true
		case '`':
			inCode = !inCode
		case '|':
			if !inCode {
				cells = append(cells, trimmedCell(text[cellStart:pos], start+cellStart))
				cellStart = pos + 1
			}
		}
	}
	if tail := trimmedCell(text[cellStart:], start+cellStart); tail.Text != "" {
		cells = append(cells, tail)
	}
	return cells
}

func trimmedCell(raw string, offset int) TableCell {
	text := strings.TrimSpace(raw)
	start := offset + strings.Index(raw, text)
	if !utf8.ValidString(text) {
		// The design reader represents each invalid source byte as a replacement rune.
		text = string([]rune(text))
	}
	return TableCell{Text: text, Start: start}
}
