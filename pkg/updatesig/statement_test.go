package updatesig

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestStatementRefusesUnknownField checks strict JSON parsing and field
// validation for both binary and image update statements.
//
// VALIDATES: ParseBinaryStatement and ParseImageStatement accept valid
// statements and refuse unknown fields, trailing tokens, wrong format tags,
// malformed digests, missing fields, and oversized payloads.
// PREVENTS: silent acceptance of extra unvalidated fields, cross-kind statement
// confusion, or malformed digests bypassing verification.
func TestStatementRefusesUnknownField(t *testing.T) {
	t.Run("binary fixture parses", func(t *testing.T) {
		raw := readFixture(t, "binary-statement.json")
		stmt, err := ParseBinaryStatement(raw)
		if err != nil {
			t.Fatalf("ParseBinaryStatement(fixture) failed: %v", err)
		}
		if stmt.Format != FormatBinary {
			t.Errorf("Format = %q, want %q", stmt.Format, FormatBinary)
		}
		if stmt.Version != "26.12.02" {
			t.Errorf("Version = %q, want %q", stmt.Version, "26.12.02")
		}
		if stmt.Flavor != FlavorDistro {
			t.Errorf("Flavor = %q, want %q", stmt.Flavor, FlavorDistro)
		}
		if stmt.Size != 1048576 {
			t.Errorf("Size = %d, want 1048576", stmt.Size)
		}
		if stmt.MinimumVersion != "26.11.01" {
			t.Errorf("MinimumVersion = %q, want %q", stmt.MinimumVersion, "26.11.01")
		}
	})

	t.Run("image fixture parses", func(t *testing.T) {
		raw := readFixture(t, "image-statement.json")
		stmt, err := ParseImageStatement(raw)
		if err != nil {
			t.Fatalf("ParseImageStatement(fixture) failed: %v", err)
		}
		if stmt.Format != FormatImage {
			t.Errorf("Format = %q, want %q", stmt.Format, FormatImage)
		}
		if stmt.Appliance != "edge-01" {
			t.Errorf("Appliance = %q, want %q", stmt.Appliance, "edge-01")
		}
		if stmt.MBR.Size != 440 {
			t.Errorf("MBR.Size = %d, want 440", stmt.MBR.Size)
		}
		if stmt.SBOM.Name != "edge-01.spdx.json" {
			t.Errorf("SBOM.Name = %q, want %q", stmt.SBOM.Name, "edge-01.spdx.json")
		}
	})

	binaryBase := string(readFixture(t, "binary-statement.json"))
	imageBase := string(readFixture(t, "image-statement.json"))

	binaryReject := []struct {
		name string
		raw  []byte
	}{
		{
			name: "unknown field",
			raw:  []byte(strings.TrimSuffix(binaryBase, "}") + `,"extra":"nope"}`),
		},
		{
			name: "trailing JSON object",
			raw:  []byte(binaryBase + `{"format":"ze-update-statement-1"}`),
		},
		{
			name: "trailing garbage",
			raw:  []byte(binaryBase + " trailing"),
		},
		{
			name: "empty input",
			raw:  nil,
		},
		{
			name: "oversized input",
			raw:  bytes.Repeat([]byte(" "), MaxStatementBytes+1),
		},
		{
			name: "image format rejected as binary",
			raw:  []byte(imageBase),
		},
		{
			name: "uppercase sha256",
			raw:  []byte(strings.Replace(binaryBase, strings.Repeat("a", 64), strings.Repeat("A", 64), 1)),
		},
		{
			name: "short sha256",
			raw:  []byte(strings.Replace(binaryBase, strings.Repeat("a", 64), strings.Repeat("a", 63), 1)),
		},
		{
			name: "unsupported flavor",
			raw:  []byte(strings.Replace(binaryBase, `"flavor":"distro"`, `"flavor":"dev"`, 1)),
		},
		{
			name: "missing version",
			raw:  []byte(strings.Replace(binaryBase, `"version":"26.12.02",`, "", 1)),
		},
		{
			name: "missing issued",
			raw:  []byte(strings.Replace(binaryBase, `,"issued":"2026-12-02T00:00:00Z"`, "", 1)),
		},
	}

	for _, tc := range binaryReject {
		t.Run("binary/"+tc.name, func(t *testing.T) {
			_, err := ParseBinaryStatement(tc.raw)
			if !errors.Is(err, ErrInvalidStatement) {
				t.Fatalf("ParseBinaryStatement(%s) err = %v, want ErrInvalidStatement", tc.name, err)
			}
		})
	}

	imageReject := []struct {
		name string
		raw  []byte
	}{
		{
			name: "unknown field",
			raw:  []byte(strings.TrimSuffix(imageBase, "}") + `,"extra":1}`),
		},
		{
			name: "trailing JSON object",
			raw:  []byte(imageBase + `{}`),
		},
		{
			name: "binary format rejected as image",
			raw:  []byte(binaryBase),
		},
		{
			name: "missing appliance",
			raw:  []byte(strings.Replace(imageBase, `"appliance":"edge-01",`, "", 1)),
		},
		{
			name: "sbom path separator",
			raw:  []byte(strings.Replace(imageBase, `"name":"edge-01.spdx.json"`, `"name":"../edge-01.spdx.json"`, 1)),
		},
		{
			name: "uppercase root sha256",
			raw:  []byte(strings.Replace(imageBase, strings.Repeat("c", 64), strings.Repeat("C", 64), 1)),
		},
	}

	for _, tc := range imageReject {
		t.Run("image/"+tc.name, func(t *testing.T) {
			_, err := ParseImageStatement(tc.raw)
			if !errors.Is(err, ErrInvalidStatement) {
				t.Fatalf("ParseImageStatement(%s) err = %v, want ErrInvalidStatement", tc.name, err)
			}
		})
	}
}

// TestStatementSizeBounds verifies the exact numeric boundary conditions for
// binary payload size (1 to 500 MiB) and image part sizes.
//
// VALIDATES: BinaryStatement accepts size in [1, 524288000] and rejects 0,
// negative values, and 524288001; ImageStatement rejects non-positive part
// sizes and MBR sizes above 512 bytes.
// PREVENTS: zero-length payloads or unbounded download/buffer sizes passing
// statement validation.
func TestStatementSizeBounds(t *testing.T) {
	binaryBase := string(readFixture(t, "binary-statement.json"))

	binaryCases := []struct {
		name    string
		size    int64
		wantErr bool
	}{
		{name: "negative", size: -1, wantErr: true},
		{name: "zero", size: 0, wantErr: true},
		{name: "minimum valid", size: 1, wantErr: false},
		{name: "maximum valid 500 MiB", size: MaxBinarySize, wantErr: false},
		{name: "one byte over max", size: MaxBinarySize + 1, wantErr: true},
	}

	for _, tc := range binaryCases {
		t.Run("binary/"+tc.name, func(t *testing.T) {
			raw := []byte(strings.Replace(binaryBase, `"size":1048576`, `"size":`+strconv.FormatInt(tc.size, 10), 1))
			stmt, err := ParseBinaryStatement(raw)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidStatement) {
					t.Fatalf("size=%d err = %v, want ErrInvalidStatement", tc.size, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("size=%d unexpected err: %v", tc.size, err)
			}
			if stmt.Size != tc.size {
				t.Errorf("Size = %d, want %d", stmt.Size, tc.size)
			}
		})
	}

	imageBase := string(readFixture(t, "image-statement.json"))
	imageCases := []struct {
		name    string
		old     string
		replace string
		wantErr bool
	}{
		{name: "image size zero", old: `"size":2097152`, replace: `"size":0`, wantErr: true},
		{name: "root size zero", old: `"size":1048576`, replace: `"size":0`, wantErr: true},
		{name: "boot size zero", old: `"size":524288`, replace: `"size":0`, wantErr: true},
		{name: "mbr size zero", old: `"size":440`, replace: `"size":0`, wantErr: true},
		{name: "mbr size 512 valid", old: `"size":440`, replace: `"size":512`, wantErr: false},
		{name: "mbr size 513 invalid", old: `"size":440`, replace: `"size":513`, wantErr: true},
	}

	for _, tc := range imageCases {
		t.Run("image/"+tc.name, func(t *testing.T) {
			raw := []byte(strings.Replace(imageBase, tc.old, tc.replace, 1))
			_, err := ParseImageStatement(raw)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidStatement) {
					t.Fatalf("%s err = %v, want ErrInvalidStatement", tc.name, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s unexpected err: %v", tc.name, err)
			}
		})
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("testdata", "openssh", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return data
}
