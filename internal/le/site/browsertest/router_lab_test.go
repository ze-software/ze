// Design: website/AI.md -- visitors start the router in the 16:10 homepage hero.
package browsertest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestHomepageRouterLabStartsOnClick observes requests from the published
// controls. A tiny SDK answers the import so a layout test boots no kernel.
func TestHomepageRouterLabStartsOnClick(t *testing.T) {
	paths := renderedBrowserSite(t)
	stageHomeRecordings(t, paths)
	runtime := filepath.Join(paths.Output, "assets", "router-lab")
	if err := os.MkdirAll(runtime, 0o755); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(runtime, "unkernel.wasm")
	if err := os.WriteFile(image, []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(image, 1_500_000); err != nil {
		t.Fatal(err)
	}
	const digest = "04e0240f65ec50d0e4b15ced8fc824382cdd9591abd2ae648d65bd089f9ee8fb"
	const manifest = `{"imageBytes":1500000,"kernelBytes":500000,"filesystemBytes":1000000,"zeBytes":2700000,"baseArchiveBytes":320000,"configBytes":2400,"sha256":"` + digest + `"}`
	if err := os.WriteFile(filepath.Join(runtime, "image-sizes.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	const sdk = `export function createKernel(options) {
		if (options.kernel !== new URL("./unkernel.wasm?v=` + digest + `", import.meta.url).href) throw new Error("incorrect image URL");
		if (options.cpus !== 1 || options.memoryMiB !== 384) throw new Error("incorrect VM allocation");
		if (window.routerFixture) return window.routerFixture();
		throw new Error("fixture kernel unavailable");
	}`
	if err := os.WriteFile(filepath.Join(runtime, "web.mjs"), []byte(sdk), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"xterm.mjs", "addon-fit.mjs", "xterm.css"} {
		asset := filepath.Join("assets", "vendor", "xterm", name)
		copyBrowserInput(t, filepath.Join(paths.Source, asset), filepath.Join(paths.Output, asset))
	}
	renderBrowserProducer(t, paths, "home")
	var requests atomic.Int32
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir(paths.Output)))
	mux.HandleFunc("/assets/router-lab/", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/assets/router-lab/web.mjs" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		if _, err := io.WriteString(w, sdk); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	ctx := newRFCBrowser(t)
	for _, width := range []int64{1440, 390, 320} {
		if _, err := chromedp.Run(ctx, chromedp.EmulateViewport(width, 900)); err != nil {
			t.Fatal(err)
		}
		if _, err := chromedp.Run(ctx, chromedp.Navigate(server.URL)); err != nil {
			t.Fatal(err)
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
		    const browserKey = sizes.querySelector('dt.router-lab-size-browser');
		    const legendFits = !sizes.open ||
		        browserKey.nextElementSibling.getBoundingClientRect().bottom <= sizes.getBoundingClientRect().bottom + 1;
		    const imageSize = document.createRange();
		    imageSize.selectNodeContents(download);
		    const before = introduction.getBoundingClientRect();
		    const after = explanation.getBoundingClientRect();
		    return centered && fixed && legendFits && frame.width > 0 && Math.abs(frame.width * 10 / 16 - frame.height) < 1 &&
		        ports.hidden && ports.querySelector('a[download]').getAttribute('href') === 'assets/ze-lab-ports.py' &&
		        ports.querySelector('[data-port-links]').hidden &&
		        ports.querySelector('[data-ze1-port]').value === '2200' && ports.querySelector('[data-ze2-port]').value === '2222' &&
		        ports.querySelector('[data-port-links] a').href === 'https://127.0.0.1:8443/' &&
		        download.getBoundingClientRect().height > 0 && download.textContent === 'About 1.85 MB to download' &&
		        download.innerText.split('\n').length === 1 && imageSize.getClientRects().length === 1 &&
		        sizes.open === (innerWidth > 600) && sizes.getBoundingClientRect().bottom <= frame.bottom + 1 &&
		        (!sizes.open || sizes.innerText.includes('Ze configurations')) &&
		        before.height > 0 && before.bottom <= frame.top + 1 && introduction.textContent.includes('Ze1 and Ze2 as separate processes in one VM') && introduction.textContent.includes('opens Ze1’s CLI') &&
		        after.height > 0 && after.top >= frame.bottom - 1 && explanation.textContent.includes('return to the Linux shell') &&
		        ['show bgp peer list', 'show bgp rib | received', '198.51.100.0/24', 'exit'].every(command =>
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
		for _, tab := range []struct{ name, content string }{
			{"network", "127.0.0.1:2200"}, {"peers", "show bgp peer 127.0.0.2 detail"},
			{"routes", "show bgp rib | advertised"}, {"access", "127.0.0.1:2222"}, {"host", "vm.connect(2200)"},
		} {
			if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS("#lab-tab-"+tab.name))); err != nil {
				t.Fatal(err)
			}
			active, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
				const active = document.querySelector('#hero-lab-explanation [role=tab][aria-selected=true]');
				const panels = document.querySelectorAll('#hero-lab-explanation [role=tabpanel]:not([hidden])');
				return active.id === 'lab-tab-`+tab.name+`' && panels.length === 1 &&
					panels[0].id === active.getAttribute('aria-controls') &&
					panels[0].innerText.includes('`+tab.content+`');
			})()`))
			if err != nil || !active {
				t.Fatalf("lab tab %s at width %d: active=%v, err=%v", tab.name, width, active, err)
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
		if n := requests.Load(); n != 0 {
			t.Fatalf("homepage fetched %d runtime assets before Start", n)
		}
	}
	if _, err := chromedp.Run(ctx, chromedp.Click(chromedp.CSS("#router-lab-start"))); err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('#router-lab-status').textContent.includes('fixture kernel unavailable') && document.querySelector('#router-lab-stop').textContent === 'Restart lab'`)); err != nil {
		t.Fatal(err)
	}
	if n := requests.Load(); n != 1 {
		t.Fatalf("Start fetched %d assets, want the browser SDK entry", n)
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
			{"", "liveLab.writes.map(w => w.text).join('') === 'show bgp peer list\\r' && liveLab.writes.every(w => w.key.endsWith(':2200'))"},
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
				if _, err := chromedp.Run(ctx, chromedp.KeyEvent("show bgp peer list\r")); err != nil {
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
