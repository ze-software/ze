// Design: website/AI.md -- visitors start the router in the 16:10 homepage hero.
package browsertest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestHomepageRouterLabStartsOnClick observes requests from the published
// controls. The lab build's descriptors and a tiny SDK come from a second
// origin answering as the nightly site does, so a layout test boots no kernel.
func TestHomepageRouterLabStartsOnClick(t *testing.T) {
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	terminal := stageTerminalAssets(t, paths)
	renderBrowserProducer(t, paths, "home")
	// The pictures' files, which only a full build stages. A picture without its
	// file folds away, which moves the page the layout checks below hold still.
	for _, name := range []string{"binary-map.json", "le-map.json"} {
		copyBrowserInput(t, filepath.Join(paths.Source, "data", name), filepath.Join(paths.Output, "data", name))
	}
	copyBrowserInput(t, filepath.Join(recordedBrowserSite(paths.Repository), "data", "rfc-squares.json"),
		filepath.Join(paths.Output, "data", "rfc-squares.json"))
	nightly := newNightlyOrigin(t)
	pointHomepageAtNightly(t, paths, nightly.base())
	// The sizes give the summary the layout checks below hold on one line.
	lab := nightlyLab{
		identity:    "04e0240f65ec50d0e4b15ced8fc824382cdd9591abd2ae648d65bd089f9ee8fb",
		imageSHA256: "9a1c4e7b2d5f8a0c3e6b9d2f5a8c1e4b7d0a3c6f9b2e5d8a1c4f7b0e3d6a9c2f",
		kernel:      500_000, filesystem: 1_000_000, baseArchive: 320_000, sdkKB: 100,
	}
	ze := nightlyZe{labArchive: 150_000, configsArchive: 1_200, binary: 2_700_000, configs: 2_400}
	summary := "About " + formatMB(hundredthsMB(lab.kernel)+hundredthsMB(lab.filesystem)+hundredthsMB(lab.sdkKB*1000+terminal)+
		hundredthsMB(ze.labArchive)+hundredthsMB(ze.configsArchive)) + " to download"
	nightly.set("/router-lab/build.json", lab.descriptor(t))
	nightly.set("/ze/build.json", ze.descriptor(t))
	sdkPath := "/router-lab/" + lab.directory() + "/web.mjs"
	// The fixture SDK records what the page asked it for, then answers as
	// before: a console fixture kernel when the test supplies one.
	nightly.set(sdkPath, `export function createKernel(options) {
		window.labStart = {sdk: import.meta.url, kernel: options.kernel, net: options.net, cpus: options.cpus, memory: options.memoryMiB};
		if (window.routerFixture) return window.routerFixture();
		throw new Error("fixture kernel unavailable");
	}`)
	server := httptest.NewServer(http.FileServer(http.Dir(paths.Output)))
	t.Cleanup(server.Close)
	// The first call's context controls Chrome's lifetime. Start Chrome
	// on the parent so each width gets a minute in the same tab. The
	// final width's deadline also covers starting the lab.
	browser := newSiteBrowser(t)
	if err := chromedp.Do(browser); err != nil {
		t.Fatal(err)
	}
	var ctx context.Context
	for _, width := range []int64{1440, 390, 320} {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(browser, 60*time.Second)
		t.Cleanup(cancel)
		if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 900)); err != nil {
			t.Fatalf("emulate width %d: %v", width, err)
		}
		if _, err := chromedp.Run(ctx, chromedp.Navigate(server.URL)); err != nil {
			t.Fatalf("open the homepage at width %d: %v", width, err)
		}
		if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('.hero-grid > .hero-demo #router-lab-start:enabled') !== null`)); err != nil {
			t.Fatal(err)
		}
		backgroundFits, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		    const intro = document.querySelector('.router-lab-intro');
		    const image = getComputedStyle(intro, '::before');
		    const insets = [image.top, image.right, image.bottom, image.left];
		    return image.backgroundImage.includes('product-dashboard.webp') &&
		        image.backgroundSize === 'contain' &&
		        insets.every(inset => parseFloat(inset) >= 8);
		})()`))
		if err != nil || !backgroundFits {
			t.Fatalf("dashboard image does not fit inside the lab frame at width %d: %v", width, err)
		}
		fits, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		    const frame = document.querySelector('.hero-demo').getBoundingClientRect();
		    const copy = document.querySelector('.hero-copy').getBoundingClientRect();
		    const introduction = document.querySelector('.hero-lab-preface p');
		    const explanation = document.querySelector('#hero-lab-explanation');
		    const ports = document.querySelector('#router-lab-ports');
		    const download = document.querySelector('.router-lab-intro #router-lab-download');
		    const sizes = document.querySelector('.router-lab-sizes');
		    const start = document.querySelector('#router-lab-start');
		    const vm = document.querySelector('#router-lab-vm');
		    const block = document.querySelector('.router-lab-start-content').getBoundingClientRect();
		    const centered = Math.abs((block.top + block.bottom) - (frame.top + frame.bottom)) < 2;
		    const topBefore = [start, download, vm, sizes].map(node => node.getBoundingClientRect().top);
		    sizes.open = !sizes.open;
		    const fixed = [start, download, vm, sizes].every((node, index) =>
		        Math.abs(node.getBoundingClientRect().top - topBefore[index]) < 1);
		    sizes.open = !sizes.open;
		    const keys = sizes.querySelectorAll('dt.router-lab-size-key');
		    const lastKey = keys[keys.length - 1];
		    const legendFits = !sizes.open ||
		        lastKey.nextElementSibling.getBoundingClientRect().bottom <= sizes.getBoundingClientRect().bottom + 1;
		    const imageSize = document.createRange();
		    imageSize.selectNodeContents(download);
		    const before = introduction.getBoundingClientRect();
		    const after = explanation.getBoundingClientRect();
		    return centered && fixed && legendFits && frame.width > 0 && Math.abs(frame.width * 10 / 16 - frame.height) < 1 &&
		        ports.hidden && ports.querySelector('a[download]').getAttribute('href') === 'assets/ze-lab-ports.py' &&
		        ports.querySelector('[data-port-links]').hidden &&
		        ports.querySelector('[data-ze1-port]').value === '2200' && ports.querySelector('[data-ze2-port]').value === '2222' &&
		        ports.querySelector('[data-port-links] a').href === 'https://127.0.0.1:8443/' &&
		        download.getBoundingClientRect().height > 0 && download.textContent === '`+summary+`' &&
		        download.innerText.split('\n').length === 1 && imageSize.getClientRects().length === 1 &&
		        sizes.open === (innerWidth > 600) && sizes.getBoundingClientRect().bottom <= frame.bottom + 1 &&
		        (!sizes.open || sizes.innerText.includes('Ze configurations')) &&
		        before.height > 0 && before.bottom <= frame.top + 1 && introduction.textContent.includes('Ze1 and Ze2 as separate processes in one VM') && introduction.textContent.includes('opens Ze1’s CLI') &&
		        after.height > 0 && after.top >= frame.bottom - 1 && explanation.textContent.includes('return to the Linux shell') &&
		        ['show bgp', 'show rib bgp | received', '198.51.100.0/24', 'exit'].every(command =>
		            Array.from(explanation.querySelectorAll('code')).some(example => example.textContent === command)) &&
		        (innerWidth > 1180 ? frame.left >= copy.right - 1 : frame.top >= copy.bottom - 1);
		})()`))
		if err != nil {
			t.Fatal(err)
		}
		if !fits {
			t.Fatalf("router lab lost its 16:10 frame, position, introduction or route explanation at width %d", width)
		}
		if width <= 390 {
			if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS(".router-lab-sizes summary"))); err != nil {
				t.Fatal(err)
			}
			if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('.router-lab-sizes').open && document.querySelector('.router-lab-sizes').innerText.includes('Ze configurations')`)); err != nil {
				t.Fatal(err)
			}
			visible, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
				const intro = document.querySelector('.router-lab-intro');
				intro.scrollTop = intro.scrollHeight;
				const button = document.getElementById('router-lab-start');
				const rect = button.getBoundingClientRect();
				const frame = intro.getBoundingClientRect();
				return rect.top >= frame.top && rect.bottom <= frame.bottom && rect.height > 0;
			})()`))
			if err != nil || !visible {
				t.Fatalf("Start lab scrolled out of the expanded size card at width %d: %v", width, err)
			}
		}
		labBaseline, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
			document.querySelector('.lab-guide-tabs').scrollIntoView({block: 'center', behavior: 'instant'});
			const explanation = document.querySelector('#hero-lab-explanation').getBoundingClientRect();
			const tabs = document.querySelector('.lab-guide-tabs').getBoundingClientRect();
			const nextRow = document.querySelector('.hero-action-row').getBoundingClientRect();
			return JSON.stringify({
				explanationHeight: explanation.height,
				tabsTop: tabs.top + window.scrollY,
				nextRowTop: nextRow.top + window.scrollY,
				scrollHeight: document.documentElement.scrollHeight,
				scrollY: window.scrollY,
			});
		})()`))
		if err != nil {
			t.Fatal(err)
		}
		for _, tab := range []struct{ name, content string }{
			{"network", "127.0.0.1:2200"}, {"peers", "show bgp peer | limit ip 127.0.0.2"},
			{"routes", "show rib bgp | advertised"}, {"access", "127.0.0.1:2222"}, {"host", "vm.connect(2200)"},
		} {
			if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS("#lab-tab-"+tab.name))); err != nil {
				t.Fatal(err)
			}
			active, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
				const base = `+labBaseline+`;
				const active = document.querySelector('#hero-lab-explanation [role=tab][aria-selected=true]');
				const panels = document.querySelectorAll('#hero-lab-explanation [role=tabpanel]:not([hidden])');
				const explanation = document.querySelector('#hero-lab-explanation').getBoundingClientRect();
				const tabs = document.querySelector('.lab-guide-tabs').getBoundingClientRect();
				const nextRow = document.querySelector('.hero-action-row').getBoundingClientRect();
				const stable = Math.abs(explanation.height - base.explanationHeight) < 1 &&
					Math.abs((tabs.top + window.scrollY) - base.tabsTop) < 1 &&
					Math.abs((nextRow.top + window.scrollY) - base.nextRowTop) < 1 &&
					Math.abs(document.documentElement.scrollHeight - base.scrollHeight) < 1 &&
					Math.abs(window.scrollY - base.scrollY) < 1;
				return stable && active.id === 'lab-tab-`+tab.name+`' && panels.length === 1 &&
					panels[0].id === active.getAttribute('aria-controls') &&
					panels[0].innerText.includes('`+tab.content+`');
			})()`))
			if err != nil || !active {
				t.Fatalf("lab tab %s at width %d: active=%v, err=%v", tab.name, width, active, err)
			}
		}
		showcaseBaseline, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
			document.querySelector('.why-demo .screen-tabs').scrollIntoView({block: 'center', behavior: 'instant'});
			const showcase = document.querySelector('.why-demo .showcase').getBoundingClientRect();
			const tabs = document.querySelector('.why-demo .screen-tabs').getBoundingClientRect();
			return JSON.stringify({
				showcaseHeight: showcase.height,
				tabsTop: tabs.top + window.scrollY,
				scrollHeight: document.documentElement.scrollHeight,
				scrollY: window.scrollY,
			});
		})()`))
		if err != nil {
			t.Fatal(err)
		}
		for _, panelID := range []string{"product-terminal", "ssh-walkthrough", "product-routes", "product-web", "product-editor", "product-dashboard"} {
			if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS(`[data-product-target="`+panelID+`"]`))); err != nil {
				t.Fatal(err)
			}
			moved, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
				const base = `+showcaseBaseline+`;
				const showcase = document.querySelector('.why-demo .showcase').getBoundingClientRect();
				const tabs = document.querySelector('.why-demo .screen-tabs').getBoundingClientRect();
				const now = {
					showcaseHeight: showcase.height,
					tabsTop: tabs.top + window.scrollY,
					scrollHeight: document.documentElement.scrollHeight,
					scrollY: window.scrollY,
				};
				return Object.keys(now).filter(key => !(Math.abs(now[key] - base[key]) < 1))
					.map(key => key + ' from ' + base[key] + ' to ' + now[key]).join(', ');
			})()`))
			if err != nil || moved != "" {
				t.Fatalf("showcase tab %s shifted layout at width %d: moved %q, err=%v", panelID, width, moved, err)
			}
		}
		for _, recording := range []struct{ panel, introduction, explanation string }{
			{"product-terminal", "#hero-demo-title", "ExaBGP migration"},
			{"ssh-walkthrough", ".screen-preface", "Playback starts at the SSH introduction"},
		} {
			if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS(`[data-product-target="`+recording.panel+`"]`))); err != nil {
				t.Fatal(err)
			}
			contextFits, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
			    const panel = document.querySelector('.why-demo [data-product-panel][aria-hidden="false"]');
			    const intro = panel.querySelector('`+recording.introduction+`');
			    const media = panel.querySelector('.screen-media').getBoundingClientRect();
			    const tabs = document.querySelector('.why-demo .screen-tabs').getBoundingClientRect();
			    const caption = panel.querySelector('figcaption');
			    return intro.textContent.trim().length > 0 && intro.getBoundingClientRect().bottom <= media.top + 1 &&
			        media.height > 0 && tabs.top >= media.bottom - 1 && caption.getBoundingClientRect().top >= tabs.bottom - 1 &&
			        caption.textContent.includes('`+recording.explanation+`');
			})()`))
			if err != nil {
				t.Fatal(err)
			}
			if !contextFits {
				t.Fatalf("%s lost its introduction, tabs or explanation at width %d", recording.panel, width)
			}
		}
		// Before Start the page reads the two descriptors and nothing else
		// of the lab build: no SDK module, no image.
		for path, n := range nightly.requested() {
			if path != "/router-lab/build.json" && path != "/ze/build.json" {
				t.Fatalf("homepage fetched %s from the nightly site %d times before Start", path, n)
			}
		}
	}
	beforeStart := nightly.requested()
	if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS("#router-lab-start"))); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('#router-lab-status').textContent.includes('fixture kernel unavailable') && document.querySelector('#router-lab-stop').textContent === 'Restart lab'`)); err != nil {
		t.Fatal(err)
	}
	// Start re-reads the lab build's descriptor once and imports its SDK
	// entry once; the fixture kernel fetches no image, so nothing else.
	wantAtStart := map[string]int{"/router-lab/build.json": 1, sdkPath: 1}
	if atStart := nightly.requestedSince(beforeStart); !maps.Equal(atStart, wantAtStart) {
		t.Fatalf("Start fetched %v from the nightly site, want exactly %v", atStart, wantAtStart)
	}
	status, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('#router-lab-status').textContent`))
	if err != nil {
		t.Fatal(err)
	}
	buildDirectory := nightly.base() + "router-lab/" + lab.directory() + "/"
	if !strings.Contains(status, buildDirectory) {
		t.Errorf("the SDK's error %q does not name the lab build directory %s it loaded", status, buildDirectory)
	}
	// Start lab imports the SDK and boots the image of the build directory
	// router-lab/build.json names, cross-origin and with no version query, and
	// gives the guest exactly one route: the declared host name to the base.
	type labStart struct {
		SDK    string         `json:"sdk"`
		Kernel string         `json:"kernel"`
		Net    map[string]any `json:"net"`
		CPUs   int            `json:"cpus"`
		Memory int            `json:"memory"`
	}
	started, err := chromedp.Run(ctx, chromedp.Evaluate[labStart](`window.labStart`))
	if err != nil {
		t.Fatal(err)
	}
	host := regexp.MustCompile(`data-nightly-host="([^"]+)"`).FindStringSubmatch(readHomepage(t, paths))
	if host == nil {
		t.Fatal("the homepage renders no nightly host name")
	}
	wantNet := map[string]any{"kind": "net", "backend": map[string]any{
		"kind": "wisp", "servers": []any{}, "routes": map[string]any{host[1]: nightly.base()},
	}}
	if started.SDK != buildDirectory+"web.mjs" || started.Kernel != buildDirectory+"unkernel-base.wasm" ||
		!reflect.DeepEqual(started.Net, wantNet) || started.CPUs != 1 || started.Memory != 384 {
		t.Errorf("Start lab asked the SDK for %+v, want the SDK and kernel of %s, the net %v, 1 vCPU and 384 MiB", started, buildDirectory, wantNet)
	}
	t.Run("independent consoles", func(t *testing.T) {
		if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](routerConsoleFixture)); err != nil {
			t.Fatal(err)
		}
		for _, step := range []struct{ action, result string }{
			{"button('stop').click()", "window.liveLab && !view('shell').disabled && view('ze1').disabled && view('ze2').disabled"},
			{"liveLab.emitStartup()", `(() => {
			    const log = document.querySelector('.router-lab-log');
			    return log.querySelectorAll('.router-lab-startup-ok').length === 2 &&
			        log.querySelectorAll('.router-lab-startup-warn').length === 3 &&
			        [
			            '[07:59:59 UTC] + exec /usr/bin/ze-lab start',
			            '[ OK ] [08:00:00 UTC] INFO SSH server listening',
			            '[ WARN ] [08:00:01 UTC] level=WARN msg="mirror reconcile skipped"',
			            '[ WARN ] [08:00:02 UTC] level=ERROR msg="plugin startup failed"'
			        ].every(line => log.textContent.includes(line)) &&
			        log.textContent.includes('created live store:') && log.textContent.includes('Unexpected daemon output');
			})()`},
			{"view('log').click(); liveLab.ready('Ze1')", "!view('ze1').disabled && view('ze2').disabled && pressed('log') && document.querySelector('.router-lab-startup-ok')?.textContent === '[ OK ]'"},
			{"view('shell').click()", "opened('/bin/sh') === 1 && document.activeElement.matches('textarea')"},
			{"liveLab.ready('Ze2')", "!view('ze2').disabled && pressed('shell') && document.activeElement.matches('textarea')"},
			{"view('ze1').focus(); view('ze1').click()", "opened('127.0.0.1:2200') === 1 && pressed('ze1') && document.activeElement.matches('.router-lab-pane:not([hidden]) textarea') && !document.querySelector('.router-lab-pane form')"},
			{"", "liveLab.writes.map(w => w.text).join('') === 'show bgp\\r' && liveLab.writes.every(w => w.key.endsWith(':2200'))"},
			{"view('ze2').focus(); view('ze2').click()", "opened('127.0.0.1:2222') === 1 && pressed('ze2') && document.activeElement.matches('.router-lab-pane:not([hidden]) textarea') && !document.querySelector('.router-lab-pane form')"},
			{"view('shell').click()", "opened('/bin/sh') === 1 && document.querySelectorAll('.router-lab-pane .xterm').length === 3"},
			{"view('ze2').click(); liveLab.sessions.find(s => s.key.endsWith(':2222')).exit()", "button('status').textContent.includes('reconnect') && !liveLab.stopped && !view('ze1').disabled"},
			{"view('ze2').click()", "opened('127.0.0.1:2222') === 2 && opened('127.0.0.1:2200') === 1"},
			{"button('stop').click()", "liveLab.stopped && button('stop').title === 'Restart lab' && view('ze1').disabled && view('ze2').disabled"},
			{"button('stop').click()", "window.liveLab && !liveLab.stopped && !view('shell').disabled && view('ze1').disabled && pressed('log')"},
			{"liveLab.ready('Ze1')", "pressed('ze1') && opened('127.0.0.1:2200') === 1 && view('ze2').disabled"},
			{"liveLab.loseFirstRouter()", "pressed('log') && view('ze1').disabled && !view('ze2').disabled && !view('shell').disabled && !liveLab.stopped && button('status').textContent.includes('Ze1 stopped')"},
		} {
			if step.action == "" {
				if _, err := chromedp.Run(ctx, chromedp.KeyEvent("show bgp\r")); err != nil {
					t.Fatalf("type into Ze1 terminal: %v", err)
				}
			} else {
				if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool]("(() => { "+step.action+"; return true; })()")); err != nil {
					t.Fatalf("%s: %v", step.action, err)
				}
			}
			if _, err := chromedp.Run(ctx, chromedp.Poll[bool](step.result)); err != nil {
				t.Fatalf("%s: %v", step.result, err)
			}
		}
	})
}

// The real terminal renderer and page own all view state. The guest stand-in
// exposes only the changes a real kernel would send over the SDK boundary.
const routerConsoleFixture = `(() => {
    window.button = name => document.getElementById('router-lab-' + name);
    window.view = name => document.querySelector('[data-console="' + name + '"]');
    window.pressed = name => view(name).getAttribute('aria-pressed') === 'true';
    window.opened = key => liveLab.sessions.filter(s => s.key === key).length;
    window.routerFixture = () => {
        const bytes = text => new TextEncoder().encode(text);
        const live = {sessions: [], writes: [], stopped: false};
        window.liveLab = live;
        return {
            exited: new Promise(() => {}),
            async stop() { live.stopped = true; },
            async spawn(file, args, options) {
                if (options.pty === false) {
                    const finish = Promise.withResolvers();
                    return {
                        stdin: new WritableStream(),
                        stdout: new ReadableStream({start(stream) {
                            live.emitStartup = () => stream.enqueue(bytes([
                                '[07:59:59 UTC] + exec /usr/bin/ze-lab start',
                                'created live store: /etc/ze-lab/Ze1/database',
                                '2026/12/01 08:00:00 INFO SSH server listening',
                                'time=2026-12-01T08:00:01.123Z level=WARN msg="mirror reconcile skipped"',
                                'time=2026-12-01T08:00:02Z level=ERROR msg="plugin startup failed"',
                                'Unexpected daemon output'
                            ].join('\n') + '\n'));
                            live.ready = name => {
                                stream.enqueue(bytes(name + ' is ready.\n'));
                                if (name === 'Ze2') { stream.close(); finish.resolve({type: 'exit', code: 0}); }
                            };
                            live.loseFirstRouter = () => {
                                stream.enqueue(bytes('Ze2 is ready.\nZe1 stopped after reporting ready. Its log follows.\n'));
                                stream.close();
                                finish.resolve({type: 'exit', code: 1});
                            };
                        }}),
                        stderr: new ReadableStream({start(stream) { stream.close(); }}),
                        ended: finish.promise, async close() {}
                    };
                }
                if (options.env.ZE_SSH_HANDSHAKE_TIMEOUT !== '90s') throw Error('missing handshake timeout');
                const key = file === '/bin/sh' ? file : args[args.indexOf('--remote') + 1];
                if (file !== '/bin/sh' && (file !== '/usr/bin/ze' || options.env.ZE_SSH_PASSWORD !== 'lab')) throw Error('unexpected SSH client');
                const finish = Promise.withResolvers();
                const output = new ReadableStream({start(stream) {
                    live.sessions.push({key, exit() { stream.close(); finish.resolve({type: 'exit', code: 1}); }});
                    stream.enqueue(bytes(key + '> '));
                }});
                return {output, ended: finish.promise, resize() {}, async write(text) { live.writes.push({key, text}); }, async close() {}};
            }
        };
    };
    return true;
})()`

// TestRouterLabPortsPairUnderCOOP verifies that router-lab-ports.js pairs with
// a cross-origin loopback companion via direct CORS fetch under COOP:
// same-origin and COEP: require-corp without relying on window.open or
// window.opener.
//
// VALIDATES: direct cross-origin pairing, streaming NDJSON open/data/ack/fin
// round-trip, custom X-Ze-Https-Port propagation, and disconnect under active
// cross-origin isolation.
// PREVENTS: COOP: same-origin severing window.opener and breaking local port
// pairing on isolated pages.
func TestRouterLabPortsPairUnderCOOP(t *testing.T) {
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	renderBrowserProducer(t, paths, "home")

	fileServer := http.FileServer(http.Dir(paths.Output))
	siteServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
		fileServer.ServeHTTP(w, r)
	}))
	t.Cleanup(siteServer.Close)

	const (
		pairToken     = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFG" // 43-char base64url token
		sessionSecret = "session-secret-0123456789abcdef"
		flowID        = "0123456789abcdef01234567"
		customHTTPS   = "8445"
	)

	var (
		mu             sync.Mutex
		sawPreflight   bool
		sawAck         bool
		sawFin         bool
		guestPayload   string
		streamDone     = make(chan struct{})
		streamSend     = make(chan string, 8)
		pongDone       = make(chan struct{})
		disconnectDone = make(chan struct{})
		closeStream    sync.Once
		closePong      sync.Once
		closeDisc      sync.Once
	)
	stopStream := func() { closeStream.Do(func() { close(streamDone) }) }
	enqueueStream := func(line string) {
		select {
		case streamSend <- line:
		case <-streamDone:
		}
	}

	writeCORS := func(w http.ResponseWriter, preflight bool, expose string) {
		w.Header().Set("Access-Control-Allow-Origin", siteServer.URL)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
		if preflight {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Ze1-Port, X-Ze2-Port")
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if expose != "" {
			w.Header().Set("Access-Control-Expose-Headers", expose)
		}
	}

	helperServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != siteServer.URL {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method == http.MethodOptions {
			mu.Lock()
			sawPreflight = true
			mu.Unlock()
			writeCORS(w, true, "")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/stream":
			if r.Header.Get("Authorization") != "Bearer "+pairToken {
				writeCORS(w, false, "")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if r.Header.Get("X-Ze1-Port") != "2200" || r.Header.Get("X-Ze2-Port") != "2222" {
				writeCORS(w, false, "")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeCORS(w, false, "X-Ze-Session, X-Ze-Https-Port")
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("X-Ze-Session", sessionSecret)
			w.Header().Set("X-Ze-Https-Port", customHTTPS)
			w.WriteHeader(http.StatusOK)
			flusher, ok := w.(http.Flusher)
			if !ok {
				return
			}
			pingB64 := base64.StdEncoding.EncodeToString([]byte("ping"))
			// Mirror ze-lab-ports.py backpressure: send open + one data chunk,
			// then wait for the guest's ack before sending fin.
			for _, line := range []string{
				"",
				`{"type":"open","id":"` + flowID + `","port":2200}`,
				`{"type":"data","id":"` + flowID + `","data":"` + pingB64 + `"}`,
			} {
				if _, err := io.WriteString(w, line+"\n"); err != nil {
					return
				}
				flusher.Flush()
			}
			for {
				select {
				case line := <-streamSend:
					if _, err := io.WriteString(w, line+"\n"); err != nil {
						return
					}
					flusher.Flush()
				case <-streamDone:
					return
				case <-r.Context().Done():
					return
				}
			}
		case r.Method == http.MethodPost && r.URL.Path == "/messages":
			if r.Header.Get("Authorization") != "Bearer "+sessionSecret {
				writeCORS(w, false, "")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				writeCORS(w, false, "")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var msg struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Data string `json:"data"`
			}
			if err := json.Unmarshal(body, &msg); err != nil {
				writeCORS(w, false, "")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			switch msg.Type {
			case "ack":
				if !sawAck {
					sawAck = true
					enqueueStream(`{"type":"fin","id":"` + flowID + `"}`)
				}
			case "data":
				if decoded, err := base64.StdEncoding.DecodeString(msg.Data); err == nil {
					guestPayload += string(decoded)
				}
				enqueueStream(`{"type":"ack","id":"` + flowID + `"}`)
			case "fin":
				sawFin = true
			}
			done := sawAck && sawFin && guestPayload == "pong"
			mu.Unlock()
			if done {
				closePong.Do(func() { close(pongDone) })
			}
			writeCORS(w, false, "")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/disconnect":
			if r.Header.Get("Authorization") != "Bearer "+sessionSecret {
				writeCORS(w, false, "")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			closeDisc.Do(func() { close(disconnectDone) })
			stopStream()
			writeCORS(w, false, "")
			w.WriteHeader(http.StatusNoContent)
		default:
			writeCORS(w, false, "")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(func() {
		stopStream()
		helperServer.Close()
	})

	ctx := newRFCBrowser(t)
	if _, err := chromedp.Run(ctx, chromedp.Navigate(siteServer.URL)); err != nil {
		t.Fatal(err)
	}
	isolated, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.crossOriginIsolated === true`))
	if err != nil || !isolated {
		t.Fatalf("expected active COOP/COEP crossOriginIsolated=true, got %v (err=%v)", isolated, err)
	}

	setupJS := `(() => {
		const ports = document.querySelector('#router-lab-ports');
		ports.hidden = false;
		ports.open = true;
		const received = [];
		window.portTest = {received, ready: false, error: ""};
		const vm = {
			async connect(port) {
				if (port !== 2200) throw new Error('unexpected port ' + port);
				let send;
				const readable = new ReadableStream({start(controller) { send = controller; }});
				const writable = new WritableStream({
					write(chunk) {
						received.push(new TextDecoder().decode(chunk));
						send.enqueue(new TextEncoder().encode('pong'));
						send.close();
					}
				});
				return {readable, writable, closed: new Promise(() => {}), async close() {}};
			}
		};
		const abort = new AbortController();
		import('./assets/router-lab-ports.js').then(({attachLabPorts}) => {
			attachLabPorts(vm, ports, abort.signal, ` + "`" + helperServer.URL + "`" + `);
			ports.querySelector('[data-token]').value = ` + "`" + pairToken + "`" + `;
			window.portTest.ready = true;
		}).catch(err => {
			window.portTest.error = String(err);
		});
		return true;
	})()`
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](setupJS)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`window.portTest && (window.portTest.ready || window.portTest.error !== "")`)); err != nil {
		t.Fatal(err)
	}
	importErr, err := chromedp.Run(ctx, chromedp.Evaluate[string](`window.portTest.error`))
	if err != nil || importErr != "" {
		t.Fatalf("import router-lab-ports.js failed: %q (err=%v)", importErr, err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => { document.querySelector('#router-lab-ports [data-pair]').click(); return true; })()`)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`(() => {
		const ports = document.querySelector('#router-lab-ports');
		const links = ports.querySelector('[data-port-links]');
		return !links.hidden &&
			ports.querySelector('[data-ze1-ssh]').textContent === 'ssh -p 2200 lab@127.0.0.1' &&
			ports.querySelector('[data-ze2-ssh]').textContent === 'ssh -p 2222 lab@127.0.0.1' &&
			links.querySelector('a').href === 'https://127.0.0.1:`+customHTTPS+`/' &&
			window.portTest.received.join('') === 'ping';
	})()`)); err != nil {
		diag, diagErr := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
			const ports = document.querySelector('#router-lab-ports');
			const links = ports.querySelector('[data-port-links]');
			return JSON.stringify({
				status: ports.querySelector('[data-port-status]').textContent,
				linksHidden: links.hidden,
				ze1SSH: ports.querySelector('[data-ze1-ssh]').textContent,
				ze2SSH: ports.querySelector('[data-ze2-ssh]').textContent,
				httpsHref: links.querySelector('a')?.href,
				received: window.portTest.received,
				error: window.portTest.error
			});
		})()`))
		t.Fatalf("COOP/COEP pairing did not connect or forward guest bytes: %v (dom=%s, diagErr=%v)", err, diag, diagErr)
	}
	select {
	case <-pongDone:
	case <-time.After(5 * time.Second):
		mu.Lock()
		gotAck, gotFin, gotPayload := sawAck, sawFin, guestPayload
		mu.Unlock()
		t.Fatalf("timed out waiting for companion to receive guest ack, pong payload, and fin (ack=%v, fin=%v, payload=%q)", gotAck, gotFin, gotPayload)
	}

	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => { document.querySelector('#router-lab-ports [data-pair]').click(); return true; })()`)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`(() => {
		const ports = document.querySelector('#router-lab-ports');
		return ports.querySelector('[data-port-links]').hidden &&
			ports.querySelector('[data-port-status]').textContent.includes('disconnected');
	})()`)); err != nil {
		t.Fatalf("disconnect did not reset port controls: %v", err)
	}
	select {
	case <-disconnectDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for /disconnect POST on user disconnect")
	}

	mu.Lock()
	gotPreflight := sawPreflight
	mu.Unlock()
	if !gotPreflight {
		t.Error("expected CORS OPTIONS preflight from cross-origin isolated page")
	}
}

// sdkWorker is one worker start of the SDK: the starter module, the entry
// module its worker runs, and upstream's inline function that turns a
// worker's code into a Blob URL.
type sdkWorker struct {
	starter string
	entry   string
	inline  string
}

// sdkWorkers lists the three worker starts upstream's build.config.ts
// WORKERS inlines for browsers.
var sdkWorkers = []sdkWorker{
	{starter: "web/worker.mjs", entry: "web-worker-entry.mjs", inline: "inlineWorkerUrl"},
	{starter: "web/cpu.mjs", entry: "web-cpu-entry.mjs", inline: "inlineCpuUrl"},
	{starter: "web/wasi.mjs", entry: "web-wasi-entry.mjs", inline: "inlineWasiUrl"},
}

// workerFromFile matches a worker start that still names an entry file
// beside its starter.
var workerFromFile = regexp.MustCompile(`new URL\(\s*["']\.\.?/[\w./-]*-entry`)

// stubStart is the expression build-browser.mjs writes as the URL of the
// worker: the inline function applied to a module that imports the entry
// module's absolute URL, resolved against the starter's import.meta.url.
func (worker sdkWorker) stubStart() string {
	return worker.inline + "(`import ${JSON.stringify(import.meta.resolve(\"./" + worker.entry + "\"))};`)"
}

// TestBuildBrowserWritesWorkerStubs proves the SDK build starts every worker
// from a Blob stub and copies no kernel.
//
// VALIDATES: build-browser.mjs, run on the vendored upstream tree, writes in
// web/worker.mjs, web/cpu.mjs and web/wasi.mjs a `new Worker(...)` whose URL
// is the starter's inline function applied to a stub importing the entry
// module, leaves no worker started from a file and writes no Wasm file; a
// starter without the worker start, or with it twice, is refused and nothing
// is written.
// PREVENTS: an SDK served from another origin whose workers cannot start,
// because a Worker's own script must be same-origin with the page.
func TestBuildBrowserWritesWorkerStubs(t *testing.T) {
	sdk := buildBrowserSDK(t, filepath.Join(unkernelDirectory(t), "upstream"))
	for _, worker := range sdkWorkers {
		code := readSDKFile(t, sdk, worker.starter)
		start := "new Worker(" + worker.stubStart() + `, { type: "module"`
		if strings.Count(code, start) != 1 {
			t.Errorf("%s does not start its worker once from the stub %s", worker.starter, start)
		}
		if !strings.Contains(code, "export function "+worker.inline+"(") {
			t.Errorf("%s does not define %s, which the stub calls", worker.starter, worker.inline)
		}
		readSDKFile(t, sdk, "web/"+worker.entry)
	}
	if err := filepath.WalkDir(sdk, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, ".wasm") {
			t.Errorf("the SDK build wrote %s: the page passes the kernel image, so no Wasm file belongs in the SDK", path)
		}
		if !strings.HasSuffix(path, ".mjs") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if found := workerFromFile.Find(content); found != nil {
			t.Errorf("%s still starts a worker from a file: %s", path, found)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	for _, refusal := range []struct {
		name, starter, body string
	}{
		{"valid", "", ""},
		{"no worker start", "web/cpu.ts", "export const start = () => new Worker(\"./web-cpu-entry.mjs\");\n"},
		{"two worker starts", "web/worker.ts", fixtureStarter("web-worker-entry") + fixtureStarter("web-worker-entry")},
	} {
		t.Run(refusal.name, func(t *testing.T) {
			source := t.TempDir()
			writeFixture(t, filepath.Join(source, "js", "web.ts"), "export {};\n")
			for _, worker := range sdkWorkers {
				starter := strings.TrimSuffix(worker.starter, ".mjs") + ".ts"
				body := fixtureStarter(strings.TrimSuffix(worker.entry, ".mjs"))
				if starter == refusal.starter {
					body = refusal.body
				}
				writeFixture(t, filepath.Join(source, "js", filepath.FromSlash(starter)), body)
			}
			output := filepath.Join(t.TempDir(), "sdk")
			combined, err := runBuildBrowser(t, source, output)
			if refusal.starter == "" {
				if err != nil {
					t.Fatalf("build-browser.mjs refused a fixture whose starters each start their worker once: %v\n%s", err, combined)
				}
				return
			}
			if err == nil {
				t.Fatalf("build-browser.mjs accepted %s with %s", refusal.starter, refusal.name)
			}
			starter := filepath.Join(source, "js", filepath.FromSlash(refusal.starter))
			if !strings.Contains(string(combined), starter+" must contain") {
				t.Errorf("the refusal does not name %s:\n%s", starter, combined)
			}
			if !strings.Contains(string(combined), "exactly once") {
				t.Errorf("the refusal does not state the exactly-once rule:\n%s", combined)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Errorf("the refused build wrote %s (stat: %v)", output, err)
			}
		})
	}
}

// workerProbeResult is what the probe page records about each worker start.
type workerProbeResult struct {
	Failure       string   `json:"failure"`
	Control       string   `json:"control"`
	KernelMessage string   `json:"kernel-message"`
	KernelErrors  []string `json:"kernel-errors"`
	CPUIsolated   bool     `json:"cpu-isolated"`
	CPUMessage    *struct {
		T   string `json:"t"`
		Msg string `json:"msg"`
	} `json:"cpu-message"`
	CPUErrors  []string `json:"cpu-errors"`
	PageErrors []string `json:"page-errors"`
}

// TestRouterLabWorkersStartFromAnotherOrigin proves the SDK's workers start
// when the SDK comes from a site other than the page's.
//
// VALIDATES: AC-14. A page served with COOP same-origin and COEP
// require-corp imports the SDK, as build-browser.mjs writes it, from a second
// origin that sends only `access-control-allow-origin: *` and a JavaScript
// content type. spawnWebWorker starts the kernel worker, which answers a
// boot; spawnWebCpu, run in a Blob worker the page made as the kernel worker
// is made, starts a nested CPU worker that receives the shared memory and
// answers from runCpu; the threads are cross-origin isolated and no worker
// fires error. A worker started from a file of the second origin fails in
// the same page, so the two servers are two origins.
// PREVENTS: a lab whose kernel or CPU worker cannot start because its script
// is a file of the nightly site.
//
// The nested CPU worker runs in a probe worker, not in the kernel worker:
// only an SMP kernel calls wasm_cpu_start, and the lab's kernel is built
// from kw_defconfig alone, with no SMP. The probe worker is what the kernel
// worker is to the CPU starter: a Blob worker of the page's origin that
// imports web/cpu.mjs from the SDK's origin.
func TestRouterLabWorkersStartFromAnotherOrigin(t *testing.T) {
	sdk := buildBrowserSDK(t, filepath.Join(unkernelDirectory(t), "upstream"))
	files := http.FileServer(http.Dir(sdk))
	sdkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if strings.HasSuffix(r.URL.Path, ".mjs") {
			w.Header().Set("Content-Type", "text/javascript")
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(sdkServer.Close)
	pageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := io.WriteString(w, "<!doctype html><meta charset=\"utf-8\"><title>Worker probe</title>\n"); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(pageServer.Close)

	sdkBase, err := json.Marshal(sdkServer.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	ctx := newRFCBrowser(t)
	if _, err := chromedp.Run(ctx, chromedp.Navigate(pageServer.URL)); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](workerProbe+"("+string(sdkBase)+")")); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`window.workerProbe.done === true`)); err != nil {
		t.Fatalf("the worker probe did not finish: %v", err)
	}
	recorded, err := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify(window.workerProbe)`))
	if err != nil {
		t.Fatal(err)
	}
	var probe workerProbeResult
	if err := json.Unmarshal([]byte(recorded), &probe); err != nil {
		t.Fatalf("read the worker probe %s: %v", recorded, err)
	}
	checkWorkerProbe(t, &probe)
}

// checkWorkerProbe judges what the probe page recorded.
func checkWorkerProbe(t *testing.T, probe *workerProbeResult) {
	t.Helper()
	if probe.Failure != "" {
		t.Fatalf("the worker probe failed: %s", probe.Failure)
	}
	if probe.Control == "ran" {
		t.Fatal("a worker started from a file of the SDK's server ran, so the page and the SDK share an origin and this test proves nothing")
	}
	if probe.KernelMessage == "" {
		t.Errorf("the kernel worker sent no message: errors %q", probe.KernelErrors)
	}
	if len(probe.KernelErrors) != 0 {
		t.Errorf("the kernel worker raised errors: %q", probe.KernelErrors)
	}
	if !probe.CPUIsolated {
		t.Error("the Blob worker that starts the CPU worker is not cross-origin isolated")
	}
	if len(probe.CPUErrors) != 0 {
		t.Errorf("the CPU worker raised errors: %q", probe.CPUErrors)
	}
	if len(probe.PageErrors) != 0 {
		t.Errorf("the page reported uncaught errors: %q", probe.PageErrors)
	}
	if probe.CPUMessage == nil {
		t.Fatal("the CPU worker sent no message")
	}
	if probe.CPUMessage.T != "fatal" {
		t.Errorf("the CPU worker answered %q, want runCpu's fatal for an init with no kernel", probe.CPUMessage.T)
	}
	if !strings.HasPrefix(probe.CPUMessage.Msg, "CPU 1: ") {
		t.Errorf("the CPU worker answered %q, want runCpu's report for CPU 1", probe.CPUMessage.Msg)
	}
}

// workerProbe is called with the SDK's base URL. It records into
// window.workerProbe how each worker start went, and sets done last.
const workerProbe = `(sdk => {
	const probe = window.workerProbe = {done: false, failure: '', 'kernel-errors': [], 'cpu-errors': [], 'page-errors': []};
	addEventListener('error', event => probe['page-errors'].push(String(event.message)));
	addEventListener('unhandledrejection', event => probe['page-errors'].push(String(event.reason)));
	const within = (what, promise) => Promise.race([promise, new Promise((_, reject) =>
		setTimeout(() => reject(new Error(what + ' did not answer within 15 seconds')), 15000))]);
	(async () => {
		if (crossOriginIsolated !== true) throw new Error('the page is not cross-origin isolated');
		const module = new WebAssembly.Module(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0]));
		const memory = new WebAssembly.Memory({initial: 1, maximum: 1, shared: true});
		const cpuInit = {cpu: 1, idle: 0n, module, memory, cpus: 2, initFlag: 0, irqWord0: 0};
		probe.control = await within('a worker started from a file of the SDK origin', new Promise(resolve => {
			try {
				const direct = new Worker(sdk + 'web/web-cpu-entry.mjs', {type: 'module'});
				direct.addEventListener('error', event => { event.preventDefault(); resolve('error'); }, {once: true});
				direct.addEventListener('message', () => resolve('ran'), {once: true});
				direct.postMessage(cpuInit);
			} catch (err) {
				resolve('refused');
			}
		}));
		const web = await import(sdk + 'web.mjs');
		if (typeof web.createKernel !== 'function') throw new Error('web.mjs exports no createKernel');
		const {spawnWebWorker} = await import(sdk + 'web/worker.mjs');
		const kernel = spawnWebWorker();
		probe['kernel-message'] = await within('the kernel worker', new Promise(resolve => {
			kernel.listen({
				message: message => resolve(String(message.t)),
				error: err => { probe['kernel-errors'].push(String(err.message)); resolve(''); },
			});
			kernel.post({t: 'boot', spec: {kernel: module, initrd: null, memoryMiB: 16, statsIntervalMs: 1000}});
		}));
		const cpuHost = 'import {spawnWebCpu} from ' + JSON.stringify(sdk + 'web/cpu.mjs') + ';\n' +
			'onmessage = ({data}) => {\n' +
			'	const answer = {isolated: crossOriginIsolated === true, errors: []};\n' +
			'	spawnWebCpu(data).listen({\n' +
			'		message: message => { answer.message = message; postMessage(answer); },\n' +
			'		error: err => { answer.errors.push(String(err.message)); postMessage(answer); },\n' +
			'	});\n' +
			'};\n';
		const host = new Worker(URL.createObjectURL(new Blob([cpuHost], {type: 'text/javascript'})), {type: 'module', name: 'cpu-host'});
		const answer = await within('the nested CPU worker', new Promise(resolve => {
			host.addEventListener('message', event => resolve(event.data), {once: true});
			host.addEventListener('error', event => {
				event.preventDefault();
				resolve({errors: ['the worker that starts the CPU worker failed: ' + (event.message || 'its script did not load')]});
			}, {once: true});
			host.postMessage(cpuInit);
		}));
		probe['cpu-isolated'] = answer.isolated === true;
		probe['cpu-message'] = answer.message || null;
		probe['cpu-errors'] = answer.errors || [];
	})().catch(err => { probe.failure = String((err && err.stack) || err); }).finally(() => { probe.done = true; });
	return true;
})`

// unkernelDirectory is third_party/unkernel in this checkout.
func unkernelDirectory(t *testing.T) string {
	t.Helper()
	repository, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(repository, "third_party", "unkernel")
}

// buildBrowserSDK runs build-browser.mjs on an unkernel source tree into a
// new directory and returns that directory.
func buildBrowserSDK(t *testing.T, source string) string {
	t.Helper()
	output := filepath.Join(t.TempDir(), "sdk")
	combined, err := runBuildBrowser(t, source, output)
	if err != nil {
		t.Fatalf("node build-browser.mjs %s %s failed: %v\n%s\nThe build needs Node.js 24 or later "+
			"(third_party/unkernel/README.md, \"Build machine\").", source, output, err, combined)
	}
	return output
}

// runBuildBrowser runs build-browser.mjs and returns its combined output.
func runBuildBrowser(t *testing.T, source, output string) ([]byte, error) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is not on PATH: build-browser.mjs runs under Node.js 24 or later "+
			"(third_party/unkernel/README.md, \"Build machine\"); install it and run the test again: %v", err)
	}
	script := filepath.Join(unkernelDirectory(t), "build-browser.mjs")
	return exec.CommandContext(t.Context(), node, script, source, output).CombinedOutput()
}

// fixtureStarter is a starter module body that starts the named entry's
// worker the way upstream's starters do.
func fixtureStarter(entry string) string {
	return "export const start = () => new Worker(new URL(\"./" + entry + ".ts\", import.meta.url), { type: \"module\" });\n"
}

func readSDKFile(t *testing.T, sdk, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(sdk, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("the SDK build wrote no %s: %v", name, err)
	}
	return string(content)
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
