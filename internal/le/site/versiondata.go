// Design: website/AI.md -- published navigation data uses the same paths as the pages.
package site

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// publishVersionedData updates the staged copies. A review of a previous
// build keeps its recorded numbers and changes only the RFC report link.
func publishVersionedData(paths Paths) error {
	files := []string{navFile, "data/page-links.json", featuresFile, "data/" + audienceDataFile}
	if paths.producerReview {
		files = append(files, factsFile)
	}
	return publishDataLinks(paths.Output, files)
}

func publishDataLinks(output string, files []string) error {
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // Each file operation reports its own errors.
	if err := checkCopyParent(root, "data"); err != nil {
		return err
	}
	for _, file := range files {
		data, err := root.ReadFile(filepath.FromSlash(file))
		if errors.Is(err, fs.ErrNotExist) {
			// Only the producer that consumes a data file requires it.
			continue
		}
		if err != nil {
			return err
		}
		published, err := versionDataLinks(data)
		if err != nil {
			return fmt.Errorf("publish links in %s: %w", file, err)
		}
		if bytes.Equal(data, published) {
			continue
		}
		if err := writeAtomicFile(filepath.Join(output, filepath.FromSlash(file)), published, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// A navigation path can be an object key, a prefix, an exclusion or an href.
// Change whole path tokens only, preserving prose, field order and whitespace.
func versionDataLinks(data []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	offset := 0
	for {
		before := int(decoder.InputOffset())
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			out.Write(data[offset:])
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
		value, ok := token.(string)
		if !ok {
			continue
		}
		if !strings.Contains(value, "/") {
			continue
		}
		if strings.ContainsAny(value, " \t\r\n") {
			continue
		}
		published := versionPageURL(value, "/")
		if published == value {
			continue
		}
		encoded, err := json.Marshal(published)
		if err != nil {
			return nil, err
		}
		after := int(decoder.InputOffset())
		start := before + bytes.IndexByte(data[before:after], '"')
		out.Write(data[offset:start])
		out.Write(encoded)
		offset = after
	}
}
