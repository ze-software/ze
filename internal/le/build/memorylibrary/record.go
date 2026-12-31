// Design: docs/architecture/vpp-direct-start.md -- the library that answers a program's file calls from memory files
// Overview: memorylibrary.go -- the action that writes the record, and the one that reads it
package buildmemorylibrary

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/zig"
)

// record is memlib.json: what the committed libraries were compiled from, with
// which zig and which options. It lets a test that has no compiler find a
// library or a source that changed alone.
type record struct {
	Zig       string          `json:"zig"`
	Options   []string        `json:"options"`
	Sources   []recordedFile  `json:"sources"`
	Libraries []recordedBuild `json:"libraries"`
}

// recordedFile is one file of the source folder and its digest.
type recordedFile struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// recordedBuild is one committed library.
type recordedBuild struct {
	recordedFile
	Target string `json:"target"`
}

// describe answers the record of the sources in dir and of libraries, which
// holds the bytes of each target in the order of targets.
func describe(dir string, libraries [][]byte) (record, error) {
	described := record{Zig: zig.Version, Options: libraryOptions}
	for _, name := range []string{sourceName, scriptName} {
		content, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: a source of the checkout
		if err != nil {
			return record{}, fmt.Errorf("read the source of the library: %w", err)
		}
		described.Sources = append(described.Sources, recordedFile{File: name, SHA256: digest(content)})
	}
	for i, t := range targets {
		described.Libraries = append(described.Libraries, recordedBuild{
			File:   t.library(),
			SHA256: digest(libraries[i]),
			Target: t.triple,
		})
	}
	return described, nil
}

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return textbuf.StringHex(sum[:])
}

// encode answers the bytes of memlib.json.
func (r record) encode() ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(r); err != nil {
		return nil, fmt.Errorf("encode %s: %w", recordName, err)
	}
	return out.Bytes(), nil
}

// judgeRecord compares the committed record of dir with the committed files, and
// answers one line for each that differs. It needs no compiler.
func judgeRecord(dir string) ([]string, error) {
	content, err := os.ReadFile(filepath.Join(dir, recordName)) //nolint:gosec // G304: a file of the checkout
	if err != nil {
		return nil, fmt.Errorf("read the record of the library: %w", err)
	}
	var committed record
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&committed); err != nil {
		return nil, fmt.Errorf("read %s: %w", recordName, err)
	}
	libraries := make([][]byte, 0, len(targets))
	for _, t := range targets {
		library, err := os.ReadFile(filepath.Join(dir, t.library())) //nolint:gosec // G304: a file of the checkout
		if err != nil {
			return nil, fmt.Errorf("read a committed library: %w", err)
		}
		libraries = append(libraries, library)
	}
	current, err := describe(dir, libraries)
	if err != nil {
		return nil, err
	}

	var findings []string
	if committed.Zig != current.Zig {
		findings = append(findings, recordName+" names zig "+committed.Zig+", and this checkout pins "+current.Zig)
	}
	if !slices.Equal(committed.Options, current.Options) {
		findings = append(findings, recordName+" names other compiler options than this checkout uses")
	}
	for _, file := range current.Sources {
		if !slices.Contains(committed.Sources, file) {
			findings = append(findings, file.File+" changed after the libraries were built")
		}
	}
	for _, library := range current.Libraries {
		if !slices.Contains(committed.Libraries, library) {
			findings = append(findings, library.File+" is not the file that "+recordName+" describes")
		}
	}
	if len(committed.Sources) != len(current.Sources) {
		findings = append(findings, recordName+" describes another set of sources")
	}
	if len(committed.Libraries) != len(current.Libraries) {
		findings = append(findings, recordName+" describes another set of libraries")
	}
	return findings, nil
}
