// Design: third_party/unkernel/README.md -- the nightly site the publication steps write
// Related: nightly_publish_test.go -- the Ze and router lab publication steps

package site

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// nightlyLiveSite serves the files under live as the nightly site does,
// with only the CORS header Pages sends, and answers its base URL.
func nightlyLiveSite(t *testing.T, live string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		path := filepath.Join(live, filepath.FromSlash(strings.TrimPrefix(request.URL.Path, "/")))
		data, err := os.ReadFile(path) //nolint:gosec // the test's own fixture directory
		if err != nil {
			http.NotFound(writer, request)
			return
		}
		writer.Header().Set("Access-Control-Allow-Origin", "*")
		if _, err := writer.Write(data); err != nil {
			t.Errorf("serve %s: %v", request.URL.Path, err)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/"
}

// writeNightlyLiveProject writes a router-lab project into live: a build
// directory, build.json and index.html, and SHA256SUMS over them followed by
// extra, and answers every file it wrote.
func writeNightlyLiveProject(t *testing.T, live, extra string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{
		nightlyBuildDir + "/web.mjs":                  []byte("export const sdk = 1;\n"),
		nightlyBuildDir + "/web/worker.mjs":           []byte("export const worker = 1;\n"),
		nightlyBuildDir + "/" + nightlyLabImage:       bytes.Repeat([]byte{7}, 3000),
		nightlyBuildJSON:                              []byte(`{"project": "router-lab"}` + "\n"),
		nightlyIndexHTML:                              []byte("<!DOCTYPE html>\n"),
		nightlyBuildDir + "/SOURCE.md":                []byte("source\n"),
		nightlyBuildDir + "/LICENSE-BusyBox":          []byte("GPL-2.0\n"),
		nightlyBuildDir + "/web/web-cpu-entry.mjs":    []byte("// entry\n"),
		nightlyBuildDir + "/core/net-fetch.mjs":       []byte("export const net = 1;\n"),
		nightlyBuildDir + "/THIRD-PARTY.md":           []byte("third parties\n"),
		nightlyBuildDir + "/web/web-worker-entry.mjs": []byte("// entry\n"),
	}
	var names []string
	for name, data := range files {
		names = append(names, name)
		nightlyWrite(t, filepath.Join(live, "router-lab", filepath.FromSlash(name)), data)
	}
	slices.Sort(names)
	var sums strings.Builder
	for _, name := range names {
		sums.WriteString(nightlySum(files[name]))
		sums.WriteString("  ")
		sums.WriteString(name)
		sums.WriteString("\n")
	}
	sums.WriteString(extra)
	files[nightlyChecksums] = []byte(sums.String())
	nightlyWrite(t, filepath.Join(live, "router-lab", nightlyChecksums), files[nightlyChecksums])
	return files
}

// VALIDATES: AC-12, the carry-forward copies a project directory of the live
// nightly site into a new site directory unchanged: every file its
// SHA256SUMS lists, in its own build directory, and SHA256SUMS itself.
// PREVENTS: a run that did not rebuild a project dropping or changing its
// live files, since a Pages deployment replaces the whole site.
func TestNightlyCarryForwardCopiesTheLiveProject(t *testing.T) {
	live := t.TempDir()
	files := writeNightlyLiveProject(t, live, "")
	base := nightlyLiveSite(t, live)
	site := filepath.Join(t.TempDir(), "site")
	if output, err := nightlyRun(t, nil, "carry-forward", "router-lab", site, base); err != nil {
		t.Fatalf("carry-forward: %v\n%s", err, output)
	}
	root := filepath.Join(site, "router-lab")
	var want []string
	for name := range files {
		want = append(want, name)
	}
	slices.Sort(want)
	if got := nightlyFiles(t, root); !slices.Equal(got, want) {
		t.Fatalf("the carried project holds %v, want %v", got, want)
	}
	for name, data := range files {
		copied, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))) //nolint:gosec // test output
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(copied, data) {
			t.Errorf("the carried %s differs from the live file", name)
		}
	}
	if got := nightlyFiles(t, site); len(got) != len(want) {
		t.Errorf("the site holds %v, want only router-lab/", got)
	}
}

// VALIDATES: carry-forward retries a temporary HTTP failure on the checksum
// list or a listed file, and leaves no partial project if the request fails.
// PREVENTS: one HTTP 503 on web.mjs blocking publication of a new Ze build.
func TestNightlyCarryForwardHTTPRetries(t *testing.T) {
	const module = nightlyBuildDir + "/web.mjs"
	for _, test := range []struct {
		name     string
		file     string
		status   int
		failures int32
		wantGets int32
		refusal  string
	}{
		{"checksum list recovers", nightlyChecksums, http.StatusBadGateway, 1, 2, ""},
		{"module recovers", module, http.StatusServiceUnavailable, 1, 2, ""},
		{"still unavailable", module, http.StatusServiceUnavailable, 4, 4, "HTTP 503"},
		{"missing module", module, http.StatusNotFound, 1, 1, "HTTP 404"},
	} {
		t.Run(test.name, func(t *testing.T) {
			live := t.TempDir()
			files := writeNightlyLiveProject(t, live, "")
			healthy := http.FileServer(http.Dir(live))
			var gets atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/router-lab/"+test.file {
					if gets.Add(1) <= test.failures {
						w.WriteHeader(test.status)
						return
					}
				}
				healthy.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			site := t.TempDir()
			output, err := nightlyRun(t, nil, "carry-forward", "router-lab", site, server.URL)
			if got := gets.Load(); got != test.wantGets {
				t.Errorf("%s requested %d times, want %d", test.file, got, test.wantGets)
			}
			if test.refusal != "" {
				if err == nil {
					t.Fatal("carry-forward accepted the failed download")
				}
				if !strings.Contains(output, test.refusal) {
					t.Errorf("expected %q in refusal, got %s", test.refusal, output)
				}
				if got := nightlySiteEntries(t, site); len(got) > 1 {
					t.Errorf("carry-forward left a partial project: %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("carry-forward: %v\n%s", err, output)
			}
			copied, err := os.ReadFile(filepath.Join(site, "router-lab", test.file)) //nolint:gosec // test output
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(copied, files[test.file]) {
				t.Errorf("the carried %s differs from the live file", test.file)
			}
		})
	}
}

// VALIDATES: an interrupted HTTP 200 restarts the download, including the
// checksum list when the response ends exactly after a complete line.
// PREVENTS: publishing a subset of the live lab or hashing a partial file.
func TestNightlyCarryForwardInterruptedResponse(t *testing.T) {
	const module = nightlyBuildDir + "/web.mjs"
	for _, test := range []struct {
		name     string
		file     string
		failures int32
	}{
		{"short list", nightlyChecksums, 1},
		{"short file", module, 1},
		{"persistent short list", nightlyChecksums, 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			live := t.TempDir()
			files := writeNightlyLiveProject(t, live, "")
			healthy := http.FileServer(http.Dir(live))
			var gets atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/router-lab/"+test.file && gets.Add(1) <= test.failures {
					data := files[test.file]
					end := len(data) / 2
					if test.file == nightlyChecksums {
						end = bytes.IndexByte(data, '\n') + 1
					}
					w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					if _, err := w.Write(data[:end]); err != nil {
						t.Errorf("serve partial response: %v", err)
					}
					return
				}
				healthy.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			site := t.TempDir()
			output, err := nightlyRun(t, nil, "carry-forward", "router-lab", site, server.URL)
			if got := gets.Load(); got != min(test.failures+1, 4) {
				t.Errorf("requested %s %d times, expected retries after interruption", test.file, got)
			}
			if test.failures == 4 {
				if err == nil || !strings.Contains(output, "SHA256SUMS") || !strings.Contains(output, "incomplete") {
					t.Errorf("want an incomplete checksum list refusal, got %v: %s", err, output)
				}
				if entries, readErr := os.ReadDir(site); readErr != nil || len(entries) != 0 {
					t.Errorf("expected an empty site after refusal, got %v, %v", entries, readErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("carry-forward: %v\n%s", err, output)
			}
			for name, want := range files {
				data, err := os.ReadFile(filepath.Join(site, "router-lab", name)) //nolint:gosec // test output
				if err != nil || !bytes.Equal(data, want) {
					t.Errorf("%s missing or changed after retry: %v", name, err)
				}
			}
		})
	}
}

// VALIDATES: the carry-forward refuses a live file whose digest differs from
// the live SHA256SUMS, and a SHA256SUMS line naming a path outside the
// project, and leaves no project directory behind.
// PREVENTS: carrying a file changed in flight, or writing outside the new
// site's project directory.
func TestNightlyCarryForwardRefusesADigestMismatch(t *testing.T) {
	for _, test := range []struct {
		name   string
		extra  string
		phrase string
	}{
		{"changed file", strings.Repeat("e", 64) + "  extra.mjs\n", "has SHA-256"},
		{"path outside the project", strings.Repeat("e", 64) + "  ../ze/build.json\n", "names no file of the project"},
	} {
		t.Run(test.name, func(t *testing.T) {
			live := t.TempDir()
			writeNightlyLiveProject(t, live, test.extra)
			nightlyWrite(t, filepath.Join(live, "router-lab", "extra.mjs"), []byte("not the listed file\n"))
			base := nightlyLiveSite(t, live)
			site := filepath.Join(t.TempDir(), "site")
			output, err := nightlyRun(t, nil, "carry-forward", "router-lab", site, base)
			if err == nil {
				t.Fatalf("carry-forward accepted the live site:\n%s", output)
			}
			if !strings.Contains(output, test.phrase) {
				t.Errorf("the refusal lacks %q:\n%s", test.phrase, output)
			}
			if got := nightlySiteEntries(t, site); len(got) > 1 {
				t.Errorf("a refused carry-forward left %v in the site", got)
			}
		})
	}
}

type nightlyIndexEntry struct {
	Project   string `json:"project"`
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build-date"`
	Link      string `json:"link"`
}

// VALIDATES: AC-1, the site index lists every project directory of the site
// from its build.json, in index.json and index.html, and skips a staging
// directory a publication left hidden.
// PREVENTS: a root page that names a project the deployment does not hold, or
// misses one it does.
func TestNightlySiteIndex(t *testing.T) {
	site := t.TempDir()
	commit := strings.Repeat("1", 40)
	want := []nightlyIndexEntry{
		{"router-lab", nightlyIdentity, commit, "2026-12-16T02:00:00Z", "router-lab/"},
		{"ze", "nightly-26.51.30", commit, "2026-12-16T01:02:03Z", "ze/"},
	}
	for _, entry := range want {
		data, err := json.Marshal(map[string]any{"project": entry.Project, "version": entry.Version, "commit": entry.Commit,
			"build-date": entry.BuildDate, "files": []any{}})
		if err != nil {
			t.Fatal(err)
		}
		nightlyWrite(t, filepath.Join(site, entry.Project, nightlyBuildJSON), data)
	}
	nightlyWrite(t, filepath.Join(site, ".ze.staging", nightlyBuildJSON), []byte("{}"))
	if output, err := nightlyRun(t, nil, "index", site); err != nil {
		t.Fatalf("index: %v\n%s", err, output)
	}
	var index struct {
		Projects []nightlyIndexEntry `json:"projects"`
	}
	nightlyDecode(t, filepath.Join(site, "index.json"), &index)
	if !slices.Equal(index.Projects, want) {
		t.Errorf("index.json lists %+v, want %+v", index.Projects, want)
	}
	page, err := os.ReadFile(filepath.Join(site, nightlyIndexHTML)) //nolint:gosec // test output
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range want {
		for _, phrase := range []string{`href="` + entry.Link + `"`, entry.Version, entry.Commit, entry.BuildDate} {
			if !strings.Contains(string(page), phrase) {
				t.Errorf("index.html lacks %q", phrase)
			}
		}
	}
	if strings.Contains(string(page), ".ze.staging") {
		t.Errorf("index.html lists the hidden staging directory")
	}
}

// VALIDATES: the site index refuses a project directory whose build.json
// names another project.
// PREVENTS: a root page that links a directory under another project's name.
func TestNightlySiteIndexRefusesAForeignBuild(t *testing.T) {
	site := t.TempDir()
	nightlyWrite(t, filepath.Join(site, "ze", nightlyBuildJSON), []byte(
		`{"project": "router-lab", "version": "v", "commit": "c", "build-date": "d"}`))
	output, err := nightlyRun(t, nil, "index", site)
	if err == nil {
		t.Fatalf("index accepted a foreign build.json:\n%s", output)
	}
	if !strings.Contains(output, "does not name the project ze") {
		t.Errorf("the refusal lacks the project it expected:\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(site, "index.json")); !os.IsNotExist(err) {
		t.Errorf("a refused index wrote index.json: %v", err)
	}
}
