//go:build routerlab

// Design: docs/architecture/third_party/unkernel.md -- the launcher, booted in Chrome from a local nightly site
// Related: router_lab_launcher_test.go -- the end-to-end tests these helpers serve
// Related: router_lab_nightly_test.go -- pointHomepageAtNightly, which points the rendered homepage at a site

package browsertest

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// The bounds of a real lab boot under emulation. The page gives the launcher's
// job seven minutes (router-lab.js, startRouters); the startup bound adds the
// image load and the boot. The browser bound covers the longest test, which
// boots twice and saves a snapshot in between.
const (
	labBrowserTimeout = 45 * time.Minute
	labStartupTimeout = 15 * time.Minute
	consoleTimeout    = 3 * time.Minute
	bgpTimeout        = 15 * time.Minute
	pollInterval      = time.Second
)

// labInput is one input a real lab boot reads and a unit run lacks: a
// directory named by an environment variable, a file that shows the directory
// is that input, and the command that makes it. A relative path is read from
// the repository root. The routerlab build tag selects these tests, so a run
// that sets the tag and leaves an input out fails and names that command.
type labInput struct {
	variable, marker, make string
}

var (
	labBuildInput = labInput{
		variable: "ZE_ROUTER_LAB_BUILD",
		marker:   "dist/unkernel-base.json",
		make: "bash third_party/unkernel/build-image.sh tmp/browser-router-lab, run in the toolchain container " +
			"(third_party/unkernel/README.md, \"Install the build toolchain\")",
	}
	previewInput = labInput{
		variable: "ZE_ROUTER_LAB_PREVIEW",
		marker:   "manifest.json",
		make:     "./le build preview run output /absolute/path/to/new-preview",
	}
)

func (input labInput) directory(t *testing.T, repository string) string {
	t.Helper()
	directory := os.Getenv(input.variable)
	if directory == "" {
		t.Fatalf("%s is not set, so this test, which boots a real lab build in Chrome, has no input. "+
			"Make it with %s, then run the test again with %s set to that directory.",
			input.variable, input.make, input.variable)
	}
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(repository, directory)
	}
	if _, err := os.Stat(filepath.Join(directory, filepath.FromSlash(input.marker))); err != nil {
		t.Fatalf("%s names %s, which holds no %s (%v), so it is not the input this test reads. "+
			"Make it with %s, then run the test again with %s set to that directory.",
			input.variable, directory, input.marker, err, input.make, input.variable)
	}
	return directory
}

// launcherSite is what the guest launcher declares about the nightly site,
// read from ze-lab.sh, which declares it once.
type launcherSite struct {
	host, directory                     string
	checksums, zeArchive, configArchive string
}

var launcherDeclaration = regexp.MustCompile(`(?m)^(nightly_host|nightly_directory|checksums|ze_archive|config_archive)=(\S+)$`)

func readLauncherSite(t *testing.T, repository string) launcherSite {
	t.Helper()
	script := filepath.Join(repository, "third_party", "unkernel", "ze-lab.sh")
	content, err := os.ReadFile(script)
	if err != nil {
		t.Fatalf("read the guest launcher: %v", err)
	}
	declared := map[string]string{}
	for _, match := range launcherDeclaration.FindAllStringSubmatch(string(content), -1) {
		if _, twice := declared[match[1]]; twice {
			t.Fatalf("%s declares %s twice", script, match[1])
		}
		declared[match[1]] = match[2]
	}
	for _, name := range []string{"nightly_host", "nightly_directory", "checksums", "ze_archive", "config_archive"} {
		if _, found := declared[name]; !found {
			t.Fatalf("%s has no %s=<value> line", script, name)
		}
	}
	return launcherSite{
		host: declared["nightly_host"], directory: declared["nightly_directory"],
		checksums: declared["checksums"], zeArchive: declared["ze_archive"], configArchive: declared["config_archive"],
	}
}

// url is the address the guest downloads name from.
func (launcher launcherSite) url(name string) string {
	return "http://" + launcher.host + "/" + launcher.directory + "/" + name
}

// path is name's path on the nightly site.
func (launcher launcherSite) path(name string) string {
	return "/" + launcher.directory + "/" + name
}

// downloads names the files the launcher downloads, in its order.
func (launcher launcherSite) downloads() []string {
	return []string{launcher.checksums, launcher.zeArchive, launcher.configArchive}
}

// assembleNightlySite writes a nightly site with nightly.py as the nightly
// workflow does: Ze from the preview bundle, then the lab build. publish-ze
// strips the lab's Ze with the host's real llvm-strip, found as the nightly
// finds it (LLVM_CONFIG, or the llvm-config on PATH), so it runs with the
// test's own environment. The toolchain versions publish-router-lab records
// come from stubs: the lab is built in a container this test does not run in,
// and the page never reads them.
func assembleNightlySite(t *testing.T, repository string) string {
	t.Helper()
	build := labBuildInput.directory(t, repository)
	preview := previewInput.directory(t, repository)
	work := t.TempDir()
	tools := filepath.Join(work, "toolchain")
	if err := os.Mkdir(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"llvm-config", "zig", "wasm-opt", "node"} {
		stub := filepath.Join(tools, name)
		if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 'not the toolchain that built the lab'\n"), 0o700); err != nil { //nolint:gosec // G306: a toolchain stub nightly.py must execute
			t.Fatal(err)
		}
	}
	stubs := []string{
		"LLVM_CONFIG=" + filepath.Join(tools, "llvm-config"),
		"ZIG=" + filepath.Join(tools, "zig"),
		"WASM_OPT=" + filepath.Join(tools, "wasm-opt"),
		"PATH=" + tools + string(os.PathListSeparator) + os.Getenv("PATH"),
	}
	site := filepath.Join(work, "site")
	if err := os.Mkdir(site, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repository, "third_party", "unkernel", "nightly.py")
	for _, run := range []struct {
		args []string
		env  []string
	}{
		{[]string{"publish-ze", preview, site}, nil},
		{[]string{"publish-router-lab", build, site}, stubs},
	} {
		command := exec.CommandContext(t.Context(), "python3", append([]string{"-I", script}, run.args...)...)
		command.Dir = repository
		command.Env = append(os.Environ(), run.env...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("python3 %s %s: %v\n%s", script, strings.Join(run.args, " "), err, output)
		}
	}
	return site
}

// publishedLab and publishedZe are the fields of the two descriptors the
// tests compare the page and the startup log with.
type publishedLab struct {
	BuildDirectory string `json:"build-directory"`
	Image          struct {
		Path string `json:"path"`
	} `json:"image"`
	SDK struct {
		Entry string `json:"entry"`
	} `json:"sdk"`
}

type publishedZe struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

func readDescriptor(t *testing.T, site, project string, into any) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(site, project, "build.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, into); err != nil {
		t.Fatalf("read %s/build.json: %v", project, err)
	}
}

// guestAnswer says how the site answers the files the guest launcher
// downloads. Every other file it answers as it is.
type guestAnswer uint8

const (
	guestAnswerUnspecified guestAnswer = iota
	// guestAnswerPlain answers each file as it is, as Pages answers a
	// .tar.gz and a short SHA256SUMS.
	guestAnswerPlain
	// guestAnswerGzip answers each file with Content-Encoding: gzip and the
	// encoded Content-Length, as Pages may.
	guestAnswerGzip
	// guestAnswerSilent never answers: the site stops answering the guest.
	guestAnswerSilent
)

// labSite serves an assembled nightly site from a second origin as GitHub
// Pages does: access-control-allow-origin: * and no COOP, COEP, CORP or
// Access-Control-Expose-Headers. Safe for concurrent use.
type labSite struct {
	server   *httptest.Server
	root     string
	launcher launcherSite
	answer   guestAnswer
	// encodedBodies holds each guest download gzip-encoded. It is filled
	// before the server starts and only read after.
	encodedBodies map[string][]byte
	// silence closes when the test ends and releases the answers a silent
	// site holds, so the server's Close does not wait on them.
	silence    chan struct{}
	mu         sync.Mutex
	requests   map[string]int
	encoded    map[string]int
	firstGuest time.Time
}

func newLabSite(t *testing.T, root string, launcher launcherSite, answer guestAnswer) *labSite {
	t.Helper()
	site := &labSite{
		root: root, launcher: launcher, answer: answer, encodedBodies: map[string][]byte{},
		silence: make(chan struct{}), requests: map[string]int{}, encoded: map[string]int{},
	}
	switch answer {
	case guestAnswerUnspecified:
		t.Fatal("BUG: a lab site needs a guest answer")
	case guestAnswerGzip:
		site.encodeDownloads(t)
	case guestAnswerPlain, guestAnswerSilent:
		// Served from the files as they are.
	}
	files := http.FileServer(http.Dir(root))
	site.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		guest := site.record(r.URL.Path)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if !guest {
			serveSiteFile(w, r, files)
			return
		}
		site.answerGuest(t, w, r, files)
	}))
	t.Cleanup(site.server.Close)
	// Registered after Close, so it runs first.
	t.Cleanup(func() { close(site.silence) })
	return site
}

func (site *labSite) encodeDownloads(t *testing.T) {
	t.Helper()
	for _, name := range site.launcher.downloads() {
		decoded, err := os.ReadFile(filepath.Join(site.root, site.launcher.directory, name))
		if err != nil {
			t.Fatal(err)
		}
		var encoded bytes.Buffer
		writer := gzip.NewWriter(&encoded)
		if _, err := writer.Write(decoded); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		// With equal lengths a guest that trusts the browser's Content-Length
		// would receive the file whole, and the test would prove nothing.
		if encoded.Len() == len(decoded) {
			t.Fatalf("%s is %d bytes both decoded and gzip-encoded, so its answer cannot tell the two lengths apart", name, len(decoded))
		}
		site.encodedBodies[site.launcher.path(name)] = encoded.Bytes()
	}
}

// record counts a request and answers whether it is one of the guest's
// downloads.
func (site *labSite) record(path string) bool {
	guest := false
	for _, name := range site.launcher.downloads() {
		if path == site.launcher.path(name) {
			guest = true
		}
	}
	site.mu.Lock()
	defer site.mu.Unlock()
	site.requests[path]++
	if guest && site.firstGuest.IsZero() {
		site.firstGuest = time.Now()
	}
	return guest
}

func (site *labSite) answerGuest(t *testing.T, w http.ResponseWriter, r *http.Request, files http.Handler) {
	switch site.answer {
	case guestAnswerPlain:
		serveSiteFile(w, r, files)
	case guestAnswerGzip:
		site.serveEncoded(t, w, r)
	case guestAnswerSilent:
		// The site never answers: the request waits until the browser gives
		// up on it or the test ends.
		select {
		case <-r.Context().Done():
		case <-site.silence:
		}
	case guestAnswerUnspecified:
		t.Errorf("BUG: the lab site has no guest answer for %s", r.URL.Path)
		http.Error(w, "no guest answer", http.StatusInternalServerError)
	}
}

func (site *labSite) serveEncoded(t *testing.T, w http.ResponseWriter, r *http.Request) {
	accepted := r.Header.Get("Accept-Encoding")
	if !strings.Contains(accepted, "gzip") {
		t.Errorf("the browser asked for the guest download %s with Accept-Encoding %q, which leaves out gzip, "+
			"so the site cannot answer it encoded as Pages may", r.URL.Path, accepted)
		http.Error(w, "gzip not accepted", http.StatusNotAcceptable)
		return
	}
	body, found := site.encodedBodies[r.URL.Path]
	if !found {
		t.Errorf("BUG: the lab site holds no encoded body for %s", r.URL.Path)
		http.Error(w, "no encoded body", http.StatusInternalServerError)
		return
	}
	site.mu.Lock()
	site.encoded[r.URL.Path]++
	site.mu.Unlock()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if _, err := w.Write(body); err != nil {
		t.Errorf("answer %s gzip-encoded: %v", r.URL.Path, err)
	}
}

// serveSiteFile answers a file of the site with the content type Pages
// gives it.
func serveSiteFile(w http.ResponseWriter, r *http.Request, files http.Handler) {
	switch filepath.Ext(r.URL.Path) {
	case ".mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".wasm":
		w.Header().Set("Content-Type", "application/wasm")
	case ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	files.ServeHTTP(w, r)
}

// base is the nightly base URL the page is pointed at.
func (site *labSite) base() string {
	return site.server.URL + "/"
}

func (site *labSite) count(path string) int {
	site.mu.Lock()
	defer site.mu.Unlock()
	return site.requests[path]
}

func (site *labSite) encodedCount(path string) int {
	site.mu.Lock()
	defer site.mu.Unlock()
	return site.encoded[path]
}

// requested answers a copy of every path requested so far and its count.
func (site *labSite) requested() map[string]int {
	site.mu.Lock()
	defer site.mu.Unlock()
	return maps.Clone(site.requests)
}

// firstGuestRequest answers when the first guest download reached the site,
// and false when none has.
func (site *labSite) firstGuestRequest() (time.Time, bool) {
	site.mu.Lock()
	defer site.mu.Unlock()
	return site.firstGuest, !site.firstGuest.IsZero()
}

// labRun is the rendered homepage, served cross-origin isolated, pointed at
// an assembled nightly site and open in Chrome.
type labRun struct {
	ctx        context.Context
	page       *httptest.Server
	site       *labSite
	root       string
	launcher   launcherSite
	lab        publishedLab
	ze         publishedZe
	exceptions *pageExceptions
}

// newLabRun renders the homepage, assembles a nightly site from the test's
// inputs and serves it from a second origin, points the page at it, and opens
// the page in Chrome under COOP same-origin and COEP require-corp until Start
// lab is enabled. prepare, when not nil, changes the assembled site before it
// is served.
func newLabRun(t *testing.T, answer guestAnswer, prepare func(root string, launcher launcherSite)) *labRun {
	t.Helper()
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	stageTerminalAssets(t, paths)
	renderBrowserProducer(t, paths, "home")
	run := &labRun{launcher: readLauncherSite(t, paths.Repository)}
	if !strings.Contains(readHomepage(t, paths), `data-nightly-host="`+run.launcher.host+`"`) {
		t.Fatalf("the homepage does not map %s, the host the guest launcher downloads from", run.launcher.host)
	}
	run.root = assembleNightlySite(t, paths.Repository)
	readDescriptor(t, run.root, "router-lab", &run.lab)
	readDescriptor(t, run.root, run.launcher.directory, &run.ze)
	if prepare != nil {
		prepare(run.root, run.launcher)
	}
	run.site = newLabSite(t, run.root, run.launcher, answer)
	pointHomepageAtNightly(t, paths, run.site.base())
	files := http.FileServer(http.Dir(paths.Output))
	run.page = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(run.page.Close)
	run.ctx = newLabBrowser(t)
	run.watchExceptions(t)
	if _, err := chromedp.Run(run.ctx, chromedp.EmulateViewport(1440, 900)); err != nil {
		t.Fatal(err)
	}
	run.load(t)
	return run
}

// newLabBrowser answers a headless Chrome context that lasts as long as a
// lab boot needs and ends with the test.
func newLabBrowser(t *testing.T) context.Context {
	t.Helper()
	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(findChrome(t)))
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(t.Context(), options...)
	t.Cleanup(cancelAlloc)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	t.Cleanup(cancelBrowser)
	ctx, cancelTimeout := context.WithTimeout(browserCtx, labBrowserTimeout)
	t.Cleanup(cancelTimeout)
	return ctx
}

// pageExceptions holds every uncaught exception the page threw. Safe for
// concurrent use.
type pageExceptions struct {
	mu     sync.Mutex
	thrown []string
}

func (run *labRun) watchExceptions(t *testing.T) {
	t.Helper()
	run.exceptions = &pageExceptions{}
	if err := chromedp.Listen(run.ctx, func(event any) {
		thrown, ok := event.(*runtime.EventExceptionThrown)
		if !ok {
			return
		}
		if thrown.ExceptionDetails == nil {
			return
		}
		text := thrown.ExceptionDetails.Text
		if thrown.ExceptionDetails.Exception != nil {
			text += " " + thrown.ExceptionDetails.Exception.Description
		}
		run.exceptions.mu.Lock()
		run.exceptions.thrown = append(run.exceptions.thrown, text)
		run.exceptions.mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
}

func (run *labRun) uncaught() []string {
	run.exceptions.mu.Lock()
	defer run.exceptions.mu.Unlock()
	return append([]string(nil), run.exceptions.thrown...)
}

// load opens the homepage and waits until the page has read both descriptors
// and decided Resume, which is when it enables Start lab.
func (run *labRun) load(t *testing.T) {
	t.Helper()
	if _, err := chromedp.Run(run.ctx, chromedp.Navigate(run.page.URL)); err != nil {
		t.Fatal(err)
	}
	run.poll(t, "Start lab becoming enabled", `!document.querySelector('#router-lab-start').disabled`, time.Minute)
}

// poll waits until expression is true, and fails the test with the page's
// status and startup log when it is not within timeout.
func (run *labRun) poll(t *testing.T, what, expression string, timeout time.Duration) {
	t.Helper()
	if _, err := chromedp.Run(run.ctx, chromedp.Poll[bool](expression,
		chromedp.WithPollingInterval(pollInterval), chromedp.WithPollingTimeout(timeout))); err != nil {
		t.Fatalf("%s did not happen within %s: %v\n%s", what, timeout, err, run.diagnosis())
	}
}

func (run *labRun) click(t *testing.T, selector string) {
	t.Helper()
	if _, err := chromedp.Run(run.ctx, chromedp.Click(chromedp.CSS(selector))); err != nil {
		t.Fatalf("click %s: %v\n%s", selector, err, run.diagnosis())
	}
}

func (run *labRun) read(t *testing.T, expression string) string {
	t.Helper()
	value, err := chromedp.Run(run.ctx, chromedp.Evaluate[string](expression))
	if err != nil {
		t.Fatalf("read %s: %v", expression, err)
	}
	return value
}

const (
	statusText = `document.querySelector('#router-lab-status').textContent`
	logText    = `(document.querySelector('.router-lab-log')?.textContent ?? '')`
)

func (run *labRun) status(t *testing.T) string {
	t.Helper()
	return run.read(t, statusText)
}

// startupLog answers the Startup log as the page shows it: each line with
// its [ OK ] or [ WARN ] mark and UTC time.
func (run *labRun) startupLog(t *testing.T) string {
	t.Helper()
	return run.read(t, logText)
}

// diagnosis is the page's status and startup log for a failure message. It
// never fails the test itself: it runs while one is already failing.
func (run *labRun) diagnosis() string {
	value, err := chromedp.Run(run.ctx, chromedp.Evaluate[string](`'status: ' + `+statusText+` + '\nstartup log:\n' + `+logText))
	if err != nil {
		return "the page could not be read: " + err.Error()
	}
	return value
}

// startup presses selector, Start lab or Resume lab, and waits until the
// launcher's job ends. It answers true when both routers are ready and the
// page finished the start, false when the page shows why the start failed.
func (run *labRun) startup(t *testing.T, selector string) bool {
	t.Helper()
	run.click(t, selector)
	outcome, err := chromedp.Run(run.ctx, chromedp.Poll[string](`(() => {
	    if (!document.querySelector('#router-lab-ports').hidden) return 'ready';
	    const status = `+statusText+`;
	    if (status.includes('Router startup ended with') || status.startsWith('The lab could not continue.') ||
	        status.startsWith('Linux stopped.')) return 'failed';
	    return '';
	})()`, chromedp.WithPollingInterval(pollInterval), chromedp.WithPollingTimeout(labStartupTimeout)))
	if err != nil {
		t.Fatalf("the lab neither started nor failed within %s: %v\n%s", labStartupTimeout, err, run.diagnosis())
	}
	switch outcome {
	case "ready":
		return true
	case "failed":
		return false
	}
	t.Fatalf("BUG: the startup poll answered %q", outcome)
	return false
}

// requireStarted presses selector and fails the test unless both routers
// start.
func (run *labRun) requireStarted(t *testing.T, selector string) {
	t.Helper()
	if !run.startup(t, selector) {
		t.Fatalf("pressing %s did not bring both routers up\n%s", selector, run.diagnosis())
	}
}

// paneRows is the text of the visible console's terminal rows, one entry
// per row, with xterm's non-breaking spaces read as spaces.
const paneRows = `Array.from(document.querySelectorAll('.router-lab-pane:not([hidden]) .xterm-rows > div'), ` +
	`row => row.textContent.replace(/ /g, ' ').trimEnd())`

// openConsole selects view's console, waits for its first output, and
// focuses its terminal for typing.
func (run *labRun) openConsole(t *testing.T, view string) {
	t.Helper()
	button := `[data-console="` + view + `"]`
	run.poll(t, "the "+view+" console becoming selectable", `!document.querySelector('`+button+`').disabled`, consoleTimeout)
	run.click(t, button)
	run.poll(t, "the "+view+" console printing its first output", paneRows+`.join('').trim().length > 0`, consoleTimeout)
	focused := run.read(t, `(() => {
	    const input = document.querySelector('.router-lab-pane:not([hidden]) textarea');
	    input.focus();
	    return String(document.activeElement === input);
	})()`)
	if focused != "true" {
		t.Fatalf("the %s console's terminal did not take the focus", view)
	}
}

// typeLine types line and Enter into the focused terminal.
func (run *labRun) typeLine(t *testing.T, line string) {
	t.Helper()
	if _, err := chromedp.Run(run.ctx, chromedp.KeyEvent(line+"\r")); err != nil {
		t.Fatalf("type %q: %v", line, err)
	}
}

// awaitRow waits until a row of the visible console matches pattern, a
// regular expression both Go and JavaScript read alike, and answers the row.
func (run *labRun) awaitRow(t *testing.T, what, pattern string, timeout time.Duration) string {
	t.Helper()
	quoted, err := json.Marshal(pattern)
	if err != nil {
		t.Fatal(err)
	}
	row, err := chromedp.Run(run.ctx, chromedp.Poll[string](`(() => {
	    const pattern = new RegExp(`+string(quoted)+`);
	    return `+paneRows+`.map(row => row.trim()).find(row => pattern.test(row)) ?? '';
	})()`, chromedp.WithPollingInterval(pollInterval), chromedp.WithPollingTimeout(timeout)))
	if err != nil {
		t.Fatalf("%s: no console row matched %s within %s: %v\nconsole:\n%s", what, pattern, timeout, err, run.console())
	}
	return row
}

// awaitText waits until the visible console's rows, joined as one line so
// that text the terminal wrapped reads whole, contain text.
func (run *labRun) awaitText(t *testing.T, what, text string, timeout time.Duration) {
	t.Helper()
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(run.ctx, chromedp.Poll[bool](paneRows+`.join('').includes(`+string(quoted)+`)`,
		chromedp.WithPollingInterval(pollInterval), chromedp.WithPollingTimeout(timeout))); err != nil {
		t.Fatalf("%s: the console did not show %s within %s: %v\nconsole:\n%s", what, text, timeout, err, run.console())
	}
}

// console is the visible console's rows for a failure message.
func (run *labRun) console() string {
	value, err := chromedp.Run(run.ctx, chromedp.Evaluate[string](paneRows+`.join('\n')`))
	if err != nil {
		return "the console could not be read: " + err.Error()
	}
	return value
}

// The Ze2 CLI's address and login, as the page's console uses them
// (router-lab.js, openConsole).
const ze2CLI = `ZE_SSH_PASSWORD=lab ze cli --remote 127.0.0.1:2222 --user lab`

// requireEstablished asks Ze2 from the Linux shell, every five seconds up to
// twenty times, for its BGP peer, and fails the test unless the session with
// Ze1 reaches Established. The marker is typed as two quoted halves so the
// echoed command line never matches it.
func (run *labRun) requireEstablished(t *testing.T) {
	t.Helper()
	run.openConsole(t, "shell")
	run.typeLine(t, `s=never; i=0; while [ $i -lt 20 ]; do if `+ze2CLI+` -c 'show bgp peer | json compact' 2>&1 | `+
		`grep -q '"state":"established"'; then s=established; break; fi; i=$((i+1)); sleep 5; done; `+
		`echo "PROBE""-BGP state=$s done"`)
	row := run.awaitRow(t, "Ze2's BGP session", `^PROBE-BGP state=\w+ done$`, bgpTimeout)
	if row != "PROBE-BGP state=established done" {
		t.Fatalf("Ze2's BGP session with Ze1 never reached Established: %s\nconsole:\n%s", row, run.console())
	}
}

// guestProbes defines p NAME URL in the Linux shell: it downloads URL with
// BusyBox wget and a five-second timeout, then prints one row
// "PROBE-NAME rc=<exit code> cs=<hundredths of a second it took> kind=<notfound|refused|other> done",
// after wget's own message. The time is the guest's uptime, read as the
// launcher reads it.
const guestProbes = `c(){ read -r u v </proc/uptime; echo $((${u%%.*}*100+1${u#*.}-100)); }; ` +
	`p(){ a=$(c); wget -q -T 5 -O /dev/null "$2" 2>/run/probe.err; r=$?; b=$(c); k=other; ` +
	`grep -q 'bad address' /run/probe.err && k=notfound; grep -q 'Connection refused' /run/probe.err && k=refused; ` +
	`cat /run/probe.err; echo "PROBE""-$1 rc=$r cs=$((b-a)) kind=$k done"; }; `

// guestProbe is one row guestProbes printed.
type guestProbe struct {
	exitCode, hundredths int
	kind                 string
}

var guestProbeRow = regexp.MustCompile(`^PROBE-(\w+) rc=(\d+) cs=(-?\d+) kind=(\w+) done$`)

// probeGuest runs p for each name and URL pair in the open Linux shell, waits
// for the last row, and answers every probe by name.
func (run *labRun) probeGuest(t *testing.T, probes [][2]string) map[string]guestProbe {
	t.Helper()
	line := guestProbes
	for _, probe := range probes {
		line += "p " + probe[0] + " " + probe[1] + "; "
	}
	run.typeLine(t, line)
	last := probes[len(probes)-1][0]
	run.awaitRow(t, "the guest probes", `^PROBE-`+last+` rc=\d+ cs=-?\d+ kind=\w+ done$`, consoleTimeout)
	rows, err := chromedp.Run(run.ctx, chromedp.Evaluate[[]string](paneRows))
	if err != nil {
		t.Fatal(err)
	}
	answered := map[string]guestProbe{}
	for _, row := range rows {
		match := guestProbeRow.FindStringSubmatch(strings.TrimSpace(row))
		if match == nil {
			continue
		}
		exitCode, err := strconv.Atoi(match[2])
		if err != nil {
			t.Fatal(err)
		}
		hundredths, err := strconv.Atoi(match[3])
		if err != nil {
			t.Fatal(err)
		}
		answered[match[1]] = guestProbe{exitCode: exitCode, hundredths: hundredths, kind: match[4]}
	}
	for _, probe := range probes {
		if _, found := answered[probe[0]]; !found {
			t.Fatalf("the guest printed no row for the probe %s\nconsole:\n%s", probe[0], run.console())
		}
	}
	return answered
}
