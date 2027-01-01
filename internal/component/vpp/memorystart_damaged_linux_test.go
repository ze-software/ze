// Design: docs/architecture/vpp-direct-start.md -- an altered VPP inside ze is refused before anything says that VPP started.
package vpp

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/programbundle"
)

const damagedTestPlugin = vppPluginDir + "/acl_plugin.so"

// elfTestHeader is the header of a program that needs no library. The load reads
// it to find libraries, and nothing here runs it.
func elfTestHeader(t *testing.T) []byte {
	t.Helper()
	header := elf.Header64{
		Ident:   [elf.EI_NIDENT]byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)},
		Type:    uint16(elf.ET_DYN),
		Machine: uint16(elf.EM_X86_64),
		Version: uint32(elf.EV_CURRENT),
	}
	var out bytes.Buffer
	if err := binary.Write(&out, binary.LittleEndian, header); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// embedLoadableBundle makes this process a ze that carries a VPP which the real
// load accepts. It has a loader, as the real VPP does, so the plugin goes into
// memory. With altered, the archive holds the plugin with one byte changed, and
// both copies of the manifest still describe the plugin of before.
func embedLoadableBundle(t *testing.T, altered bool) {
	t.Helper()
	pin := PinnedBundleIdentity()
	manifest := programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion, Name: componentVPP, Version: pin.Version,
		SourceCommit: pin.SourceCommit, PatchDigest: pin.PatchDigest, Arch: "amd64", Platform: "default",
		Entry: "bin/vpp", Loader: "lib/ld-linux.so", LoaderArgv0: "--argv0", LibDir: "lib", PluginDir: vppPluginDir,
	}
	type packedFile struct {
		name string
		body []byte
	}
	files := []packedFile{
		{"bin/vpp", elfTestHeader(t)},
		{"lib/ld-linux.so", elfTestHeader(t)},
		{damagedTestPlugin, []byte("acl-plugin-bytes")},
	}
	for _, file := range files {
		sum := sha256.Sum256(file.body)
		manifest.Files = append(manifest.Files, programbundle.ManifestFile{
			Path: file.name, Type: programbundle.EntryTypeFile, Mode: 0o755,
			Size: int64(len(file.body)), SHA256: hex.EncodeToString(sum[:]),
		})
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if altered {
		plugin := files[len(files)-1].body
		plugin[len(plugin)-1] ^= 1
	}

	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for _, file := range append(files, packedFile{programbundle.ManifestFileName, manifestJSON}) {
		header := &tar.Header{Name: file.name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(file.body))}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(file.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	for name, content := range map[string][]byte{programbundle.ManifestFileName: manifestJSON, bundleArchiveFileName: archive.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setupTestEmbedDir(t, dir)
}

var errTestKeepsProcess = errors.New("the test keeps its process")

// keptProcess is a VPP that the real load put into memory. Become alone is
// replaced, because the real one ends the test.
type keptProcess struct {
	memoryProgram
	started *[][]string
}

func (p keptProcess) Become(_ []string, args ...string) error {
	*p.started = append(*p.started, args)
	return errTestKeepsProcess
}

// VALIDATES: AC-5: with the real load into memory, an archive that differs from its
// manifest in one byte of a plugin is refused as a damaged ze. The refusal names the
// file, no start-record and no start-modules is written, and VPP is never started.
// The same bundle unaltered is loaded, recorded and started.
// PREVENTS: a start command that records or starts a VPP before the load checked it,
// and a check that a stand-in for the load would hide.
func TestAlteredArchiveStartsNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		altered bool
	}{
		{"one byte altered", true},
		{"unaltered", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embedLoadableBundle(t, tc.altered)
			var started [][]string
			loads := 0
			realLoad := loadMemoryFn
			loadMemoryFn = func(request programbundle.MemoryRequest) (memoryProgram, error) {
				loads++
				// Only a ze built with VPP holds the interception library.
				request.Library = elfTestHeader(t)
				program, err := realLoad(request)
				if err != nil {
					return nil, err
				}
				return keptProcess{memoryProgram: program, started: &started}, nil
			}
			t.Cleanup(func() { loadMemoryFn = realLoad })

			files := vppStartFiles{dir: t.TempDir()}
			conf := writeTestStartupConf(t, "/ze-memory/lib/vpp_plugins", "acl_plugin.so")
			var stdout, stderr bytes.Buffer
			code := runVPPCommand([]string{"bundle", "exec", "--config", conf, "--start-record", files.path(vppStartRecordFile)}, &stdout, &stderr)
			if code != 1 {
				t.Errorf("exit %d, want 1: %s", code, stderr.String())
			}
			if loads != 1 {
				t.Fatalf("the load ran %d times, want once: %s", loads, stderr.String())
			}
			refusal, err := files.readRefusal()
			if err != nil {
				t.Fatalf("start-refusal: %v", err)
			}

			if tc.altered {
				if refusal.Code != "doctor-vpp-bundle-damaged" || !strings.Contains(refusal.Why, damagedTestPlugin) {
					t.Errorf("start-refusal holds %+v, want doctor-vpp-bundle-damaged that names %s", refusal, damagedTestPlugin)
				}
				if !strings.Contains(stderr.String(), damagedTestPlugin) {
					t.Errorf("the command does not name %s: %s", damagedTestPlugin, stderr.String())
				}
				if len(started) != 0 {
					t.Errorf("an altered VPP was started with %q", started)
				}
				for _, name := range []string{vppStartRecordFile, vppStartModulesFile} {
					if _, err := os.Stat(files.path(name)); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("%s was written: %v", name, err)
					}
				}
				return
			}

			if len(started) != 1 || !slices.Equal(started[0], []string{"-c", conf}) {
				t.Errorf("VPP was started with %q, want once with -c %s: %s", started, conf, stderr.String())
			}
			if !strings.Contains(refusal.Why, errTestKeepsProcess.Error()) {
				t.Errorf("start-refusal holds %+v, want only the start that the test refused", refusal)
			}
			for _, name := range []string{vppStartRecordFile, vppStartModulesFile} {
				if _, err := os.Stat(files.path(name)); err != nil {
					t.Errorf("%s was not written: %v", name, err)
				}
			}
		})
	}
}
