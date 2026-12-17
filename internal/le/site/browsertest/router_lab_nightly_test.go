// Design: website/AI.md -- the start card reads the lab build and Ze from the nightly site
// Related: router_lab_test.go -- the start, the consoles and the SDK's worker starts

package browsertest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/ze-software/ze/internal/le/site"
)

// nightlyOrigin is a second origin answering as GitHub Pages answers the
// nightly site: only access-control-allow-origin: *, no COOP, COEP or CORP
// header. Safe for concurrent use.
type nightlyOrigin struct {
	server   *httptest.Server
	mu       sync.Mutex
	files    map[string]string
	requests map[string]int
}

func newNightlyOrigin(t *testing.T) *nightlyOrigin {
	t.Helper()
	origin := &nightlyOrigin{files: map[string]string{}, requests: map[string]int{}}
	origin.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin.mu.Lock()
		body, found := origin.files[r.URL.Path]
		origin.requests[r.URL.Path]++
		origin.mu.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if !found {
			http.NotFound(w, r)
			return
		}
		switch filepath.Ext(r.URL.Path) {
		case ".mjs":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		case ".json":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(origin.server.Close)
	return origin
}

// base is the nightly base URL the page is pointed at.
func (o *nightlyOrigin) base() string {
	return o.server.URL + "/"
}

func (o *nightlyOrigin) set(path, body string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.files[path] = body
}

func (o *nightlyOrigin) remove(path string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.files, path)
}

// requested answers a copy of every path requested so far and its count.
func (o *nightlyOrigin) requested() map[string]int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return maps.Clone(o.requests)
}

// requestedSince answers each path requested since before, a requested
// snapshot, with the number of new requests for it.
func (o *nightlyOrigin) requestedSince(before map[string]int) map[string]int {
	since := map[string]int{}
	for path, count := range o.requested() {
		if count > before[path] {
			since[path] = count - before[path]
		}
	}
	return since
}

func (o *nightlyOrigin) count(path string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.requests[path]
}

// nightlyLab describes one fixture lab build the way nightly.py's
// publish_router_lab writes router-lab/build.json.
type nightlyLab struct {
	identity, imageSHA256                  string
	kernel, filesystem, baseArchive, sdkKB int64
}

func (lab nightlyLab) directory() string {
	return lab.identity[:12]
}

func (lab nightlyLab) descriptor(t *testing.T) string {
	t.Helper()
	directory := lab.directory()
	data, err := json.Marshal(map[string]any{
		"project":         "router-lab",
		"version":         lab.identity,
		"build-directory": directory,
		"image": map[string]any{
			"path":               directory + "/unkernel-base.wasm",
			"sha256":             lab.imageSHA256,
			"image-bytes":        lab.kernel + lab.filesystem,
			"kernel-bytes":       lab.kernel,
			"filesystem-bytes":   lab.filesystem,
			"base-archive-bytes": lab.baseArchive,
		},
		"sdk": map[string]any{"bytes": lab.sdkKB * 1000, "entry": directory + "/web.mjs", "modules": []string{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// nightlyZe describes one fixture Ze build the way nightly.py's publish_ze
// writes ze/build.json.
type nightlyZe struct {
	labArchive, configsArchive, binary, configs int64
}

// The version and build date of the fixture Ze build, in the form publish_ze
// copies from the preview manifest.
const (
	nightlyZeVersion   = "preview-03dd880d5a1d-3f641ae780c0"
	nightlyZeBuildDate = "2026-12-16T20:34:02Z"
)

func (ze nightlyZe) descriptor(t *testing.T) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"project":    "ze",
		"version":    nightlyZeVersion,
		"build-date": nightlyZeBuildDate,
		"files": []map[string]any{
			{"name": "ze-linux-amd64.tar.gz", "bytes": 41_000_000},
			{"name": "ze-linux-arm64-lab.tar.gz", "bytes": ze.labArchive},
			{"name": "ze-lab-configs.tar.gz", "bytes": ze.configsArchive},
		},
		"ze-binary-bytes":  ze.binary,
		"lab-config-bytes": ze.configs,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

var nightlyBaseAttribute = regexp.MustCompile(`data-nightly-base="[^"]*"`)

// pointHomepageAtNightly rewrites the rendered homepage's nightly base, which
// the site build renders from its one declaration, to the test's origin. The
// host name the guest asks for stays the declared one.
func pointHomepageAtNightly(t *testing.T, paths site.Paths, base string) {
	t.Helper()
	page := filepath.Join(paths.Output, "index.html")
	content, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if found := len(nightlyBaseAttribute.FindAll(content, -1)); found != 1 {
		t.Fatalf("the homepage renders the nightly base %d times, want once on the start button", found)
	}
	content = nightlyBaseAttribute.ReplaceAll(content, []byte(`data-nightly-base="`+base+`"`))
	if err := os.WriteFile(page, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// readHomepage answers the rendered homepage.
func readHomepage(t *testing.T, paths site.Paths) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(paths.Output, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// stageTerminalAssets copies the real terminal assets into the artifact and
// answers their total size, the build-time half of the browser assets row.
func stageTerminalAssets(t *testing.T, paths site.Paths) int64 {
	t.Helper()
	var total int64
	for _, name := range []string{"xterm.mjs", "addon-fit.mjs", "xterm.css"} {
		asset := filepath.Join("assets", "vendor", "xterm", name)
		copyBrowserInput(t, filepath.Join(paths.Source, asset), filepath.Join(paths.Output, asset))
		info, err := os.Stat(filepath.Join(paths.Output, asset))
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	return total
}

// hundredthsMB and formatMB are the test's own statement of the ruling's
// rounding: megabytes to two decimal places, rounded up, so a file that holds
// a byte never reads 0.00 MB.
func hundredthsMB(bytes int64) int64 {
	return (bytes + 9999) / 10000
}

func formatMB(hundredths int64) string {
	return fmt.Sprintf("%d.%02d MB", hundredths/100, hundredths%100)
}

// startCard is what the page shows before Start lab.
type startCard struct {
	Summary  string            `json:"summary"`
	Rows     map[string]string `json:"rows"`
	Keys     []string          `json:"keys"`
	Bar      string            `json:"bar"`
	Segments []string          `json:"segments"`
	Disabled bool              `json:"disabled"`
	Resume   bool              `json:"resumeHidden"`
	Ze       string            `json:"ze"`
	ZeLink   string            `json:"zeLink"`
}

const readStartCard = `(() => {
    const sizes = document.querySelector('.router-lab-sizes');
    const ze = document.querySelector('#router-lab-ze');
    return {
        ze: ze ? ze.textContent : '',
        zeLink: ze && ze.querySelector('a') ? ze.querySelector('a').href : '',
        summary: document.querySelector('#router-lab-download').textContent,
        rows: Object.fromEntries(Array.from(sizes.querySelectorAll('[data-router-lab-size]'), cell => [cell.dataset.routerLabSize, cell.textContent])),
        keys: Array.from(sizes.querySelectorAll('dt.router-lab-size-key'), key => key.className.replace('router-lab-size-key ', '') + '=' + key.nextElementSibling.dataset.routerLabSize),
        bar: sizes.querySelector('.router-lab-download-bar').style.gridTemplateColumns,
        segments: Array.from(sizes.querySelectorAll('.router-lab-download-bar span'), span => span.className),
        disabled: document.querySelector('#router-lab-start').disabled,
        resumeHidden: document.querySelector('#router-lab-resume').hidden
    };
})()`

// VALIDATES: AC-7, the page-load half of the start card ruling. Served from a
// second origin with only access-control-allow-origin: *, router-lab/build.json
// gives the kernel and compressed filesystem rows under the VM image subtotal
// and the SDK size added to the build's terminal bytes in the browser assets
// row; ze/build.json gives the Ze lab archive (the stripped arm64 archive the
// guest downloads) and lab configs archive rows.
// Every row, the unpacked Ze, base tools and configs sizes beside the bar
// included, is in MB to two decimals rounded up, so the 765-byte configs
// archive reads 0.01 MB and no row reads 0.00 MB. The VM image subtotal, the
// subtotal of what the browser downloads before Linux boots, the subtotal of
// what the guest downloads after, and the total are the sums of the displayed
// amounts, and the bar's segments follow the legend in proportion to them.
// The Ze line names ze/build.json's version and build date and links the
// nightly's ze/ page. An unreadable descriptor, or a Ze descriptor without a
// version, leaves no number, no total and no version: the card names the
// address, says the size is unavailable, and Start lab stays disabled.
// PREVENTS: a total that disagrees with its rows, a row missing from the bar,
// a non-zero size shown as zero, a lab running a Ze the page does not name,
// and a zero or partial total when the nightly site does not answer.
func TestRouterLabDownloadSizeFromNightly(t *testing.T) {
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	terminal := stageTerminalAssets(t, paths)
	renderBrowserProducer(t, paths, "home")
	nightly := newNightlyOrigin(t)
	pointHomepageAtNightly(t, paths, nightly.base())
	lab := nightlyLab{
		identity:    "4b1d0c3e5f6a7b8c9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e",
		imageSHA256: "88007bcdefa0123488007bcdefa0123488007bcdefa0123488007bcdefa01234",
		kernel:      1_105_100, filesystem: 2_505_100, baseArchive: 1_985_388, sdkKB: 400,
	}
	// The configs archive is the 765 bytes the real one weighs: rounded half
	// up it would read 0.00 MB.
	ze := nightlyZe{labArchive: 38_765_432, configsArchive: 765, binary: 114_163_872, configs: 2_646}
	nightly.set("/router-lab/build.json", lab.descriptor(t))
	nightly.set("/ze/build.json", ze.descriptor(t))
	page := httptest.NewServer(http.FileServer(http.Dir(paths.Output)))
	t.Cleanup(page.Close)
	ctx := newRFCBrowser(t)

	load := func(settled string) startCard {
		t.Helper()
		if _, err := chromedp.Run(ctx, chromedp.Navigate(page.URL)); err != nil {
			t.Fatal(err)
		}
		if _, err := chromedp.Run(ctx, chromedp.Poll[bool](settled, chromedp.WithPollingTimeout(30*time.Second))); err != nil {
			t.Fatalf("the start card never settled (%s): %v", settled, err)
		}
		card, err := chromedp.Run(ctx, chromedp.Evaluate[startCard](readStartCard))
		if err != nil {
			t.Fatal(err)
		}
		return card
	}

	card := load(`!document.querySelector('#router-lab-start').disabled`)
	kernel, filesystem := hundredthsMB(lab.kernel), hundredthsMB(lab.filesystem)
	browser := hundredthsMB(lab.sdkKB*1000 + terminal)
	zeArchive, configsArchive := hundredthsMB(ze.labArchive), hundredthsMB(ze.configsArchive)
	want := map[string]string{
		"kernel": "1.11 MB", "filesystem": "2.51 MB", "image": formatMB(kernel + filesystem),
		"browser": formatMB(browser), "ze-archive": "38.77 MB", "configs-archive": "0.01 MB",
		"before-boot": formatMB(kernel + filesystem + browser), "after-boot": formatMB(zeArchive + configsArchive),
		"total":     formatMB(kernel + filesystem + browser + zeArchive + configsArchive),
		"ze-binary": "114.17 MB", "base": "1.99 MB", "configs": "0.01 MB",
	}
	if want["image"] != "3.62 MB" || want["after-boot"] != "38.78 MB" {
		t.Fatalf("the fixture's subtotals are %s and %s, want the displayed 1.11 + 2.51 = 3.62 MB and 38.77 + 0.01 = 38.78 MB",
			want["image"], want["after-boot"])
	}
	for part, text := range want {
		if card.Rows[part] != text {
			t.Errorf("start card row %s reads %q, want %q", part, card.Rows[part], text)
		}
	}
	if len(card.Rows) != len(want) {
		t.Errorf("start card has rows %v, want exactly %v", card.Rows, want)
	}
	// Every row the card fills holds at least one byte, so none reads zero.
	for part, text := range card.Rows {
		if text == "0.00 MB" {
			t.Errorf("start card row %s reads 0.00 MB for a file that holds bytes", part)
		}
	}
	total := "About " + want["total"] + " to download"
	if card.Summary != total {
		t.Errorf("start card summary is %q, want the sum of the displayed rows, %q", card.Summary, total)
	}
	zeLine := "Runs Ze " + nightlyZeVersion + ", the nightly build of 2026-12-16 20:34 UTC."
	if card.Ze != zeLine || card.ZeLink != nightly.base()+"ze/" {
		t.Errorf("the Ze line reads %q linking %q, want %q linking %q", card.Ze, card.ZeLink, zeLine, nightly.base()+"ze/")
	}
	wantKeys := []string{"router-lab-size-kernel=kernel", "router-lab-size-filesystem=filesystem", "router-lab-size-browser=browser",
		"router-lab-size-ze=ze-archive", "router-lab-size-configs=configs-archive"}
	wantSegments := []string{"router-lab-size-kernel", "router-lab-size-filesystem", "router-lab-size-browser",
		"router-lab-size-ze", "router-lab-size-configs"}
	if strings.Join(card.Keys, " ") != strings.Join(wantKeys, " ") || strings.Join(card.Segments, " ") != strings.Join(wantSegments, " ") {
		t.Errorf("the legend %v and the bar %v do not name the five download components in order", card.Keys, card.Segments)
	}
	// The segments are the displayed amounts, the ones the total adds.
	bar := fmt.Sprintf("%dfr %dfr %dfr %dfr %dfr", kernel, filesystem, browser, zeArchive, configsArchive)
	if card.Bar != bar {
		t.Errorf("the stacked bar's segments are %q, want %q", card.Bar, bar)
	}
	if nightly.count("/router-lab/build.json") != 1 || nightly.count("/ze/build.json") != 1 {
		t.Errorf("page load read router-lab/build.json %d times and ze/build.json %d times, want once each",
			nightly.count("/router-lab/build.json"), nightly.count("/ze/build.json"))
	}

	nightly.remove("/ze/build.json")
	card = load(`document.querySelector('#router-lab-download').textContent.includes('unavailable')`)
	address := nightly.base() + "ze/build.json"
	if !strings.Contains(card.Summary, address) || !strings.Contains(card.Summary, "The lab cannot start") {
		t.Errorf("the unavailable message %q does not name %s and say the lab cannot start", card.Summary, address)
	}
	if strings.Contains(card.Summary, "MB") || card.Bar != "" || !card.Disabled || !card.Resume {
		t.Errorf("an unreadable descriptor left a figure, a sized bar, an enabled Start lab or a Resume: %+v", card)
	}
	if card.Ze != "The Ze version is unavailable." {
		t.Errorf("the Ze line reads %q with ze/build.json unreadable, want that the version is unavailable", card.Ze)
	}
	for part, text := range card.Rows {
		if text != "Unavailable" {
			t.Errorf("start card row %s reads %q with ze/build.json unreadable, want Unavailable", part, text)
		}
	}

	// A Ze descriptor that names no version is refused, never shown as a
	// blank version.
	var unnamed map[string]any
	if err := json.Unmarshal([]byte(ze.descriptor(t)), &unnamed); err != nil {
		t.Fatal(err)
	}
	delete(unnamed, "version")
	data, err := json.Marshal(unnamed)
	if err != nil {
		t.Fatal(err)
	}
	nightly.set("/ze/build.json", string(data))
	card = load(`document.querySelector('#router-lab-download').textContent.includes('unavailable')`)
	if !strings.Contains(card.Summary, address+" names no Ze version or build date") || !card.Disabled {
		t.Errorf("a ze/build.json without a version was not refused by its address: %+v", card)
	}

	nightly.set("/ze/build.json", ze.descriptor(t))
	nightly.set("/router-lab/build.json", `{"version":"not a lab build"}`)
	card = load(`document.querySelector('#router-lab-download').textContent.includes('unavailable')`)
	if !strings.Contains(card.Summary, nightly.base()+"router-lab/build.json") || !card.Disabled {
		t.Errorf("a malformed router-lab/build.json was not refused by its address: %+v", card)
	}
}

// pausableSDK is a fixture SDK whose kernel reports both routers ready, opens
// consoles that wait, and saves a snapshot when the page pauses it. Its
// createKernel records the snapshot a resume restores.
const pausableSDK = `const bytes = text => new TextEncoder().encode(text);
export function encodeSnapshot(snapshot) { return bytes(JSON.stringify(snapshot)); }
export async function gzipBlob(parts) { return new Blob(parts); }
export async function gunzipIfNeeded(data) { return new Uint8Array(data); }
export function decodeSnapshot(data) { return JSON.parse(new TextDecoder().decode(data)); }
export async function createKernel(options) {
    window.labRestored = options.restore;
    return {
        memoryMiB: options.memoryMiB,
        exited: new Promise(() => {}),
        async stop() {},
        async snapshot(request) { await request.commit({saved: "fixture"}, new AbortController().signal); },
        async spawn(file, args, spawnOptions) {
            if (spawnOptions.pty === false) {
                return {
                    stdin: new WritableStream(),
                    stdout: new ReadableStream({start(stream) { stream.enqueue(bytes("Ze version: fixture\nZe1 is ready.\nZe2 is ready.\n")); stream.close(); }}),
                    stderr: new ReadableStream({start(stream) { stream.close(); }}),
                    ended: Promise.resolve({type: "exit", code: 0}),
                    async close() {}
                };
            }
            return {output: new ReadableStream({start(stream) { stream.enqueue(bytes("> ")); }}), ended: new Promise(() => {}), resize() {}, async write() {}, async close() {}};
        }
    };
}`

// VALIDATES: Wiring Test row 2 and AC-9. A lab paused against a lab build
// served from a second origin is saved under that build's identity, its
// image's SHA-256, the CPU count and the memory. When router-lab/build.json
// names a new lab build identity with the same image SHA-256, the page does
// not offer Resume; when it names the original build again, it does, and
// Resume restores the saved VM.
// PREVENTS: resuming a VM with an SDK other than the one that saved it, which
// an image digest alone cannot tell: an SDK-only rebuild leaves the image the
// same byte for byte.
func TestRouterLabResumeFollowsTheLabBuild(t *testing.T) {
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	stageTerminalAssets(t, paths)
	renderBrowserProducer(t, paths, "home")
	nightly := newNightlyOrigin(t)
	pointHomepageAtNightly(t, paths, nightly.base())
	saved := nightlyLab{
		identity:    "5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d",
		imageSHA256: "c0ffee00c0ffee00c0ffee00c0ffee00c0ffee00c0ffee00c0ffee00c0ffee00",
		kernel:      500_000, filesystem: 1_000_000, baseArchive: 320_000, sdkKB: 100,
	}
	rebuilt := saved
	rebuilt.identity = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	ze := nightlyZe{labArchive: 150_000, configsArchive: 1_200, binary: 2_700_000, configs: 2_400}
	nightly.set("/ze/build.json", ze.descriptor(t))
	for _, lab := range []nightlyLab{saved, rebuilt} {
		nightly.set("/router-lab/"+lab.directory()+"/web.mjs", pausableSDK)
	}
	page := httptest.NewServer(http.FileServer(http.Dir(paths.Output)))
	t.Cleanup(page.Close)
	ctx := newRFCBrowser(t)
	resumeHidden := func(lab nightlyLab) bool {
		t.Helper()
		nightly.set("/router-lab/build.json", lab.descriptor(t))
		if _, err := chromedp.Run(ctx, chromedp.Navigate(page.URL)); err != nil {
			t.Fatal(err)
		}
		// Start lab is enabled only once the page has decided Resume.
		if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`!document.querySelector('#router-lab-start').disabled`)); err != nil {
			t.Fatal(err)
		}
		hidden, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.querySelector('#router-lab-resume').hidden`))
		if err != nil {
			t.Fatal(err)
		}
		return hidden
	}

	if !resumeHidden(saved) {
		t.Fatal("a browser with no paused lab was offered Resume")
	}
	for _, step := range []struct{ click, settled string }{
		{"#router-lab-start", `!document.querySelector('#router-lab-pause').hidden`},
		{"#router-lab-pause", `document.querySelector('#router-lab-status').textContent === 'Lab paused.' && !document.querySelector('#router-lab-resume').hidden`},
	} {
		if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS(step.click))); err != nil {
			t.Fatal(err)
		}
		if _, err := chromedp.Run(ctx, chromedp.Poll[bool](step.settled)); err != nil {
			t.Fatalf("after %s: %v", step.click, err)
		}
	}
	if !resumeHidden(rebuilt) {
		t.Error("Resume was offered after a new lab build identity with the same image SHA-256")
	}
	if resumeHidden(saved) {
		t.Fatal("Resume was not offered for the lab build that saved the paused lab")
	}
	if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS("#router-lab-resume"))); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`window.labRestored?.saved === 'fixture'`)); err != nil {
		t.Fatalf("Resume did not restore the saved VM: %v", err)
	}
}
