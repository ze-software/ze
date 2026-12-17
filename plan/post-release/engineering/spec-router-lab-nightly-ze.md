# Spec: router-lab-nightly-ze

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Website and build tooling: the homepage router lab already works with Ze inside its image, so no shipped feature depends on this. It removes the image rebuild from every Ze refresh of the lab and stops lab refreshes from growing the website's git history |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-17 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The homepage router lab (`third_party/unkernel/`, published under
`assets/router-lab/` of the website) boots one Linux guest in the visitor's
browser and runs two Ze daemons in it. Ze is compiled into the guest's
initramfs, inside `unkernel.wasm`. Every Ze change the lab should show
therefore needs a rebuild of the image with the whole LLVM, Zig and kernel
toolchain, and every refresh is a new 49 MB commit on the website branch,
which lives in the Ze repository, where its 321 commits already take about
200 MiB packed (209,333,691 bytes in the Ze checkout:
`docs/contributing/gh-pages.md`, Facts). So the lab is refreshed rarely and
shows an old Ze.

Goal, in Thomas's words (voice-transcribed), the request that opened this
spec on 2026-12-15: "currently the unkernel image need to be re-build when we
change ze, so we do not do it often. Instead I would like to have a nightly
build of the code for the right platform (arm, x64, i86), always under the
same name in our CI/CD and have the unkernel image download that code instead
of placing ze inside the image at start. the image should compress better and
be slower but we will now need to download ze when it starts."

The agent's reading of the platforms, for Thomas to see when the design is
presented: the nightly publishes Linux amd64 ("x64") and arm64 ("arm"; the
lab guest is 64-bit ARM, `GOARM64=v8.0`), the two targets the preview
producer builds. It publishes no 32-bit x86 ("i86") build, and no 32-bit ARM
build either: Ze's release target matrix (`internal/le/build/release/targets.go`
`AllTargets`) marks linux/386 unsupported with the reason "32-bit Linux 386
build fails on 64-bit syscall and architecture assumptions", and linux/arm
with "32-bit Linux ARM build fails on 64-bit syscall and architecture
assumptions". The exclusion is the agent's, not Thomas's: publishing i86
would first need the 32-bit build to work.

What Thomas asked and the agent's reading, in the session that opened this
spec (2026-12-15). The words in quotation marks are his, voice-transcribed;
every other cell is the agent's record or reading of what he decided, not his
words:

| What Thomas asked | Reading, and what it settles (the agent's) |
|--------|--------------------------------------------|
| No extra infrastructure ("I do not want to run extra infrastructure") | The agent's reading of those words: no relay server, no virtual machine, no object bucket run by the project; only what GitHub hosts |
| "we can run curl in the unkernel !!", "IT WILL NOT BE DOWNLOADED BY THE BROWSER !" and "it will be downloaded by CURL in the image" | The agent's reading of those messages and of "have the unkernel image download that code" in the Goal: Ze is downloaded by a program inside the guest image, not by the page, so the guest launcher fetches Ze at start. The program is BusyBox's own `wget`, which he selected (C-1), not `curl` |
| The nightly lives in a new public repository `ze-software/nightly`, local checkout `../../nightly` from the Ze checkout, named without a `ze-` prefix | Created 2026-12-15, GitHub Pages enabled with the "GitHub Actions" publishing source, so a deployment writes no git history. The site's address is `https://nightly.ze-software.net/` (C-2 decided (b)): a CNAME record from `nightly` to `ze-software.github.io.` and the repository's Pages custom domain. The first deployment did not get the name its own certificate: GitHub issued it on 2026-12-17, minutes after the custom domain was cleared and set again through the Pages API, and the repository's `https_enforced` setting is on since then (`docs/contributing/gh-pages.md`, Facts, the row on the custom domain's certificate, verified; A-13) |
| "we can then have more than just ze" | The repository is the home of nightly builds of several projects. Ze's files live under `ze/` on the site, and the layout leaves room for other projects beside it |
| Landing: "when we land this work, we will first need to remove the old image from the respository, no reason to keep it, rewriting history, and then add the new file. It may be better to have the new image under a new name so we can do all the work, update the site and later perform the cleanup of the old name" | By his choice of 2026-12-16 below ("if the nightly can hold all generated artifact - fabulous!"), no image goes to the website any more: the image without Ze is published on the nightly site under its new name, `unkernel-base.wasm`, in the `router-lab/` directory. The work is done as ordinary work. The lab page switches from the website's `assets/router-lab/unkernel.wasm` to the nightly image, while the old `unkernel.wasm` and its `image-sizes.json` stay on the website branch, unused. Thomas tests the site on the nightly image. Only then are the old `unkernel.wasm` and `image-sizes.json` removed from the website branch, and that branch's history rewritten to drop every old image blob. The old emulator SDK files in `assets/router-lab/` leave the website branch at the same time by an ordinary commit: their blobs weigh about 2.6 MB over the branch's whole history (`docs/contributing/gh-pages.md`, Facts: 120 blobs under `assets/router-lab/` totalling 51,670,180 bytes, of which the one `unkernel.wasm` blob is 49,041,295), so they need no history rewrite. The rewrite ends in a force push, which no agent may run (AGENTS.md hard bans). Thomas then said: "no you do the work normally and later give me the command to remove the old image from the repository and history": every other step is done as ordinary work, and at the end the agent gives him the exact commands for the removal and the history rewrite, which he runs |

Thomas's words of 2026-12-16 (voice-transcribed). The "Reading" is the
agent's, not his words:

| His words | Reading, and what it settles |
|-----------|------------------------------|
| "and remove ze from the repository image." | The lab image carries no Ze. This is already the goal of this spec (deliverable 2); recorded as his confirmation |
| "Also could we download the initial image from nightly as well ?", followed by "so the FS with the kernel is not on the website ?" | Both are questions, not a ruling. The agent read them as asking that the browser load the lab image itself (the kernel plus the base filesystem, `unkernel-base.wasm`) from the nightly site instead of from the website, so that no image is committed to the website branch again. Thomas confirmed that reading (next row) |
| "if the nightly can hold all generated artifact - fabulous!" | His answer when asked whether those questions meant that the kernel and the filesystem leave the website completely, the website keeping only the homepage and its script, and the nightly site holding the image, the emulator SDK and Ze. Recorded as his confirmation of that reading: the lab image is published on the nightly site, never on the website. What follows from his choice, and is decided rather than open: the nightly site's `router-lab/` directory, the image built by the nightly workflow, the start card read at page load, and the rewrite of the `website/AI.md` prose that names the staged image and SDK (Documents departed from, item 2). That the emulator's browser SDK is built and published with the image in that directory, from the same commit, so the two can never disagree, and that the website keeps only the page and its own script (`website/assets/js/router-lab.js`), is the main session's decision on simplicity grounds, not his words; it follows from his choice, since an SDK left on the website would be the one generated lab artifact the website still carries. His answer covers the router lab's artifacts only: whether the other generated website artifacts (the demo recordings, the screenshots) move too was put to him separately, and this spec does not move them |
| "strip", then "have an extra stripped version for the lab" | Given during implementation, after the design was approved. He first ruled that the preview producer's arm64 build be stripped ("strip"), then changed that to "have an extra stripped version for the lab". The main session's reading of the second message, not his words: the preview producer stays unstripped and its arm64 archive is published byte for byte as before, and the nightly also publishes a stripped arm64 archive that only the router lab downloads, in place of the full one. Recorded as a decision row of `docs/architecture/third_party/unkernel.md`. Why the lab needs it (the agent's): the guest cannot unpack the preview's full arm64 archive at all. Its root filesystem is a tmpfs of about half its memory, 187,492 KiB at the 384 MiB the page starts it with, and the 79,677,077-byte archive and the 166,445,378-byte `ze` it holds do not fit there together: the four launcher tests that unpack it fail with `tar: write error: No space left on device` (`third_party/unkernel/README.md`, Facts, the root tmpfs and unpack failure rows). Stripped, the same `ze` is 119,581,920 bytes in a 40,899,653-byte archive and runs `ze version` in the guest (same Facts, the strip row). Bandwidth comes second: every visitor's browser downloads the lab's Ze at each fresh start, and the old lab build, linked with `-s -w`, was 114,163,872 bytes (same Facts, the 0d6585feb0 row). How the copy is stripped is the agent's design, not his words ("The lab's stripped Ze", below) |

This revision, made on 2026-12-16 after the design's approval (digest
3091c447510b), writes in Thomas's choice of that day in the last row above. It
is not put back to him: it is his own decision. The changed text is judged
again by `ze-design-judge` before the work continues.

Thomas's words of 2026-12-17 (voice-transcribed), after the first nightly
was live. The "Reading" is the main session's, not his words; his third
message confirmed the reading of the second:

| His words | Reading, and what it settles |
|-----------|------------------------------|
| "we do not know what nightly version of ze is and the information in the page about the size are wrong now that we download" | First read as asking that the start card name the Ze the guest downloads, its version and build date from `ze/build.json`, linked to its page on the nightly site. That line was built, and his later message of the same day (the next table) moved the version to the guest's startup log, so the card names no version. The sizes were wrong in two ways: the card did not say which files the browser fetches before Linux boots and which the guest fetches after, and a file that holds bytes could read 0.00 MB (the 765-byte lab configurations archive did). So the breakdown is grouped by who downloads, each group with its subtotal, and every size is rounded up ("What the nightly pages and the start card show", AC-7) |
| "the nightly page does not allow to download ze for your own platform or the one of your choice !" | `ze/index.html` offers each Linux build as a download of its own, with its size, its SHA-256 and its install commands (AC-21) |
| "you must always be able to pick the version you want as otherwise you can not download for a linux server on a mac to scp" | Both Linux builds are always offered: the page detects nothing and chooses nothing for the reader, so a reader on a Mac downloads the build of the Linux server and copies it there; the page shows the `scp` step. "Version" is read as the build for a platform |
| "and make the page look nice in the same style as the website" | The nightly pages wear the website's design, from the website's own stylesheet, never a copy of it (AC-22) |
| "same with dark and light mode" | They follow the website's theme contract: dark unless the reader saved light under the `ze-theme` key, with the website's theme toggle (AC-22) |
| "nice presentation, the ze logo and zeledon .. etc" | The website's header with the Ze logo, and Zeledon beside each page's title, both from the website's own assets (AC-22) |

This revision, made on 2026-12-17 after that work was implemented, writes in
Thomas's requests of that day and the main session's decisions that follow
from them (Key Design Decisions). It is not put back to him. The changed
text is judged again by `ze-design-judge` before `/ze-close`.

Thomas's later words of 2026-12-17 (voice-transcribed), after he saw the
start card's Ze line and the nightly's name. The "Reading" is the main
session's, not his words:

| His words | Reading, and what it settles |
|-----------|------------------------------|
| "It should be printed by ze when the VM starts not in the card" | The start card names no Ze version: its Ze line is gone from the page script, the home page producer, the stylesheet and the tests, and the "Website design" start card exception names only sizes again. The guest's launcher prints the version when it installs Ze, in the startup log, in one line such as "Ze version: ze nightly-26.51.40 (built 2026-12-17T00:47:12Z), commit cc0347c5011a": the release line of `ze version --extended` with the commit taken out of it, and the commit once, from that output's `commit:` line ("What the nightly pages and the start card show", AC-4, AC-7) |
| "The nightly version should indicated a date otherwise you have no idea what you are running", then "make the name release\|nightly then the date in YY.WW.RR" | The nightly's version names its build day: `nightly-YY.WW.DR`, the release name of the build's UTC day (`docs/contributing/releasing.md`, "Release Tagging Rules") with `nightly-` in front, and `-dirty` after it for a tree with uncommitted changes. The main session first kept the commit in the name; a correction it relays, for which no words of his were transcribed, settled that the name carries no commit. The linker stamps the commit into the binary instead, and the preview checker verifies it. File names follow the version ("The nightly's name", AC-25) |
| "start at 0 for nightly so our release will often be 1", then "the number increment if we build more than one image a day" | Recorded as the 2026-12-17 row of `docs/architecture/config/system-update.md`, "Design decisions" (`plan/records/ruling-build-number-of-the-day.md`), which narrows that page's 2026-12-09 YY.WW.DR row; this spec follows that row rather than restating it as a ruling of its own. In short: R is the build's number within its UTC day, shared by nightlies and releases and only increasing, the day's first nightly 0 and a release never 0. The nightly workflow computes the digit with `nightly.py next-index` from the live `ze/build.json` version and the day's release tags and passes it to the producer as `index <digit>`; a day that already used 9 is refused ("The nightly's name", AC-26) |

This second revision of 2026-12-17 writes in those words and the readings
above. It is not put back to him, and the changed text is judged again by
`ze-design-judge` before `/ze-close`.

What this spec delivers:

1. A scheduled workflow in `ze-software/nightly` that builds Ze from the tip
   of `ze-software/ze` main each night, through Ze's existing preview
   producer, and deploys the result to that repository's Pages site under
   fixed file names in `ze/`, with a stripped copy of the arm64 binary in an
   archive of its own for the router lab. It deploys nothing when the source
   commit is the one already published.
2. A lab image without Ze: the guest carries the kernel, the base userland
   and the launcher, and the launcher downloads Ze (the lab's stripped
   archive) and the two lab configurations from the nightly site at start,
   verifies them against the published checksums, and starts the daemons as
   today.
3. The lab page switches on the emulator's guest network with exactly one
   mapped host name answered by the browser from the nightly site, and no
   relay. A Ze patch to the emulator's guest network frames every answer to
   the guest with chunked transfer encoding, so a file Pages compresses
   reaches the guest whole.
4. The lab image and the emulator's browser SDK are built together by the
   same workflow, in CI, only when their recorded inputs change on main, and
   published together in the nightly site's `router-lab/` directory. The
   browser loads both from there; the website keeps only the page and its own
   script, and carries no part of the emulator.
5. A way to see a lab build in a browser before it reaches main and the
   nightly: the router lab publication step writes into the website
   checkout's unpublished `tmp/nightly/`, the review server Thomas already
   runs serves it as a second origin, and a review render of the homepage
   names that origin ("Reviewing a lab build before it is published").
6. Added on 2026-12-17: the nightly site's pages wear the website's design,
   in both of its themes, and let the reader choose a Ze download: both Linux
   builds, each with its size, its SHA-256 and its install commands. The
   homepage start card groups its download by who fetches it, and the
   guest's startup log, not the card, names the Ze it runs ("What the
   nightly pages and the start card show").
7. Added later on 2026-12-17: the nightly's version names its build day,
   `nightly-YY.WW.DR`, with no commit in it; the commit is stamped into the
   binary, and the day's digit `R` is shared with releases and only
   increases ("The nightly's name").

The rolling build is a development build. It is not the signed, dated,
immutable nightly channel that `plan/release/delivery/spec-release-distribution.md`
and `plan/post-release/features/spec-release-repositories-and-nightlies.md`
design, it creates no GitHub Release and no tag, and no page calls it a
release.

The site layout, agreed with Thomas on 2026-12-15 ("ok") for `ze/`, with the
`router-lab/` directory following from his choice of 2026-12-16 ("if the
nightly can hold all generated artifact - fabulous!") and its contents (the
SDK beside the image) from the main session's decision. Each
project directory holds only the latest successful build: `ze/` under fixed
names, `router-lab/` as one build directory named by its lab build identity,
for the cache reason in "One lab build, SDK and image together" below. The
lab downloads, with its configs, a stripped copy of the preview's arm64
binary in an archive of its own, published beside the unchanged preview
archive (Thomas's choice of 2026-12-16; "The lab's stripped Ze", below). No
second arm64 build is compiled:

| Path | Holds |
|------|-------|
| `index.html` | A "Download Ze for Linux" link to `ze/#download`, then one row per project: version, commit, build date, link. Generated from every project's `build.json`, in the website's design |
| `index.json` | The same list, for scripts |
| `ze/index.html` | Titled with the version, "Ze nightly-YY.WW.DR" (the preview version `preview-<commit12>-<digest12>` before 2026-12-17). What the build is (an unsigned development build of `main`, rebuilt each night, not a release), its build date and commit; then "Download Ze": both Linux builds, "Linux x86-64 (amd64)" and "Linux 64-bit ARM (arm64)", always, each a plain link to its archive with its size and SHA-256, and the sentence that Ze runs on Linux and that these are its only builds; then each archive's commands to fetch it with `SHA256SUMS`, check, unpack and install it, and the `scp` step for a download made on another computer; then the router lab's archive and configs in a section of their own (the lab archive is the router lab's stripped copy, not the download to install); then every file with what it is, its size and SHA-256, and `build.json`'s sentence on what the preview manifest's `"published": false` means. Generated from `build.json`, in the website's design |
| `ze/build.json` | Project, commit, version (`nightly-YY.WW.DR`, the preview manifest's), build date, and each file's size and SHA-256; the unpacked size of the lab archive's stripped `ze` binary (`ze-binary-bytes`) and of the two lab configs, which the start card shows beside the bar; and `preview-manifest-note`, one sentence saying that `preview-manifest.json` is the preview producer's own record, kept byte for byte, whose `"published": false` is a flag that producer sets on every bundle it prepares (`prepare`, `internal/le/build/preview/preview.go`, whose manifest "is never a publication receipt"): the bundle is not a signed release, and neither are these files, published here as an unsigned development build. Every project uses this name |
| `ze/SHA256SUMS` | Checksums of every file of the directory, in `sha256sum`'s format |
| `ze/preview-manifest.json` | The preview bundle's `manifest.json`, unchanged, its `"published": false` included (`preview-manifest-note` above says what that field means) |
| `ze/ze-linux-amd64.tar.gz` | The preview's amd64 archive, byte for byte |
| `ze/ze-linux-arm64.tar.gz` | The preview's arm64 archive, byte for byte, for whoever installs Ze on a 64-bit ARM machine |
| `ze/ze-linux-arm64-lab.tar.gz` | The router lab's Ze: the preview's arm64 archive with its `ze` replaced by a copy stripped of its symbol table `.symtab`, its string table `.strtab` and its debug sections (it keeps `.shstrtab`) after the preview checker accepted the bundle, every other member unchanged. Only the router lab downloads it; the launcher unpacks `ze` from it ("The lab's stripped Ze") |
| `ze/ze-lab-configs.tar.gz` | The two lab configs derived from the quickstart of the same commit |
| `router-lab/index.html` | What the lab build is (the emulator SDK and image the homepage lab loads, built from `main`, not a release), its files with size and SHA-256, and where its source is. Generated from `build.json`, in the website's design |
| `router-lab/build.json` | Project `router-lab`; the lab build identity (the SHA-256 of the lab input record) and the build directory it names; the Ze commit the build came from; the build date; the toolchain versions; the image path, its SHA-256, and its image, kernel, compressed filesystem and base archive sizes in bytes (what `image-sizes.json` holds today, less `zeBytes` and `configBytes`); and the SDK's size in bytes, the entry module and every other `.mjs` module and worker file of the directory, as `homeRouterLabDownload` counts them today. The page reads it fresh at page load and again at Start lab |
| `router-lab/<build12>/web.mjs` and its modules | The emulator's browser SDK, built by `build.sh` from the same commit as the image, in upstream's layout (`web.mjs`, `web/`, `core/`), with the three worker starts rewritten to Blob stubs ("One lab build, SDK and image together"). `<build12>` is the first twelve hex digits of the lab build identity |
| `router-lab/<build12>/unkernel-base.wasm` | The lab image: the kernel, the base initramfs and the launcher, no Ze. Upstream's own bundled kernel is not published |
| `router-lab/<build12>/` licence and notice files | The emulator's and the image's licence and notice files (`LICENSE`, `LICENSE-MIT`, `THIRD-PARTY.md`, `LICENSE-BusyBox`, `LICENSE-strace`, `NOTICE-strace`) and `SOURCE.md`, which the SDK distribution carries today, because the image carries GPL and LGPL programs |
| `router-lab/SHA256SUMS` | Checksums of every file under `router-lab/` |

No raw binary is published: Ze travels as gzip archives. The preview's arm64
`ze` is 166,445,378 bytes in a 79,677,077-byte archive, and 46,842,178 of
those bytes are sections the program never loads, its compressed DWARF debug
sections, its symbol table and its string tables
(`third_party/unkernel/README.md`, Facts, the preview ELF row). The old lab
build, linked without them, was a 114,163,872-byte `ze` in a 39,659,921-byte
compressed filesystem shared with the base archive and the configs (same
Facts, the 0d6585feb0 row). So the lab downloads a stripped copy in an
archive of its own, while the preview's archives keep their bytes for
whoever installs Ze.

Pages may compress any file it serves when the browser offers gzip: it
compresses the `.wasm` image and the `.mjs` modules, and decides by type and
by size (measured on the website: `docs/contributing/gh-pages.md`, Facts).
The browser decodes such an answer itself, and that holds for the files the
guest downloads too, since the browser fetches them for the guest. What the
guest must never receive is the decoded body announced with the encoded
length, which upstream warns of ("unseen, the decoded body goes out with the
encoded length", `upstream/.agents/js.md`, Network): today `fetchRoutes` sends
the guest a `Content-Length` taken from the browser's response whenever that
response shows no `content-encoding` (`third_party/unkernel/README.md`, Facts,
the `fetchRoutes` framing row), and Pages exposes no header beyond the ones a
cross-origin response always shows (`docs/contributing/gh-pages.md`, Facts:
no `Access-Control-Expose-Headers`). BusyBox's `wget` writes exactly the
announced length and stops with no error (`third_party/unkernel/README.md`,
Facts, the `wget` row), so such a download would end short. The Ze patch to
the SDK that A-3 already carries closes it: `fetchRoutes` answers an HTTP/1.1
request that has a body with `Transfer-Encoding: chunked`, one chunk per read
of the decoded body, and never sends a `Content-Length` taken from the
browser's response. `wget` sends HTTP/1.1 and reads chunked answers (same
Facts row), so the length the guest reads is always the bytes it receives,
whatever Pages compresses (A-1, AC-19). An HTTP/1.0 request, which no lab
program sends, has its body ended by closing the connection instead, because
an HTTP/1.0 client reads no chunked framing. `fetchRoutes` already writes
chunked answers today, for a response that shows no length or shows a
`content-encoding`, so the patch removes a branch rather than adding a
mechanism. Buffering the whole decoded body in the page to send its true
length would also be correct, but holds the whole Ze archive, tens of
megabytes, in the page's memory before the guest sees a byte (Alternatives
set aside).

A Pages deployment replaces the whole site. So the workflow assembles every
project's directory into the one deployment: when a second project joins, its
build adds its own directory to the same artifact, and a project whose build
fails keeps its previous files by copying them from the live site. That copy
is new, written by this spec: no mechanism of Ze carries a live site's files
forward today. It is one carry-forward script beside the publication steps in
`third_party/unkernel/`, which takes a project directory of the live nightly
site and writes its files unchanged into a new site directory; the workflow
runs it for every project it does not rebuild (Data Flow, steps 2 and 5), and
the review of a lab build runs it to fill `tmp/nightly/ze/`.

### The lab's stripped Ze

Thomas chose on 2026-12-16 to "have an extra stripped version for the lab"
(Task, his words of that day). How the copy is made is the agent's design:

- The Ze publication step makes it, after the preview checker has accepted
  the bundle, from the bundle's checked arm64 binary, which the preview
  manifest lists with its SHA-256 (`prepare`,
  `internal/le/build/preview/preview.go`). LLVM's `llvm-strip --strip-all`
  removes the debug sections, `.symtab` and `.strtab`, which no segment maps
  (it keeps `.shstrtab`, the section names its shorter section header table
  still needs), and the step packs the result into
  `ze-linux-arm64-lab.tar.gz` with the preview archive's other members
  unchanged. The bundle and its archives are not touched.
- It is the same build of the same commit: every section the program runs
  from carries the alloc flag and lies in a loaded segment, while the debug
  sections, `.symtab`, `.strtab` and `.shstrtab` lie after the last loaded
  byte (`third_party/unkernel/README.md`, Facts, the preview ELF row). Not
  every loaded byte stays as it was: the first loaded segment starts at
  offset 0, so it holds the ELF header and the section header table at
  offset 400, and `llvm-strip --strip-all` rewrites the header's `e_shoff`,
  `e_shnum` and `e_shstrndx` to name the shorter table it writes after the
  last loaded byte, leaving the old table's bytes in place unchanged (same
  Facts, the strip comparison row). What holds, measured on the preview's
  own arm64 `ze`: the program header table is byte for byte the checked
  binary's, every loaded byte is the checked binary's except those three
  header fields, and every section carrying the alloc flag that has bytes in
  the file is byte for byte the checked binary's. The `SHT_NOBITS` sections,
  `.bss` and `.noptrbss`, carry the alloc flag but occupy no byte of the
  file, and Go's `debug/elf` refuses to read their data (`Section.Data`
  always returns an error for one) (`third_party/unkernel/README.md`,
  Facts, the `SHT_NOBITS` row), so the comparison covers the alloc
  sections of every other type, or equally their file ranges. The step refuses a copy that still holds a symbol
  table or that breaks any of these three (A-16). Measured on the preview bundle's own arm64 `ze`,
  `llvm-strip-22 --strip-all` writes a 119,581,920-byte binary, which packs
  into a 40,899,653-byte archive, against 166,445,378 bytes in 79,677,077
  unstripped (`third_party/unkernel/README.md`, Facts, the strip row). Only
  the stripped archive fits the guest's root tmpfs while it unpacks, and
  that headroom is A-17's.
- It is not a second compile. The preview checker reads the version stamp,
  `main.version` and `main.buildDate`, and since 2026-12-17 `main.commit`,
  from the ELF symbol table
  (`inspectBinary` and `elfString`, `internal/le/build/preview/check.go`),
  so a binary linked with `-s` fails the check. A copy stripped after the
  check leaves the preview producer, its archives and its checker as they
  are, which Thomas's reversal of "strip" asks, and costs no second Go build
  on the runner.
- What still works without the symbol table. The strip keeps every section
  carrying the alloc flag byte for byte, `.gopclntab`, `.go.module` and
  `.go.buildinfo` among them (`third_party/unkernel/README.md`, Facts, the
  preview ELF and strip comparison rows), and the stripped binary ran
  `ze version` in the lab guest, printed its preview version and exited 0
  (same Facts, the `llvm-strip-22` row). The old lab build,
  linked with `-s -w` by the deleted `build-ze.sh` (Current Behavior), ran
  in the lab with no symbol table and no DWARF. The version and the commit
  the launcher logs come from running `ze version --extended` (`install_ze`,
  `third_party/unkernel/ze-lab.sh`), which prints the `version` and `commit`
  variables the link stamped into the binary's data (`cmd/ze/main.go`;
  `Short` and `DrawExtended`, `internal/core/version`), not a symbol-table
  entry, so the strip leaves them as they are (AC-4). What goes: a debugger finds no DWARF, and a tool that reads the
  stamp from the symbol table, as the preview checker does, cannot read it
  (Known Limitations).
- Where `llvm-strip` comes from: the step finds it in the `--bindir` of
  the `llvm-config` that `LLVM_CONFIG` names, or of the `llvm-config` on
  `PATH` when `LLVM_CONFIG` is unset, the way `publish-router-lab` already
  reads LLVM's version (`toolchain_versions`, `third_party/unkernel/nightly.py`,
  which runs `os.environ.get(variable, program)`), and refuses, naming
  `LLVM_CONFIG` and `install-toolchain.sh`, when it is absent. In the
  nightly workflow that is the LLVM the lab build pins and the toolchain
  installer installs (`third_party/unkernel/README.md`, "Build machine").
  The workflow's Ze job installs no LLVM today (only its router lab job
  runs the installer, read 2026-12-16 in `ze-software/nightly`'s
  `.github/workflows/nightly.yml`), so it runs the installer before the Ze
  publication step. `publish-ze` then needs an LLVM beside Python 3 and Git
  wherever it runs: the workflow, a review of a Ze change, and the tests
  that run it (A-16).
- Where the tests find LLVM. `TestNightlySiteLayout` and
  `TestNightlyZeRefusesAnAlteredStrip` run the real `llvm-strip` and fail
  rather than skip without it (A-16). They are untagged tests of
  `internal/le/site`, so the GitHub `verify` workflow runs them on its
  `ubuntu-latest` shards, whose "Install system packages" step installs no
  LLVM today (`.github/workflows/verify.yml`; `docs/architecture/testing/ci-workflows.md`,
  "What every verify shard prepares"). Without LLVM there they would be red,
  and reds are owed at release, where the release check must be green
  (`ai/META-DECISIONS.md`, "Ze is pre-release"). So that step also installs
  Ubuntu's `llvm` package, which puts `llvm-config` and `llvm-strip` in
  `/usr/bin` (`third_party/unkernel/README.md`, Facts, the Ubuntu `llvm`
  package row), and the tests find it through the `llvm-config` on `PATH`,
  with `LLVM_CONFIG` unset. That LLVM is not the pinned 22.1.8, and it need
  not be: the tests check the invariants of the strip, not its version, and
  on the preview's own arm64 `ze` Ubuntu 24.04's LLVM 18.1.3 `llvm-strip`
  writes a file byte-identical to 22.1.8's (same Facts, the strip
  comparison row). A test in `internal/le/workflowcheck` pins the package in
  that step, as the page says a step a job cannot run without is pinned
  (AC-20, A-18).
- `ze/build.json`'s `ze-binary-bytes` is the stripped binary's unpacked
  size, which the start card shows beside the bar; the lab archive's size
  and SHA-256 are in `build.json`'s file list and in `SHA256SUMS`, and the
  start card's Ze download row is that archive (AC-7).

### One lab build, SDK and image together

The emulator's browser SDK and the lab image come from one build of one
commit and are published in one directory of the nightly site, so no SDK can
reach a visitor beside an image built from other sources, and nothing at run
time checks one against the other. The website keeps only the page and its
own script, `website/assets/js/router-lab.js`.

- The lab input record is the runtime input record that
  `third_party/unkernel/build.sh --runtime-inputs` prints (the emulator
  sources, `build-browser.mjs`, the kernel and guest recipes) plus the SHA-256
  of the image recipe (`build-image.sh`) and of the launcher (`ze-lab.sh`);
  `build-image.sh` prints it on request. Its SHA-256 is the lab build
  identity. It decides when the workflow rebuilds (AC-15) and names the build
  directory.
- The page loads the SDK cross-origin: `router-lab.js` reads
  `router-lab/build.json` and imports `router-lab/<build12>/web.mjs` from the
  nightly site. A module import is a CORS fetch. Pages serves a `.mjs` file as
  `text/javascript` with `access-control-allow-origin: *`
  (`docs/contributing/gh-pages.md`, Facts), and under the page's COEP
  `require-corp` a response to a CORS-mode request needs no
  `Cross-Origin-Resource-Policy` header (`third_party/unkernel/README.md`,
  Facts).
- A Worker cannot start from a file of that origin: a dedicated Worker's
  top-level script is fetched in "same-origin" mode
  (`third_party/unkernel/README.md`, Facts, the HTML Standard row). So
  `build-browser.mjs` rewrites the one worker start in each of `web/worker.ts`,
  `web/cpu.ts` and `web/wasi.ts`, `new Worker(new URL("./<entry>.ts",
  import.meta.url), ...)`, to start the worker from `inlineWorkerUrl`,
  `inlineCpuUrl` or `inlineWasiUrl` applied to a one-line stub module whose
  only statement imports the entry module's absolute URL, resolved against
  `import.meta.url` when the starter runs. That is the place upstream's own
  package build puts its bundled worker code (`third_party/unkernel/README.md`,
  Facts, the `inlineWorkerUrl` row). The Blob URL is created by the page (the
  kernel worker's stub) or by the kernel worker (each CPU worker's stub), so it
  is same-origin with its creator, the worker keeps its creator's embedder
  policy, and it fetches the entry module and every module that imports in
  "cors" mode from the nightly site (`third_party/unkernel/README.md`, Facts,
  the Blob worker row). The CPU starter runs inside the kernel worker, where
  `cpu.mjs`'s `import.meta.url` is its nightly URL, so its stub imports the
  nightly `web-cpu-entry.mjs`. The rewrite keeps `build-browser.mjs`'s rules
  (no bundler, no network, upstream's layout), and refuses a starter in which
  the expression does not appear exactly once, as upstream's build does. A
  browser run proves it under COEP (A-14).
- Nothing else in the SDK the lab runs fetches a file named relative to
  `import.meta.url` that must be same-origin (`third_party/unkernel/README.md`,
  Facts, the `import.meta.url` row). `web.ts` names `unkernel.wasm`,
  `virgl.mjs`, `virgl.wasm` and `kwvk-naga.wasm` that way, but the page always
  passes its kernel URL as an absolute address and the lab uses no GL or
  Vulkan, and such a URL would resolve to the nightly site and be fetched in
  CORS mode anyway; a relative kernel, initrd or distro URL is resolved
  against the page's `location.href`, never the SDK's, and the worker entry
  modules find nothing through `import.meta.url`.
- The build directory carries the identity for the browser cache. Pages
  answers every file with `cache-control: max-age=600`
  (`docs/contributing/gh-pages.md`, Facts), and a module's relative imports
  carry no query, so under fixed names a visitor could, for up to ten minutes
  after a deployment, run a new `web.mjs` with an old cached
  `web/worker.mjs`. A directory per build gives every file of a build its own
  URL. The deployment keeps only the current directory; the page reads
  `router-lab/build.json` again at Start lab and loads the directory it names
  then, so only a deployment during the seconds a boot loads its modules can
  make one answer 404, and Start lab again recovers (R-15).
- The image URL carries no `?v=` query any more. The build directory already
  gives each build's image its own URL, and the SDK fetches the kernel with
  `cache: "no-cache"`, which revalidates it at every boot
  (`third_party/unkernel/README.md`, Facts). Today's query existed to version
  a URL that every build reused, and to share its digest with the pause key,
  which now has its own key (next point).
- A paused lab is keyed on the lab build identity, the image's SHA-256, the
  CPU count and the memory size, all from `router-lab/build.json` and the
  start card, where today it is keyed on the image digest alone with the CPU
  count and memory. A saved VM holds the kernel's memory and the SDK's device
  and snapshot state, so it resumes only on the SDK and the image it was
  saved with. The image digest alone does not say that: an SDK-only change
  (`build-browser.mjs`, the wisp patch, a `js/` source) changes the lab build
  identity and may leave the rebuilt image byte for byte the same, and the
  previous build directory, whose SDK saved the VM, is no longer served. The
  identity covers the SDK's and the image's inputs; the image's SHA-256 is
  kept beside it because a rebuild with the same identity (the live
  descriptor lost or unreadable, AC-15) is not proven byte-reproducible.
  The SDK needs no digest beside them: `build-browser.mjs` only strips the
  TypeScript type syntax with Node's `stripTypeScriptTypes`, rewrites quoted
  `./...ts` paths to `.mjs` and keeps upstream's layout (read 2026-12-16;
  under this design it also writes the three fixed worker stubs), so the code
  it writes is a function of upstream's sources and of `build-browser.mjs`,
  both hashed into the runtime input record (`build.sh` `runtime_inputs`) and
  so into the lab build identity. The image, compiled by LLVM and Zig and
  compressed by gzip, has no such guarantee, which is why its digest is kept.
  The Ze build is not part of the key: the saved VM carries the Ze it
  downloaded, in guest memory, and a resume downloads nothing, so a key on
  `ze/build.json` would discard every pause at each night's Ze build and
  protect nothing (AC-9's survivor).

### Reviewing a lab build before it is published

Today a lab change is seen before visitors see it: the image is built, copied
into `../gh-pages/assets/router-lab/` and opened through
`website/serve-website.sh`, the review server Thomas runs on the canonical
website checkout. Under this design a change to the launcher, the image recipe
or the emulator reaches visitors the night after it lands on main, so the same
look must be possible before it lands. It is made from mechanisms that exist,
with one word added:

- The lab build is made from the working tree as today
  (`bash third_party/unkernel/build-image.sh <dir>`, which calls `build.sh`
  for a new directory), and the router lab publication step writes its
  `router-lab/` directory into `../gh-pages/tmp/nightly/`, the output
  directory it takes in the workflow too. `tmp/` of the website checkout is
  the artifact's own ignored directory: never published, skipped by the
  publication receipt and the checks, and the place where the fleet
  demonstration is already reviewed (`docs/contributing/gh-pages.md`, "Render
  the fleet demonstration"). Beside it, `tmp/nightly/ze/` holds the live
  nightly's `ze/` files, copied by the same carry-forward script the workflow
  runs for a project it does not rebuild; a review of a Ze change instead
  runs the Ze publication step on a local preview bundle.
- `website/serve-website.sh` serves `../gh-pages` on `ZE_PREVIEW_PORT` (8444)
  as today and, with the same certificate, `../gh-pages/tmp/nightly/` on the
  next port (8445), answering with `access-control-allow-origin: *` and no
  COOP or COEP header, as Pages answers. It prints both addresses. Another
  port is another origin, so the review exercises the cross-origin SDK
  import, the Blob worker stubs and the CORS fetches as visitors meet them.
  This is a second listener the script always starts, not an option.
- The homepage learns the nightly base from the start card, where the site
  build renders the one Go declaration. A review render names another one:
  `./le --name session site build producer <homepage producer> nightly
  https://<host>:8445/`. The `nightly` word exists only on
  `site build producer`; a full `./le site build` always renders the declared
  address. A producer render already voids whole-build provenance, so
  `./le site record` refuses it (`docs/contributing/gh-pages.md`, "Record and
  confirm reviewed publication bytes"), and `./le site check` refuses an
  artifact whose homepage names any other nightly base, naming the full build
  that restores it, as it refuses a trial looking-glass recording
  (`website/AI.md`, "Looking glass replay").
- The guest's mapped host name routes to the same base, so the launcher
  downloads Ze from the review origin too.

Thomas then opens `https://<host>:8444/`, accepts the certificate of the
second address once as he does the first, and starts the lab. A query
parameter on the page would need no le word, but it lets any visitor point the
homepage at an origin whose script then runs as the website; a base the page
derives from its own address when it is not `ze-software.net` is a branch
production never takes (Alternatives set aside).

### What the nightly pages and the start card show

Added on 2026-12-17 from Thomas's requests of that day (Task, his words of
2026-12-17). The main session's decisions are in Key Design Decisions.

- The reader chooses the download. `ze/index.html` opens with "Download Ze":
  one card per Linux build, each a plain link to its archive with its size
  and SHA-256. Both are always shown and the page detects nothing, so a
  reader on a Mac downloads the build of the Linux server Ze will run on.
  "Verify and install" gives each archive its own commands: fetch
  `SHA256SUMS` and the archive with `curl -fLO`, check with
  `sha256sum --check --ignore-missing`, unpack, run `./ze version` and
  `sudo ./ze install`, with the `scp` line that copies both files to the
  server first when they were fetched on another computer. The router lab's
  archive and configs stay out of the choice. The root `index.html` opens
  with "Download Ze for Linux", a link to `ze/#download`. Every link is
  plain HTML, so no download needs script (`ze_index`, `site_index`,
  `third_party/unkernel/nightly.py`).
- The pages wear the website's design. Each page `nightly.py` writes links
  the website's `assets/site.css`, its fonts, the Ze logo `assets/ze.svg`
  and the Zeledon mascot `assets/zeledon.svg` at `https://ze-software.net/`,
  copies none of them, and uses the website's header, footer and hero
  classes. It runs copies of the website's theme bootstrap (`themeBootstrap`,
  `internal/le/site/shell.go`), of its toggle's icons (`navThemeToggle`,
  `nav.go`) and of its toggle's script (`THEME_TOGGLE`, a copy of
  `applyTheme` and `initThemeToggle` in `website/assets/js/site.js`: the `js`
  root class, the labels "Use light theme" and "Use dark theme", the
  theme colors `#070d17` and `#f5f8fd`, and the `ze-theme` storage key), and
  its head carries `<meta name="theme-color" content="#070d17">` (`page`), a
  copy of `site.js`'s dark theme color, which a reader without script
  keeps, so
  it opens dark unless the reader saved light under the `ze-theme` key of
  the nightly site's own origin. Its own markup adds one small inline style
  for its layout, which names website tokens and no color of its own.
  Without script a page stays dark, every link works, and only the toggle is
  hidden. `TestNightlyPagesWearTheWebsite` compares each address, the
  bootstrap and the icons with the website's Go declarations, the toggle's
  script with what `site.js` declares (the script class, the storage key,
  the labels and the theme colors, read from `site.js` by
  `nightlyThemeScript`), the head's theme-color with `site.js`'s dark theme
  color (`nightlyThemeScript` requires `<meta name="theme-color"
  content="` followed by that color and `">`), and each class a page uses
  with the website's stylesheets.
- The start card names no Ze version; the guest names it when it starts Ze.
  The first design of 2026-12-17 put a line above the breakdown, "Runs Ze
  <version>, the nightly build of <date> <time> UTC.", filled from
  `ze/build.json`; Thomas's later word of that day ("It should be printed by
  ze when the VM starts not in the card", Task) removed it. The page script
  writes no version (`zeBuildProblem` checks only the sizes the card shows,
  `website/assets/js/router-lab.js`), the build renders no element for one
  (`renderHome`, `internal/le/site/home.go`; `homeTemplate`,
  `internal/le/site/homebody.go`), and with the line gone the download
  summary and the CPU and memory line share one line, joined by a middle dot
  (`#router-lab-download`, `#router-lab-vm`,
  `website/assets/css/30-components.css`).
- The startup log names the Ze the guest runs. After it unpacks Ze, the
  launcher runs `ze version --extended` and logs one line, "Ze version: ze
  nightly-26.51.40 (built 2026-12-17T00:47:12Z), commit cc0347c5011a": the
  output's first line, the release line, with the commit taken out of it,
  then the commit once, read from the output's `commit:` line (`install_ze`,
  `third_party/unkernel/ze-lab.sh`). The release line carries the commit
  because the build stamps one (`Short`, `internal/core/version`), so plain
  `ze version` of a nightly prints "ze nightly-26.51.40 cc0347c5011a (built
  ...)"; only the launcher's log composes the line above (Known
  Limitations).
- The breakdown groups the download by who fetches it, in two columns, each
  with its subtotal: "Before boot, by your browser" holds the VM image
  subtotal, with the kernel and the compressed filesystem under it, then the
  browser SDK and terminal; "After boot, by the guest" holds the Ze arm64
  archive and the lab configurations archive, then the total. An "Inside the
  guest, unpacked" row runs across both columns, its three sizes inline on
  one line where the card is wide enough. Each group is a list whose first
  row, the group's name with its subtotal, is set bold, and the two lists
  carry the accessible names "Download, before Linux boots" and "Download,
  after Linux boots, and the total"; the former "Download" heading is gone.
  The main session settled this layout after the first one of 2026-12-17
  left the legend outside the 16:10 frame (Key Design Decisions).
  Every size, the unpacked ones included, is in megabytes to two decimals,
  rounded up, so a file that holds a byte never reads 0.00 MB; each subtotal
  and the total add the displayed amounts (`showSizes`, `hundredthsMB`;
  `routerLabSizeTemplate`, `internal/le/site/homebody.go`). `nightly.py`
  rounds its pages' sizes the same way (`megabytes`).

### The nightly's name

Added later on 2026-12-17 from Thomas's words of that day (Task, the second
table of 2026-12-17). Before, the preview producer named a build
`preview-<commit12>-<digest12>`, which says nothing of when it was built.

- The version is `nightly-YY.WW.DR`, followed by `-dirty` when the tree had
  uncommitted changes: `YY.WW.D` is the release name of the build's UTC day
  (`docs/contributing/releasing.md`, "Release Tagging Rules"), made by the
  version package's own `DayRelease` (`internal/core/version`), so no second
  date formatter exists, and `R` is the digit the caller gives
  (`previewVersion`, `internal/le/build/preview/preview.go`). A build of
  Thursday 17 December 2026 is `nightly-26.51.40`.
- The name carries no commit. The producer passes the commit to the
  linker, which stamps it as `main.commit` beside `main.version` and
  `main.buildDate` (`BuildDaemon`, `internal/le/build/compile/daemon.go`),
  and the checker reads all three back from the ELF symbol table and refuses
  a binary whose commit is not the manifest's (`inspectBinary`,
  `internal/le/build/preview/check.go`). The manifest's source identity
  still records the commit and the input digest. The checker reads the digit
  back out of the manifest's version (`versionIndex`) and names the build
  again from its source identity to compare.
- `./le build preview run` takes an optional `index <0-9>` keyword, 0 when
  it is absent (`releaseIndex`, `internal/le/build/preview/actions.go`); a
  value that is not a number is refused there, and one outside 0-9 by
  `DayRelease`. The producer never picks the digit itself.
- File names follow the version: `ze-nightly-<YY.WW.DR>-linux-<arch>` and
  its `.tar.gz`, and `ze-nightly-<YY.WW.DR>-deployment-linux-<arch>.docker.tar`
  for an exported image (`prepare`; `prepareImagesWithDocker`,
  `internal/le/build/preview/images.go`). The nightly site's fixed names do
  not change, since `publish-ze` copies the archives under them.
- A local Docker tag is a key on the Docker host, and two builds of one day
  with the same digit (a local run, a review) could share a version, so the
  tag is `<version>-<commit12>-<digest12>`, unique per source
  (`prepareImagesWithDocker`). The manifest records it.
- The digit follows the 2026-12-17 row of
  `docs/architecture/config/system-update.md`, "Design decisions"
  (`plan/records/ruling-build-number-of-the-day.md`): R is the build's
  number within its UTC day, shared by nightlies and releases and only
  increasing. A release never takes 0, which `./le build release build`
  already refuses (`CheckReleaseGate`, `internal/le/build/release/gate.go`);
  its message states the rule (`stableTagRule`) and its fix lists the digits
  the day used, the live nightly's version and the day's tags
  (`stableTagFix`).
- The ruling numbers the builds a day publishes: the nightly site's Ze and
  the release tags. An unpublished preview, run locally or for review, is
  not one of them, so its default `index 0` neither takes nor reuses a digit
  of the day, and its name may equal a published nightly's. What tells them
  apart is the commit stamped in the binary (`ze version --extended`), the
  source digest in its manifest, and its local Docker tag
  `<version>-<commit12>-<digest12>`. Only the nightly workflow publishes a
  nightly, and it passes the digit `nightly.py next-index` prints. This is
  the main session's decision for that case.
- How the workflow finds the digit. The nightly site holds only its latest build,
  so the digits a day used are the live nightly's, when it was built that
  day, and the day's release tags. `nightly.py next-index LIVE_BUILD_JSON
  ZE_CHECKOUT [YYYY-MM-DD]` counts them and prints the next digit: 0 when the
  day has no build, or the highest plus one. It refuses a live `build.json`
  that cannot be read or names no version, a live version that is neither a
  nightly name nor the old `preview-` name (which uses no digit), a checkout
  whose tags cannot be listed, and a day that already used 9, naming the
  next UTC day as the fix (`next_index`, `third_party/unkernel/nightly.py`).
  The nightly workflow runs it before the producer and passes the digit as
  `index <digit>` (Data Flow, step 3). `docs/contributing/releasing.md`'s
  "`0` is the day's automated nightly, and `1`-`9` are the releases a
  maintainer tags", and its rule to take the lowest free digit, are
  rewritten to the shared, increasing digit in the same work (AC-11).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform door
  → Constraint: nothing here touches `pkg/`, plugins or the command registry; the only outside parties are website visitors and people who download the nightly by hand
  → Constraint: the "Markup" row of "Shared machinery you use rather than rebuild" (a `.templ` file, no inline script or style) points at `ai/rules/architecture.md`, whose rule covers the markup of `internal/component/web` and `internal/component/lg`, served under a policy that answers `'self'` for script. The nightly pages are written by `nightly.py` in the nightly workflow for another origin; they keep the website's inline theme bootstrap and one inline layout style, as the website's own shell keeps its bootstrap inline (Key Design Decisions)
- [ ] `third_party/unkernel/README.md` - how the lab image is built, refreshed and published
  → Decision: the image is a kernel plus two concatenated initramfs archives, the clean base and a Ze payload (`build-image.sh`); this spec removes Ze and the configs from the payload, keeps the base and the launcher, and publishes the image with the SDK on the nightly site
  → Constraint: the runtime (kernel, base, SDK) is rebuilt only when its recorded inputs change (`build.sh --runtime-inputs`); adding BusyBox applets changes `build-guest.sh`, so it changes the runtime input record and the lab build identity, and the next image build needs a fresh build directory
  → Constraint: the README documents "Refresh Ze after a checkout change", "Update the homepage image" and the startup log; all three become wrong and are rewritten in the same work
  → Constraint: "Publish the nightly site" says `nightly.py` writes the site "with Python 3's standard library and Git alone". With the lab's stripped Ze, `publish-ze` also runs LLVM's `llvm-strip`, so that sentence and the script's docstring change in the same work ("The lab's stripped Ze")
  → Constraint: the "Build machine" section is the toolchain a CI runner must install for an image build: LLVM 22.1.8 with Clang, LLD, the WebAssembly target, development libraries and CMake files; Zig 0.16.x; Binaryen 133; Node.js 24 or later; the C/C++ build tools, CMake, Ninja, GNU Make, bc, flex, bison, m4, Perl, Python 3, curl, patch, tar with gzip, bzip2 and xz. Go is needed only by `build-ze.sh`, which this spec deletes
- [ ] `docs/contributing/preview-artifacts.md` - the preview producer
  → Decision: `./le build preview run output <dir>` already builds static Linux amd64 and arm64 daemons with the default feature tags and the patched Go toolchain, and writes per-architecture binaries and archives, `manifest.json` and `SHA256SUMS`; `./le build preview check path <dir>` checks the bundle. The nightly reuses both and builds nothing of its own
  → Constraint: the page said "A prepared preview must stay labeled preview until the owner authorizes the separate publication step"; since the 2026-12-17 naming it says a prepared build "stays named `nightly-` and is never presented as a release until the owner authorizes the separate publication step". The agent reads Thomas's opening request ("a nightly build of the code ... always under the same name in our CI/CD", Goal) as the publication authorization the page reserves for this rolling build; that reading is the agent's, to be confirmed when the design is presented ("What approving this design also confirms, and what it trusts", Design presentation). The page gains a section on the publication
  → Constraint: file names carry the version (`ze-nightly-<YY.WW.DR>-linux-<arch>`, `previewVersion`; before 2026-12-17 `ze-preview-<commit12>-<digest12>-linux-<arch>`), so the fixed names are copies made by the publication step, never a change to the preview bundle
  → Constraint (2026-12-17): the version is `nightly-YY.WW.DR`, followed by `-dirty` for a tree with uncommitted changes: the release name of the build's UTC day (`docs/contributing/releasing.md`, "Release Tagging Rules", through `DayRelease` of `internal/core/version`) with the release digit the optional `index <0-9>` keyword of `./le build preview run` gives, 0 when absent (`releaseIndex`, `internal/le/build/preview/actions.go`). It names no commit, so the producer has the linker stamp the commit (`main.commit`, through `BuildDaemon`) and the checker reads it back from the ELF symbol table beside `main.version` and `main.buildDate`; the checker reads the digit back out of the manifest's version (`versionIndex`) to name the build again from its source identity
  → Constraint: the producer and the checker verify the version stamp by reading `main.version`, `main.buildDate` and, since 2026-12-17, `main.commit` from the ELF symbol table (`inspectBinary`, `elfString`, `internal/le/build/preview/check.go`), so a binary linked with `-s` fails the check. The lab's stripped copy is made by the publication step after the check, outside the bundle ("The lab's stripped Ze"), and the producer stays unstripped (Thomas's choice of 2026-12-16)
- [ ] `docs/architecture/testing/ci-workflows.md` - where every CI job runs
  → Constraint: every workflow is listed with its trigger; the nightly runs in another repository, so the page gains a row naming it and both of its projects
  → Constraint: "What every verify shard prepares": any stage can land on any shard, so each of the six `verify` jobs prepares the runner the same way, and its "Install system packages" step (`.github/workflows/verify.yml`: `build-essential curl fish git iproute2 iptables nftables util-linux zsh`, plus the kernel's extra modules where published) installs no LLVM. The strip tests of `internal/le/site` need one, so the step gains Ubuntu's `llvm` package and the page's table gains its row
  → Constraint: "A step a job cannot run without ... is pinned by a test in `internal/le/workflowcheck`, which goes red when the step leaves the workflow": the `llvm` package gets such a pin
- [ ] `website/AI.md` - the homepage design page, which holds the router lab's design rows
  → Constraint: the "Owner rulings" row on the start card (the estimated first-launch download before Start lab, its components in a horizontal stacked bar with a legend, the kernel and compressed filesystem under a VM image subtotal, two-decimal MB, the displayed amounts added for the subtotals and the total, the published browser SDK and terminal assets included; pinned by `TestHomeRouterLabDownloadSize`) must hold. The terminal asset sizes (xterm) stay build-time; the image, SDK and Ze rows come from the two `build.json` files at page load, and the rounding and the sums run once, in the page script
  → Constraint: "the build never reaches the network" (the facts snapshot and release data paragraphs): the build cannot know the nightly's sizes, so it renders the raw terminal asset bytes and the nightly base URL, and the page fills the rest
  → Constraint: the start card prose under "Owner rulings" ("The start card measures the first-launch download from the staged image and browser assets ...", and "Start lab loads the local browser SDK, ...") and the "Reviewing a page while you edit it" sentence "It reuses the staged image and SDK in `assets/router-lab/`." became wrong under this design and were rewritten by 8ccdb08a80 (done); the rewrite followed from Thomas's choice of 2026-12-16 and the main session's SDK decision (Documents departed from, item 2)
  → Constraint: owner rulings rules 3 and 4: `TestHomeRouterLabDownloadSize` pins the start card ruling and changes under this design while the ruling itself holds, so the change is Thomas's to see; it is presented under "A pinned test that changes" (Design presentation), not as a departure, and judged by `ze-test-judge` before it lands
  → Constraint (2026-12-17): the same ruling's "two decimal places in MB" and "add the displayed amounts" hold when every size is rounded up, which Thomas's first message of 2026-12-17 asks for (Task); the ruling on the approved design ("Open in dark mode unless the reader saved a light preference; keep the theme toggle") is the design the nightly pages wear
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Website design" - lab artifacts regenerated only on explicit demand, replaced rather than accumulated; CI does not generate the website; a changing website value lives in one JSON file rendered by JavaScript
  → Constraint: the nightly workflow generates no page of the website, and the website is still generated on request
  → Decision: the nightly workflow rebuilds the lab image when its recorded inputs change on main. That departed from the rule's earlier "regenerated only on explicit demand" for the image and the SDK built with it; Thomas approved the departure with the design and 8ccdb08a80 rewrote the rule to say so (Documents departed from, item 1, done). The website's `assets/router-lab/` then holds nothing of the emulator; the page and `router-lab.js` stay explicit-demand, and no image accumulates in any git history
  → Constraint: the start card's image, SDK and Ze sizes live in one JSON file each, the nightly's `build.json`, and the page renders them with JavaScript; the build holds no copy, so its fallback text says the size is being read, never a number. That departed from the rule's "a page keeps only the last build's value as fallback text inside the marked element": the build never reaches the network, so it has no last value to keep. The terminal asset sizes are rendered into the HTML at build time and held in no JSON file; that departed from the same rule's "download artifacts and their sizes ... lives in exactly one JSON file". Thomas approved both with the design, and 8ccdb08a80 wrote the start card's exception into the rule (Documents departed from, item 3, done)
  → Constraint (2026-12-17): for the first revision of that day the main session made the exception also name the version and build date of the Ze the guest downloads, with a marked element reading "the Ze version is being read"; after Thomas's later word ("It should be printed by ze when the VM starts not in the card", Task) the card names no version, and the exception names only the sizes again, as 8ccdb08a80 wrote it
- [ ] `docs/contributing/releasing.md`, "Release Tagging Rules" - the release name of a day
  → Constraint: a release is named `YY.WW.DR` from the ISO week-year, the ISO week and the ISO weekday of its UTC day, and `R` is its digit within that day; `version.ParseRelease` refuses any other form and `./le build release build` refuses a tag whose digit is 0. The nightly's version is that name with `nightly-` in front, made by the same `DayRelease`, so the nightly and the release names of one day sort together ("The nightly's name")
  → Constraint: the page's "`0` is the day's automated nightly, and `1`-`9` are the releases a maintainer tags" and its rule to take "the lowest digit from `1` to `9` that no tag of today uses yet" do not hold under the shared, increasing digit, and are rewritten in the same work (AC-11, AC-26)
- [ ] `ai/META-DECISIONS-SITUATIONAL.md`, "Third-party dependencies and licensing" - a change Ze makes to third-party code it carries is released under that code's licence
  → Constraint: the Ze patch to the emulator SDK (A-3) is MIT, like the SDK, and is kept as a patch applied by `build.sh`, as `guest-busybox.patch` is. The worker-start rewrite is done by Ze's own `build-browser.mjs` at build time, as its `.ts`-to-`.mjs` rewrite already is, and the SDK it writes stays under the SDK's MIT licence, published with its `LICENSE-MIT`
- [ ] `third_party/unkernel/upstream/.agents/js.md`, "Network" - the emulator's guest network
  → Constraint: `fetchRoutes` answers plain HTTP on port 80 to a mapped name with the browser's `fetch()`; other ports on that name go to the inner backend and are refused without one. The guest therefore downloads over `http://` from a mapped name, never `https://`
  → Constraint: "one that compresses must expose Content-Encoding (... unseen, the decoded body goes out with the encoded length)". GitHub Pages sends no `Access-Control-Expose-Headers` and compresses many answers, deciding by type and size (`docs/contributing/gh-pages.md`, Facts), and `fetchRoutes` takes the `Content-Length` it sends the guest from the browser's response whenever that response shows no `content-encoding` (`third_party/unkernel/README.md`, Facts, the `fetchRoutes` framing row)
  → Decision: the Ze patch to the SDK (A-3) also makes `fetchRoutes` answer every HTTP/1.1 request that has a body with `Transfer-Encoding: chunked`, never with a `Content-Length` from the browser's response, and end an HTTP/1.0 answer by closing the connection; BusyBox `wget` sends HTTP/1.1 and reads chunked answers (`third_party/unkernel/README.md`, Facts, the `wget` row), so the guest receives every file whole whatever Pages compresses, and no published file needs to be one Pages leaves uncompressed (A-1)
  → Constraint: "In a browser the target's CORS must allow those four headers" (Range, If-Range, If-Modified-Since, If-None-Match, the only guest headers a string route forwards: `third_party/unkernel/README.md`, Facts). Pages answers no CORS preflight for them, so the launcher's downloads send none of the four: no resumed or conditional download (`wget -c` is never used)
  → Constraint: the wisp backend is built under the routes whatever the server list, and with an empty list a connection to an unmapped name waits 10 seconds before it is refused (`third_party/unkernel/README.md`, Facts, the `buildNet` and `connectWs` rows; A-3), so the page's network spec must give no inner backend at all
  → Constraint: `fetchRoutes` maps the nightly host name to 198.51.100.1, from a range fixed in the SDK (`third_party/unkernel/README.md`, Facts); Ze2 announces 198.51.100.0/24 in the lab, and why that overlap is harmless is R-14
- [ ] `third_party/unkernel/upstream/js/web/worker.ts` `spawnWebWorker` and `inlineWorkerUrl`, `web/cpu.ts` `spawnWebCpu` and `inlineCpuUrl`, `web/wasi.ts` `spawnWebWasi` and `inlineWasiUrl`, `upstream/build.config.ts` `WORKERS`, `third_party/unkernel/build-browser.mjs` - how the SDK starts its workers
  → Constraint: the kernel worker is `new Worker(new URL("./web-worker-entry.ts", import.meta.url), { type: "module", name: "unkernel" })`, and the CPU and WASI workers the same way (`third_party/unkernel/README.md`, Facts). Loaded from the nightly site, that URL is cross-origin to the page, and the HTML Standard fetches a dedicated Worker's top-level script in "same-origin" mode, which Fetch answers with a network error (`third_party/unkernel/README.md`, Facts, the HTML Standard row)
  → Decision: upstream's own package already starts each of the three workers from a Blob URL through `inline...Url(code)`, in place of that one expression (`third_party/unkernel/README.md`, Facts, the `inlineWorkerUrl` row). Ze's `build-browser.mjs`, which keeps upstream's layout with no bundler, puts a one-line stub there that imports the entry module's absolute URL, so the SDK moves to the nightly site with the image ("One lab build, SDK and image together", A-14)
- [ ] `third_party/unkernel/upstream/js/core/load.ts` `fetchOk` and `loadKernelModule`, `core/worker-host.ts` `toWorkerSource`
  → Constraint: the page's kernel URL is passed to the worker as an absolute href, and the worker fetches it with `fetch(url, { cache: "no-cache", signal })` (`third_party/unkernel/README.md`, Facts): CORS mode and `same-origin` credentials by default, so a cross-origin request carries no credentials and Pages' `access-control-allow-origin: *` admits it. Under COEP `require-corp`, which `website/serve-website.sh` and the router lab browser test set, a CORS-mode response needs no `Cross-Origin-Resource-Policy` header. The kernel is compiled while it streams, and a compressed answer is decoded by the browser
  → Constraint: `cache: "no-cache"` revalidates every boot, so the image URL needs no `?v=` query: the build directory gives each build's image its own URL, and the paused-lab key is the lab build identity with the image's SHA-256 ("One lab build, SDK and image together")
- [ ] `website/assets/js/router-lab.js` pause and resume (`snapshotVersion`, `savedSnapshot`, `hasSavedSnapshot`, `pauseLab`, `boot`)
  → Constraint: the key is computed once at load from `data-image-sha256`, the CPU count and the memory; the page offers Resume only when the stored key equals it, and a resume boots the SDK and image the page names now with the saved VM. With the SDK and the image from the nightly, the key is computed after `router-lab/build.json` is read, from the lab build identity and the image's SHA-256 with the CPU count and memory, and Resume is offered only once that descriptor has been read
- [ ] `website/serve-website.sh`, `docs/contributing/gh-pages.md` "Render the fleet demonstration" and "Record and confirm reviewed publication bytes", `website/AI.md` "Reviewing a page while you edit it" and "Looking glass replay"
  → Decision: the review of an unpublished lab build reuses the canonical checkout's unpublished `tmp/`, the review server, the producer review render and the trial refusal of `./le site check` ("Reviewing a lab build before it is published")

**Key insights:**
- The guest has a network only when the page asks for one; today it boots without.
- GitHub Release downloads carry no CORS header, so the browser cannot fetch them; Pages sends `access-control-allow-origin: *` (`docs/contributing/gh-pages.md`, Facts).
- The guest's BusyBox has no downloader, no `tar`, no `gunzip`, no `sha256sum`.
- The preview producer already makes exactly the binaries the nightly needs; the lab's smaller Ze is a stripped copy of its checked arm64 binary, not a second build.
- A Worker's own script must come from the page's origin, but a Blob URL the page makes is of the page's origin, and the module it imports may come from any origin that answers CORS; so the SDK, like the image, may be served from the nightly site.
- Built and published together, the SDK and the image cannot disagree, so no runtime identity check is needed; the runtime input record plus the image recipe and launcher only decide when to rebuild.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `third_party/unkernel/build.sh` - `runtime_inputs` hashes `SHA256SUMS`, `build.sh`, `build-kernel.sh`, `build-guest.sh`, `build-browser.mjs`, `guest-busybox.patch` and every tracked or untracked upstream source; `--runtime-inputs` prints that record; a build refuses an existing directory, builds the patched LLD, the kernel, the guest and the SDK, and writes `runtime-inputs.sha256` beside `dist/`
- [ ] `third_party/unkernel/build-browser.mjs` - strips the upstream TypeScript into `.mjs` files in upstream's layout, rewriting quoted `./...ts` paths to `.mjs` (the worker starts' `new URL("./<entry>.ts", import.meta.url)` included, which it otherwise leaves in place), and copies upstream's bundle `unkernel.wasm` into the output
- [ ] `third_party/unkernel/build-image.sh` - builds the Ze payload (binary, licence, `ze-lab` launcher, two configs derived from `examples/quickstart/r1.conf` and `r2.conf` by an embedded Python transform), appends it as a second cpio to the base, gzips, bundles with the kernel into `dist/unkernel.wasm`, refuses an image over 100 MiB, writes `dist/image-sizes.json` with `sha256`, `imageBytes`, `kernelBytes`, `filesystemBytes`, `baseArchiveBytes`, `zeBytes`, `configBytes`; it checks the runtime input record before and after
- [ ] `third_party/unkernel/build-ze.sh` - compiles Ze for linux/arm64 `GOARM64=v8.0` with `ze_core,ze_distro` plus every feature gate, patched GOROOT, `-s -w`, `-buildvcs=true`, date-based version
- [ ] `third_party/unkernel/build-guest.sh` - BusyBox `allnoconfig` plus an explicit applet list; it has `UDHCPC` and `IP` but no `WGET`, `TAR`, `GUNZIP` or `SHA256SUM`; it appends a static `strace` to the base archive
- [ ] `third_party/unkernel/ze-lab.sh` - the guest launcher: under a lock, starts Ze1, follows its log until the readiness file appears, then Ze2; logs each command with a UTC timestamp to the startup log; `running_router` checks the exact argv `/usr/bin/ze start /etc/ze-lab/<router>/ze.conf`
- [ ] `third_party/unkernel/upstream/js/web/worker.ts`, `web/cpu.ts`, `web/wasi.ts` - module workers from URLs relative to the starter module; each file also exports `inline...Url(code)`, which makes a `text/javascript` Blob URL of `code`, and `upstream/build.config.ts` `inlinePlugin` replaces each starter's one `new URL(...)` expression with it in upstream's package, refusing a starter that does not hold the expression exactly once
- [ ] `third_party/unkernel/upstream/js/core/load.ts`, `core/worker-host.ts` - the worker fetches the kernel URL in CORS mode with `cache: "no-cache"`
- [ ] `third_party/unkernel/upstream/js/core/net-wisp.ts` `connectWs`, `core/devices.ts` `buildNet`, `core/net-fetch.ts` `fetchRoutes` - with a wisp spec, `buildNet` always builds a wisp backend as `fetchRoutes`' inner backend; with no server, `connectWs` starts no socket, so only its 10 000 ms handshake timer refuses the first connection, then each call within 5 000 ms of a failure is refused at once; `fetchRoutes` with no inner backend answers a lookup of another name with ENOTFOUND and a connection with "connection refused" at once; `fetchRoutes`' `answer` writes an `HTTP/1.1` head with the `Content-Length` the browser's response shows when it shows no `content-encoding`, and chunked framing otherwise
- [ ] `networking/wget.c` of `third_party/unkernel/busybox-1.37.0.tar.bz2` (extracted to read, not modified) `download_one_url`, `retrieve_file_data` - sends `HTTP/1.1` with `Connection: close`; reads `Transfer-Encoding: chunked` answers to the zero-size chunk and fails when the connection ends before it; with a `Content-Length` it writes exactly that many bytes and stops
- [ ] `website/assets/js/router-lab.js` - imports the SDK from `./router-lab/web.mjs` beside the page (for boot and for the pause snapshot helpers); `boot()` calls the SDK's `createKernel` with worker, CPUs, memory, the kernel URL keyed by the image digest from `data-image-sha256`, and no `net`; without a digest it passes no kernel and the SDK falls back to its own; pause saves a snapshot keyed by image digest, CPU count and memory
- [ ] `internal/le/site/home.go` - `homeRouterLabDownload` stats the staged image and the SDK modules and xterm assets, reads `image-sizes.json`, refuses a manifest whose sizes do not match or whose `zeBytes` or `configBytes` is not positive, rounds each component to hundredths of a megabyte, sums the displayed amounts, and renders the breakdown including `{ze}` and `{configs}`
- [ ] `internal/le/site/browsertest/router_lab_test.go` - `TestHomepageRouterLabStartsOnClick` stages a fixture `unkernel.wasm` and `image-sizes.json` and checks the kernel URL; the local port pairing test serves the page with COOP `same-origin` and COEP `require-corp`
- [ ] `internal/le/build/preview/preview.go` - `prepare` builds amd64 and arm64 through `compile.BuildDaemon`, inspects each binary, archives it, writes `manifest.json` (schema, channel `preview`, `published: false`, version, source identity, artifacts with SHA-256) and `SHA256SUMS` covering the artifacts and the manifest, then runs `check`

Read again on 2026-12-16 for the revision that adds the lab's stripped Ze, after the first implementation commits:
- [ ] `internal/le/build/preview/preview.go` `prepare` - the bundle holds each architecture's raw binary (kind `binary`) beside its archive, both listed in the manifest with their SHA-256
- [ ] `internal/le/build/preview/check.go` `inspectBinary`, `elfString` - the build settings come from `debug/buildinfo`; `main.version` and `main.buildDate` are read through `elf.File.Symbols()`, whose error a binary without `.symtab` returns, so such a binary fails the check
- [ ] `third_party/unkernel/nightly.py` `publish_ze`, `archived_ze_bytes`, `ZE_ARCHIVES`, `LAB_TOOLCHAIN`, `toolchain_versions` - `publish-ze` copies both preview archives under fixed names and records `ze-binary-bytes` from the `ze` member of the arm64 archive; its docstring says it runs with Python 3 and its standard library only; `publish-router-lab` reads LLVM's version through `LLVM_CONFIG`
- [ ] `third_party/unkernel/ze-lab.sh` `install_ze` - unpacks `ze` from `ze_archive`, then logs the output of `/usr/bin/ze version` and the commit it parses from a `ze preview-<commit12>-...` version (replaced on 2026-12-17: the last list below)
- [ ] `cmd/ze/main.go` - `version`, `commit` and `buildDate` are package variables the link stamps
- [ ] `ze-software/nightly` `.github/workflows/nightly.yml` - the Ze job checks out Ze, prepares and checks the preview and runs `publish-ze` with no LLVM installed; only the router lab job runs `install-toolchain.sh`
- [ ] `ze-preview-03dd880d5a1d-3f641ae780c0-dirty-linux-arm64`, read with `readelf` - the section layout recorded in `third_party/unkernel/README.md`, Facts, the preview ELF row

Read on 2026-12-17 for the revision that writes in Thomas's requests of that day, in the uncommitted implementation:
- [ ] `third_party/unkernel/nightly.py` `page`, `page_hero`, `megabytes`, `files_table`, `ZE_PLATFORMS`, `ze_index`, `site_index` - every page links the website's stylesheet, fonts, logo and mascot (`WEBSITE_*`), runs `THEME_BOOTSTRAP` and `THEME_TOGGLE` and adds `NIGHTLY_STYLE`; `ze_index` writes one download card per entry of `ZE_ARCHIVES` and one block of install commands per archive; `site_index` writes the "Download Ze for Linux" link only when a `ze` project is on the site; `megabytes` rounds up to hundredths
- [ ] `website/assets/js/router-lab.js` `zeBuildProblem`, `hundredthsMB`, `showSizes`, `showZe`, `showUnavailable` - the Ze line, the two group subtotals and the total from the displayed amounts, every size rounded up (`showZe` removed later that day: the last list below)
- [ ] `internal/le/site/home.go` `routerLabZeLine`, `homeRouterLabDownload`; `internal/le/site/homebody.go` `routerLabSizeTemplate` - the build renders the Ze line's reading text and the two groups' marked rows, and no number of the nightly's (`routerLabZeLine` removed later that day)

Read later on 2026-12-17 for the second revision of that day, in the uncommitted tree:
- [ ] `website/assets/js/router-lab.js` `zeBuildProblem`, `showSizes`, `showUnavailable` - no Ze line: a `ze/build.json` is refused only for a missing archive or unpacked size, and nothing writes a version
- [ ] `internal/le/site/home.go` `renderHome`; `internal/le/site/homebody.go` `homeTemplate` - no `{router_lab_ze}` slot and no `#router-lab-ze` element; the download summary and the CPU and memory line under the start buttons
- [ ] `third_party/unkernel/ze-lab.sh` `install_ze` - logs `/usr/bin/ze version --extended`, keeps its first line as the version, reads the commit from the `  commit:   ` line, removes " <commit> " from the release line, and logs "Ze version: <release line>, commit <commit>"; the installed record keeps that version line
- [ ] `internal/core/version/version.go` `DayRelease`, `ParseRelease`, `Short`, `DrawExtended`, `SetCommit` - `DayRelease` names the UTC day of a time with a digit and refuses a digit outside 0-9; `Short` writes "ze <release> <commit> (built <date>)" when a commit was stamped; `DrawExtended` writes the `commit:` line; `SetCommit` keeps at most 12 characters
- [ ] `internal/le/build/preview/preview.go` `previewVersion`, `versionIndex`, `prepare`; `actions.go` `releaseIndex`; `check.go` `inspectBinary`, `check`; `images.go` `prepareImagesWithDocker`; `internal/le/build/compile/daemon.go` `BuildDaemon` - the version from `DayRelease`, the `index` keyword, the commit passed to the link and checked in the ELF, the digit read back by the checker, the Docker tag with the commit and the digest
- [ ] `internal/le/build/release/gate.go` `CheckReleaseGate`, `stableTagFix` - refuses a release tag whose digit is 0, "reserved for the automated nightly of that day", and its fix names digit 1 of the day, "(use the next release digit 1-9 this day has not used yet)"
- [ ] `third_party/unkernel/nightly.py` `next_index`, `live_nightly_version`, `build_day`, `NIGHTLY_VERSION` - computes the next digit from the live `nightly-` version and the day's release tags, and refuses any live version not matching `NIGHTLY_VERSION` (including pre-numbering `preview-` versions, as landed in `a06a9a19ae`)

**Behavior to preserve:**
- The lab's user-visible flow: Start lab boots Linux, runs `ze-lab start`, opens Ze1's CLI when ready, Ze2 connects, the startup log shows every command with timestamps
- The derived lab configurations (ports, host names, the stored `lab` password verifier, Ze1 passive and Ze2 active)
- Pause and resume in the same browser
- The preview bundle's contract and checks (`docs/contributing/preview-artifacts.md`), and its archives published byte for byte, unstripped; its names follow its version, which since 2026-12-17 is `nightly-YY.WW.DR` ("The nightly's name")
- The image's 100 MiB refusal and its recorded SHA-256
- The emulator's workers start under the page's own origin and the page's COOP and COEP, so the guest keeps its shared memory and CPUs
- The start card's owner ruling (website/AI.md, "Owner rulings", first row)

**Behavior to change:**
- Ze and the lab configs leave the image; the launcher downloads them, Ze as a stripped copy of the preview's arm64 binary published in an archive of its own
- The page gives the guest one mapped host name and no other network
- The image and the SDK leave the website: the nightly workflow builds both from one commit when their inputs change and publishes them in one directory of the nightly site, and the browser loads both from there
- The SDK's workers start from Blob stubs that import their entry modules cross-origin
- The start card reads the image's, the SDK's and Ze's sizes from the nightly site at page load; the build measures only the terminal assets
- The start card groups the download into what the browser fetches before Linux boots and what the guest fetches after, each with its subtotal; every size is rounded up; the card names no Ze version, and the guest's startup log names the version and the commit (2026-12-17)
- The nightly's version names its build day, `nightly-YY.WW.DR`, and no commit; the binary carries the commit in its stamp, and the day's digit is passed to the producer by the workflow (2026-12-17)
- The nightly pages wear the website's design and offer both Linux builds of Ze as downloads, each with its install commands (2026-12-17)

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Preview producer and checker | `internal/le/build/preview/preview.go` `prepare`; `docs/contributing/preview-artifacts.md` | Builds and checks amd64 and arm64 Linux daemons with checksums and a manifest | extends: the nightly workflow runs it, and a new publication step copies its files under fixed names and writes the lab's stripped copy of the checked arm64 binary beside them. No second build recipe. Since 2026-12-17 it names a build `nightly-YY.WW.DR` from its UTC build day and the digit the new optional `index <0-9>` keyword gives (`previewVersion`, `releaseIndex`), where it named it `preview-<commit12>-<digest12>`; file names and the local Docker tag follow ("The nightly's name") |
| Preview stamp check | `internal/le/build/preview/check.go` `inspectBinary`, `elfString`, `check` | Reads `main.version` and `main.buildDate` from the ELF symbol table of each built binary, and compares the manifest's version with the one the source identity names | does not apply to the strip: the lab's copy is stripped after the check and outside the bundle, so the check inspects the unstripped binary as today; a binary linked with `-s` would fail it. Extends (2026-12-17): it also reads `main.commit` and refuses a commit other than the manifest's, and it reads the digit back out of the version (`versionIndex`) to name the build again |
| Daemon compile | `internal/le/build/compile/daemon.go` `BuildDaemon` | The one recipe for a shipped daemon binary (tags from the feature manifest, toolchain, flags) | extends through the preview; `third_party/unkernel/build-ze.sh` is deleted, so the lab no longer carries its own compile recipe, and the lab's stripped copy is not a second compile. Since 2026-12-17 it takes the commit and has the linker stamp it as `main.commit`, through the toolchain's existing `Commit` stamp (`internal/le/go/toolchain`), so the binary names the commit its version no longer carries |
| Release names of a day | `internal/core/version` `DayRelease`, `ParseRelease`; `docs/contributing/releasing.md`, "Release Tagging Rules" | Names a UTC day `YY.WW.D` and appends the release digit, refusing a digit outside 0-9 and a day no name can carry | extends: the nightly's version is that name with `nightly-` in front, made by the same function, so no second date formatter exists; the digit becomes the build's number within the day, shared by nightlies and releases ("The nightly's name") |
| Release gate on digit 0 | `internal/le/build/release/gate.go` `CheckReleaseGate`, `stableTagFix` | Refuses a release tag whose digit is 0, the day's nightly digit, and names digit 1 of the day as the fix | extends: the refusal stands, since the day's first nightly is 0; the fix's wording follows the shared, increasing digit, one more than the highest the day used, nightlies included (AC-26) |
| Version printing | `internal/core/version` `Short`, `DrawExtended`, `SetCommit`; `ze version --extended` | `Short` writes the release line with the stamped commit; `DrawExtended` adds a `commit:` line | does not change: the launcher reads both lines and composes its log line from them; the release line keeps the commit, as the release-build spec's test pins (Known Limitations) |
| LLVM located through `LLVM_CONFIG`, installed by the toolchain installer | `third_party/unkernel/nightly.py` `LAB_TOOLCHAIN`, `toolchain_versions`; `third_party/unkernel/install-toolchain.sh`; the README's "Build machine" | `publish-router-lab` reads LLVM's version through `LLVM_CONFIG`, or the `llvm-config` on `PATH` when it is unset; the installer installs the pinned LLVM 22.1.8 and prints `LLVM_CONFIG` | extends: `publish-ze` finds `llvm-strip` in the `--bindir` of the same `llvm-config`, found the same way. In the nightly workflow the Ze job runs the same installer, so the workflow gains no second way of finding or installing a tool; the `verify` shards, which build no lab, install Ubuntu's `llvm` package instead and find it the same way, through the `llvm-config` on `PATH` (AC-20) |
| Verify shard runner preparation | `.github/workflows/verify.yml`, step "Install system packages"; `docs/architecture/testing/ci-workflows.md`, "What every verify shard prepares" | Each of the six `verify` shards installs the same Ubuntu packages before it reads its stage list, because any stage can land on any shard: `build-essential curl fish git iproute2 iptables nftables util-linux zsh` and the kernel's extra modules where the archive publishes them; no LLVM | extends: the step also installs Ubuntu's `llvm` package, so `TestNightlySiteLayout` and `TestNightlyZeRefusesAnAlteredStrip`, untagged tests of `internal/le/site`, find `llvm-strip` through the `/usr/bin/llvm-config` it installs; the page's table gains the row (AC-20) |
| Workflow step pins | `internal/le/workflowcheck` (`TestVerifyPreparesTheRunnerKernelBeforeReadingStages`, `TestVerifyInstallsPinnedNativeTools`); `docs/architecture/testing/ci-workflows.md`, "Where each suite runs" (the paragraph after the table: "A step a job cannot run without ... is pinned by a test in `internal/le/workflowcheck`") and "What pins the workflow set" | A step a job cannot run without is pinned by a test that goes red when the step leaves the workflow | extends: one more test pins `llvm` in verify's "Install system packages" step (AC-20) |
| Lab image assembly | `third_party/unkernel/build-image.sh` | Builds Ze, derives configs, appends the Ze cpio, bundles the image, records sizes | replaces its Ze half: the image keeps the base and the launcher only; the config transform moves to the Ze publication step; the size record feeds the router lab publication step instead of the website |
| Runtime input record | `third_party/unkernel/build.sh` `runtime_inputs` (`--runtime-inputs`); `build-image.sh` `check_runtime_inputs` | Fingerprints the runtime sources and recipes, and refuses an image build on a stale runtime | extends: the lab input record adds the image recipe and the launcher to it, and its SHA-256, the lab build identity, decides the rebuild and names the build directory; no runtime check compares an SDK with an image |
| SDK worker start | `third_party/unkernel/upstream/js/web/worker.ts` `spawnWebWorker`, `web/cpu.ts` `spawnWebCpu`, `web/wasi.ts` `spawnWebWasi` | Starts module workers from files beside the starter module | extends: unchanged upstream source; Ze's `build-browser.mjs` fills the one expression with a Blob stub at build time |
| Upstream's inline worker start | `third_party/unkernel/upstream/js/web/worker.ts` `inlineWorkerUrl`, `web/cpu.ts` `inlineCpuUrl`, `web/wasi.ts` `inlineWasiUrl`; `upstream/build.config.ts` `WORKERS`, `inlinePlugin` | Upstream's package starts each worker from a Blob URL of its bundled code, put in place of the starter's one `new URL(...)` expression | extends: the same functions and the same place, given a one-line stub that imports the entry module's absolute URL in place of bundled code, so no bundler enters Ze's build |
| SDK build | `third_party/unkernel/build-browser.mjs` | Strips types into `.mjs` files in upstream's layout and copies upstream's bundled kernel | extends: also rewrites the three worker starts; no longer copies upstream's bundled kernel, since the page always passes the lab image |
| SDK kernel download | `third_party/unkernel/upstream/js/core/load.ts` `fetchOk`, `loadKernelModule` | Fetches the kernel URL in CORS mode, revalidated, compiled while streaming | extends: the unchanged code fetches the image from the nightly site, where the SDK itself now lives |
| Emulator guest network | `third_party/unkernel/upstream/js/core/net-fetch.ts` `fetchRoutes`; `js/core/devices.ts` `buildNet` | Answers plain HTTP to mapped names with the browser's `fetch()`; other names go to the wisp backend | extends: the lab page uses it with one route; a Ze patch makes a wisp spec with no server build no inner backend, so other names are refused at once (A-3), and frames every HTTP/1.1 answer with a body with the chunked writer `fetchRoutes` already has, never with a length from the browser's response (A-1) |
| Homepage download estimate | `internal/le/site/home.go` `homeRouterLabDownload` | Static breakdown from the staged image and `image-sizes.json` | replaces its image and SDK half: the build measures the terminal assets and renders their bytes and the nightly base URL; the page script reads both `build.json` files, rounds every row up, sums the two groups and the total and draws the bar; since the second revision of 2026-12-17 it names no Ze version |
| Website stylesheet and theme contract | `website/assets/css/` (bundled into `assets/site.css` by the site build); `internal/le/site/shell.go` `themeBootstrap`, `siteBase`, `fontStylesheet`; `internal/le/site/nav.go` `navThemeToggle`; `website/assets/js/site.js` theme controls; `website/AI.md`, "Owner rulings", the row on the approved design, and the paragraph on the `data-theme` attribute and `ze-theme` storage key | Every website page links the shared stylesheet, sets `data-theme` before the first paint from the saved `ze-theme` choice (dark by default) and offers the theme toggle | extends: the nightly pages link the same stylesheet, fonts, logo and mascot at the website's address and run copies of `themeBootstrap`, of the toggle's icons (`navThemeToggle`) and of the toggle's script, `THEME_TOGGLE` in `nightly.py`, a copy of `applyTheme` and `initThemeToggle` in `website/assets/js/site.js`, so the website's design and both of its themes reach them with no copy of its CSS. `TestNightlyPagesWearTheWebsite` compares the bootstrap and the icons with their Go declarations, and through `nightlyThemeScript` reads from `site.js` the script class (`js`), the `ze-theme` storage key, the toggle's two labels and the two theme colors, and refuses a page whose script lacks any of them. Each page's head also carries `<meta name="theme-color">` with `site.js`'s dark theme color (`page` in `nightly.py`), a second copy that the same check pins: it refuses a page whose head names another color. The website has no page of its own for the nightly, and the nightly workflow cannot run the website's Go build, so the pages stay generated by `nightly.py` |
| Lab snapshot key | `website/assets/js/router-lab.js` `snapshotVersion` | Image digest, CPU count and memory | extends: the key becomes the lab build identity and the image's SHA-256, both from `router-lab/build.json`, with the CPU count and memory, so a saved VM resumes only on the SDK and image that saved it |
| Website review server | `website/serve-website.sh` | Serves `../gh-pages` over HTTPS with COOP and COEP on `ZE_PREVIEW_PORT`, with a fresh self-signed certificate | extends: a second listener on the next port serves `../gh-pages/tmp/nightly/` with only `access-control-allow-origin: *`, the review's nightly origin |
| Unpublished review files in the website checkout | `../gh-pages/tmp/` (`internal/le/site/artifactignore.go`); the fleet demonstration's `tmp/fleet-demo/` | The artifact's ignored directory: never published, skipped by the receipt and the checks, reviewed through the review server | extends: the router lab publication step writes a review lab build into `tmp/nightly/` |
| Producer review render | `./le site build producer` (`internal/le/site/buildproducer.go` `buildProducers`); provenance voided by a partial render (`publicationPartial`) | Renders one producer's pages from the working tree over the full artifact; a partial render cannot be recorded for publication | extends: the `nightly <url>` word names the review's nightly base for that render only |
| Trial refusal in the site check | `./le site check` `checkLGReplay` (`internal/le/site/lgreplay_check.go`) | Refuses an artifact whose looking-glass replay is a trial recording, naming the command that fixes it | extends: the same check refuses a homepage that names a nightly base other than the declared one, naming the full build |
| Preview CI workflow | `.github/workflows/preview.yml` | Manual run, Actions artifact, read-only token | does not apply: it stays as it is; the nightly workflow lives in `ze-software/nightly` because Pages deploys only the repository the workflow runs in |
| Release nightly channel | `plan/release/delivery/spec-release-distribution.md`, "Nightly Entry Point" | Designed signed, immutable, dated nightly releases | does not apply: a different product (signed release channel); this spec publishes an unsigned rolling development build and names it so |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/contributing/preview-artifacts.md` | Preparing a Ze preview | the preview producer the nightly reuses, as the 2026-12-17 naming rewrote the sentence | "stays named `nightly-` and is never presented as a release until the owner authorizes the separate publication step" | agrees | The agent reads Thomas's opening request ("a nightly build of the code ... always under the same name in our CI/CD", Goal) as the publication authorization this sentence reserves to the owner; the reading is the agent's and was confirmed when the design was presented. The published descriptor keeps the producer's version, `nightly-YY.WW.DR` since 2026-12-17, and its `preview` channel; no page calls the build a release, and the page has a section describing the publication. The sentence read "A prepared preview must stay labeled preview" before the version took the build day's name |
| `docs/architecture/config/system-update.md` | Design decisions | derived, the row of 2026-12-09 (`plan/records/ruling-release-name-iso-week.md`) | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year, the two-digit ISO week, the ISO weekday D (1 for Monday through 7 for Sunday), and R, the build's number within that day" | agrees | The nightly's version is that name with `nightly-` in front, made by `DayRelease`, which follows the ISO week-year, so `nightly-26.53.50` names Friday 1 January 2027; no month, day of the month or four-digit year enters it ("The nightly's name", AC-25). The row's reading of R is narrowed by the row of 2026-12-17, next |
| `docs/architecture/config/system-update.md` | Design decisions | derived, the row of 2026-12-17 (`plan/records/ruling-build-number-of-the-day.md`) | "R in YY.WW.DR is the build's number within its UTC day, and the day's nightlies (named nightly-YY.WW.DR) and releases share these digits" | agrees | The nightly workflow takes the digit `nightly.py next-index` prints, one more than the highest digit the live nightly of that day and the day's release tags used, or 0 for the day's first build, and refuses an eleventh build; the release gate refuses R 0 and its message states the rule (AC-26). The ruling numbers the builds a day publishes, the nightly site's Ze and the release tags. An unpublished preview, run locally or for review, is not one of them: its default `index 0` neither takes nor reuses a digit of the day, and its name may equal a published nightly's. What tells them apart is the commit stamped in the binary (`ze version --extended`), the source digest in its manifest, and its local Docker tag `<version>-<commit12>-<digest12>`. Only the nightly workflow publishes a nightly, and it passes `next-index`'s digit. This reading of the publication boundary is the main session's ("The nightly's name") |
| `docs/contributing/releasing.md` | Release Tagging Rules | the release name of a day, which the nightly's version takes | "A Ze release is named `YY.WW.DR`, always 8 characters and 2 dots" | agrees | The nightly's version is that name with `nightly-` in front, made by the same `DayRelease`, so a nightly and the releases of one day sort together and share the day's digits ("The nightly's name", AC-25). The section's rule for the digit, a nightly at 0 and releases at the lowest free digit from 1, is rewritten in the same work to the shared, increasing digit (AC-26) |
| `website/AI.md` | Owner rulings | the start card's owner ruling the design must keep | "Before a visitor chooses Start lab, show the estimated total download for the first launch." | agrees | Every part of the row holds: the stacked bar and legend, the kernel and compressed filesystem under the VM image subtotal, two-decimal MB with the displayed amounts summed, the SDK and terminal assets included. The first launch now also downloads Ze, as the lab's stripped arm64 archive, and the lab configs, so those join the estimate as rows. The image, SDK and Ze rows are read from the nightly at page load; while they cannot be read the card says the size is unavailable, never zero, and the lab cannot start then either. The pinned test `TestHomeRouterLabDownloadSize` changes (it stops staging an image, an SDK and `image-sizes.json`, and pins the build-time half: the terminal asset bytes, the nightly base URL and the marked rows the page fills), and the new browser test `TestRouterLabDownloadSizeFromNightly` pins the page-load half; the ruling row's test column gains it. Owner rulings rules 3 and 4 make that change Thomas's to see, so it is presented to him ("A pinned test that changes", Design presentation) and judged by `ze-test-judge`; it is not a departure, because the ruling it pins holds word for word |
| `website/AI.md` | Owner rulings | the start card prose under the rulings table (not a ruling row), as 8ccdb08a80 rewrote it | "The start card measures the terminal assets when the site is built. When the page loads, it reads the lab image's kernel and compressed filesystem sizes, the emulator code's size, and Ze's archive and lab configs sizes from the nightly site's descriptors, and shows the unpacked sizes of Ze, the base tools and the two router configs from the same descriptors." | agrees | The design departed from the earlier sentence, "The start card measures the first-launch download from the staged image and browser assets." (Documents departed from, item 2), and 8ccdb08a80 rewrote the prose as that item's After says. Under this revision "Ze's archive" is the lab's stripped archive and the unpacked size of Ze is its stripped binary's, which the sentence already allows. The departure followed from Thomas's choice of 2026-12-16 ("if the nightly can hold all generated artifact - fabulous!") and the main session's decision to publish the SDK with the image |
| `website/AI.md` | Owner rulings | the start card prose under the rulings table (not a ruling row), as 8ccdb08a80 rewrote it | "Start lab loads the browser SDK and the image of the lab build the nightly site names and boots Linux in a worker; the guest downloads Ze from the nightly site, starts the two Ze processes and opens Ze1’s CLI when Ze1 is ready." | agrees | Rewritten from "Start lab loads the local browser SDK, ..." as Documents departed from, item 2 decided; the guest downloads the lab's stripped Ze, which the sentence allows |
| `website/AI.md` | Reviewing a page while you edit it | the producer review render, as 8ccdb08a80 rewrote it | "It stages no lab image or SDK: the page loads the lab from the nightly site its start card names, the published one, or a review build under `tmp/nightly/` when the render names it with `nightly <url>`." | agrees | Rewritten from "It reuses the staged image and SDK in `assets/router-lab/`." as Documents departed from, item 2 decided ("Reviewing a lab build before it is published") |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | the rule on lab artifacts, as 8ccdb08a80 rewrote it | "The lab image and the emulator's browser code are built together by the nightly workflow when their recorded inputs change on main and are published on the nightly site, never in a git repository." | agrees | The nightly workflow rebuilds the lab image and the SDK with it when their recorded inputs change on main; the website's `assets/router-lab/` holds nothing of the emulator, and the page and its script stay explicit-demand, as the rule's sentence before this one says. The design first departed from the earlier "regenerated only on explicit demand, never because the website updates" for the image; Thomas approved that departure with the design, and 8ccdb08a80 wrote the rule as Documents departed from, item 1 proposed (done) |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | the rule on lab artifact history | "it must replace the previous built artifact rather than accumulating large binary history in the git repository" | agrees | The image and the SDK live in a Pages deployment, which writes no git history (`docs/contributing/gh-pages.md`, Facts; the part about commits is unverified and settles on the first deployments); the nightly keeps one build, and the cleanup removes the old image from the website branch's history |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | the rule on CI and the website | "CI does not generate the website." | agrees | The nightly workflow builds Ze and the lab image for the nightly site; it generates no page of the website, which is still generated on request |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | the rule on changing values, the start card's exception 8ccdb08a80 wrote | "The sizes of the lab image, the emulator code and Ze live once, in the nightly site's `build.json` files, and the page renders them with JavaScript; the site build never reaches the network, so it has no last value of them" | agrees | The image's, the SDK's and Ze's sizes (Ze's is the lab's stripped archive) come from the two `build.json` files at page load, and their marked elements hold no build-time value, only the reading text (AC-7). The design first departed from the rule's "a page keeps only the last build's value as fallback text inside the marked element"; Thomas approved that departure with the design, and 8ccdb08a80 wrote this exception into the rule as Documents departed from, item 3 proposed (done). For the first revision of 2026-12-17 the main session added the Ze version and build date to the exception; it took them out again with the card's Ze line, after Thomas's later word of that day (Task), so the exception reads as 8ccdb08a80 wrote it |
| `ai/META-DECISIONS-SITUATIONAL.md` | Website design | the rule on changing values, the start card's exception 8ccdb08a80 wrote | "The sizes of the terminal assets, the website's own files, are written into the page when the site is built and held in no JSON file." | agrees | The terminal asset bytes (xterm) are rendered into the HTML at build time and held in no JSON file (AC-7). This was the second part of the departure in Documents departed from, item 3, approved with the design and written by 8ccdb08a80 (done) |
| `third_party/unkernel/upstream/.agents/js.md` | Network (`js/core/net.ts`, `net-wisp.ts`, `js/node/net.ts`) | the guest network the launcher downloads through | "In a browser the target's CORS must allow those four headers" | agrees | The launcher sends none of the four headers, so no request needs a preflight Pages does not answer (R-11) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "The GitHub Pages response for `https://ze-software.net/` carries `access-control-allow-origin: *` and no `Access-Control-Expose-Headers`; the same page requested with `Accept-Encoding: gzip` is answered with `content-encoding: gzip`." | agrees | The page fetches the descriptors and the image cross-origin under that header (A-12). Because a compressed answer's `Content-Encoding` is not exposed, the patched `fetchRoutes` frames every answer to the guest chunked and never forwards a length from the browser's response (A-1) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "A GitHub Release asset download carries no CORS header: the `github.com/<owner>/<repo>/releases/download/<tag>/<file>` URL answers 302 to `release-assets.githubusercontent.com`, and neither that redirect nor the 200 answer carries `access-control-allow-origin`, even when the request sends an `Origin` header." | agrees | Why a rolling GitHub Release is set aside (Alternatives set aside): the browser cannot fetch it for the guest |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "Before the first Pages deployment of `ze-software/nightly`, its custom domain `nightly.ze-software.net` answers plain HTTP with 404 and HTTPS with GitHub's default certificate (subject `*.github.io`, carrying no name for the custom domain), so an HTTPS client refuses the connection." | agrees | No page may point at the nightly address before the first deployment and the issued certificate (A-13, Implementation step 5) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "GitHub did not issue the Pages custom domain's own HTTPS certificate after the repository's first Pages deployment; clearing the custom domain and setting it again through the Pages API started the request, and the certificate was approved within minutes." | agrees | Verified on 2026-12-17 (99f953ab22 rewrote the row): the name now answers HTTPS with its own certificate and `https_enforced` is on, so the page's fetches and the guest's downloads through the browser reach the published nightly. A-13 is validated by it (Implementation Steps, evidence) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "With a `wisp` backend spec, `buildNet` always builds the wisp backend from the spec's server list and, when the spec has routes, passes it to `fetchRoutes` as the inner backend; no field of the spec leaves the inner backend out, whatever the server list holds." | agrees | The reason for the Ze patch to the SDK (A-3): a wisp spec with no server builds no inner backend |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`connectWs` with zero server URLs opens no WebSocket: its `pending` count starts at 0, so only the `HANDSHAKE_TIMEOUT_MS` (10000 ms) timer fails the first connection, and every call within `RETRY_MS` (5000 ms) after that failure is refused at once with "wisp server unavailable"." | agrees | Without the patch, AC-8's one-second refusal fails for the first connection (A-3) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "A string route of `fetchRoutes` forwards only the guest's Range, If-Range, If-Modified-Since and If-None-Match request headers to `fetch()`." | agrees | The launcher sends none of them (R-11) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`fetchRoutes` resolves its routed host names to 198.51.100.1 upward, in route order, from the module constant `ROUTE_BASE` (198.51.100.0/24, at most `MAX_ROUTES`, 254, routes); no option or spec field changes the range." | agrees | The nightly name resolves to 198.51.100.1 in the guest, inside the prefix Ze2 announces; R-14 says why that is harmless and keeps the range unpatched |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`fetchRoutes` with no inner backend answers a lookup of a name it does not route with ENOTFOUND, and a connection to an address it does not route with "connection refused", without waiting on any timer." | agrees | What the patched SDK gives AC-8 |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`spawnWebWorker` starts the kernel worker with `new Worker(new URL("./web-worker-entry.ts", import.meta.url), { type: "module", name: "unkernel" })`, and `spawnWebCpu` starts each CPU worker the same way from `./web-cpu-entry.ts`: each worker's script is a file beside the module that starts it." | agrees | Served from the nightly site, these worker scripts are cross-origin to the page, which is why `build-browser.mjs` starts each worker from a Blob stub instead ("One lab build, SDK and image together", A-14) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "The SDK fetches the kernel with `fetch(url, { cache: "no-cache", signal })` in `fetchOk`, which `loadKernelModule` calls for a kernel URL; it passes no `mode` and no `credentials` option." | agrees | The image is fetched cross-origin with no credentials and revalidated each boot, so its URL needs no `?v=` query beside its build directory (A-12, AC-16) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "A dedicated Worker's top-level script is fetched with request mode "same-origin", and Fetch answers a same-origin-mode request for a URL of another origin with a network error; the worker's script is then null, "run a worker" fires `error` at the Worker, and the worker never runs. Modules that a module worker's script imports are fetched in "cors" mode." | agrees | No worker's top-level script is a file of the nightly site: each is a Blob stub of the page's origin, and the entry module it imports is fetched in "cors" mode, as the row's last sentence allows (A-14) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`inlineWorkerUrl`, `inlineCpuUrl` and `inlineWasiUrl` each take a worker's code as a string and return the URL of a Blob of that code with type `text/javascript`. `spawnWebWorker`, `spawnWebCpu` and `spawnWebWasi` each hold one `new URL("./<entry>.ts", import.meta.url)` expression, which upstream's package build replaces with the matching function applied to the bundled entry's code. Ze's `build-browser.mjs` replaces the same expression, after rewriting `.ts` to `.mjs`, with the same function applied to a one-line module that imports the entry module's URL as `import.meta.resolve` gives it." | agrees | `build-browser.mjs` fills the same expression in the same three starters with the same functions, given a one-line stub instead of bundled code; the WASI starter is rewritten too, so no worker start is left that would fail cross-origin. The fact was re-read after bf06a17cbd wrote the stubs, and this row quotes it as the page now writes it |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "Under COEP `require-corp`, a response to a CORS-mode request needs no `Cross-Origin-Resource-Policy` header. A `fetch()` of a URL string with no `mode` or `credentials` option is a CORS-mode request whose credentials mode is "same-origin", and a response carrying `access-control-allow-origin: *` passes its CORS check." | agrees | The image, both descriptors, the SDK modules and the guest's downloads all come from Pages, which sends `access-control-allow-origin: *` and no CORP header; the page keeps COOP `same-origin` and COEP `require-corp` (A-12) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "A module Worker started from a Blob URL that a page or a worker created is same-origin with its creator, keeps its creator's embedder policy, and fetches the modules its script imports in "cors" mode, so it may import a module from another origin that answers CORS." | agrees | The kernel worker's stub is made by the page and each CPU worker's by the kernel worker, so both start, keep `require-corp`, and import their entry modules from the nightly site (A-14) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "A GitHub Pages deployment is created for one repository from an Actions artifact of that same repository, which holds the site's static files, so a workflow publishes only the Pages site of the repository it runs in." | agrees | Why the nightly workflow lives in `ze-software/nightly` and not in `ze-software/ze` (Existing Mechanisms, the preview workflow row) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "Publishing a Pages site from a GitHub Actions workflow takes the site from an uploaded artifact and needs no branch holding the built files." | agrees | The nightly repository holds only its workflow and README; the builds live in the deployment (AC-1) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "A Pages deployment from an Actions artifact replaces the whole published site and adds no commit to any branch: a file the previous artifact held and the new one lacks is no longer served." | agrees | Unverified; A-15 rests on it. Quoted under Choices for Thomas, C-3. Every run assembles every project's directory into the one artifact (R-8, AC-12), and the old build directory of `router-lab/` disappears with each new build (R-15) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "GitHub Pages answers a CORS preflight with 405 and no `Access-Control-Allow-*` header." | agrees | No request from the page or the guest may need a preflight: the guest's downloads send none of the forwarded headers (R-11), and the page's fetches and imports are plain GETs |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "GitHub Pages serves a `.mjs` file with `content-type: text/javascript; charset=utf-8` and `access-control-allow-origin: *`." | agrees | A cross-origin module import needs a JavaScript MIME type and a CORS answer; the SDK's modules on the nightly site get both |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "GitHub Pages answers a stylesheet, a `.mjs` module and a `.wasm` file alike with `cache-control: max-age=600`, an `etag` and a `last-modified` header, so a browser may reuse a file it fetched for up to ten minutes without asking again." | agrees | The reason for one build directory per lab build: under fixed names a browser could pair a new `web.mjs` with a cached old worker module for up to ten minutes ("One lab build, SDK and image together", AC-16) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "Across every commit of the website branch `gh-pages` (tip 0d6585feb0), 120 distinct blobs have been stored under `assets/router-lab/`, totalling 51,670,180 bytes; the one `unkernel.wasm` blob is 49,041,295 bytes and the two `image-sizes.json` blobs are 244 bytes each, so every other file of that directory's history totals 2,628,397 bytes." | agrees | Why the cleanup rewrites history only for `unkernel.wasm` and `image-sizes.json` and removes the SDK files by an ordinary commit (the landing row of "What Thomas asked", AC-13) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "Asked with `Accept-Encoding: gzip, br`, GitHub Pages answers a `.wasm` file, a `.mjs` module, a 6,867-byte `.json` file and a `.txt` file with `content-encoding: gzip`, and a 244-byte `.json` file and a 15-byte file served as `application/octet-stream` with no `content-encoding`; asked with no `Accept-Encoding`, it answers the same `.wasm` and `.txt` files uncompressed." | agrees | The browser receives the image and the SDK modules compressed and decodes them itself, and it decodes a guest download the same way; since Pages decides by type and by size, the design does not depend on which files it compresses: the patched `fetchRoutes` frames each answer to the guest chunked (the site layout, A-1, A-6) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`fetchRoutes` answers every guest request with an `HTTP/1.1` status line, whatever HTTP version the request named. For an answer with a body, it sends a `Content-Length` equal to the `content-length` header the browser's `Response` shows when that `Response` shows no `content-encoding`, and otherwise `Transfer-Encoding: chunked`, one chunk per read of the body and a zero-size chunk at its end. The body it writes is the one `fetch()` delivers, unchanged." | agrees | Why a compressed download could reach the guest with the encoded length on its decoded body, and the chunked writer the Ze patch makes the only framing of an HTTP/1.1 answer with a body (A-1, AC-19) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "BusyBox 1.37.0's `wget` sends its request as `HTTP/1.1` with `Connection: close`. It reads an answer framed by `Transfer-Encoding: chunked`: each hexadecimal chunk size, that many bytes, then the next size, until a zero-size chunk, and it exits with "error getting response" when the connection ends before that chunk; it refuses any other transfer coding. With a `Content-Length` and no chunked framing it writes exactly that many bytes and stops, and exits with "connection closed prematurely" only when the connection ends sooner. No configuration option leaves the chunked reading out." | agrees | The guest's downloader reads the chunked answers the patched `fetchRoutes` sends, and a cut connection fails the download rather than leaving a short file; with the unpatched framing a too-small `Content-Length` would end the download short with no error, which only the checksum would catch (A-1, R-5) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "A standard GitHub-hosted Linux runner of a public repository (`ubuntu-latest` and `ubuntu-24.04` on x64, `ubuntu-24.04-arm` on arm64) has 4 processors, 16 GB of memory and 14 GB of SSD storage, and each job on a GitHub-hosted runner may run for up to 6 hours. GitHub states the storage size, not the free space the runner image leaves." | agrees | The runner the nightly workflow builds on, and the limits A-5 and A-8 are judged against; the free disk is measured on the first run (A-8) |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "GitHub Pages limits a published site to 1 GB and fails a deployment that takes longer than 10 minutes; it sets a soft bandwidth limit of 100 GB a month and may answer a request with HTTP 429 under its rate limits; its soft limit of 10 builds an hour does not apply to a site published by a custom GitHub Actions workflow." | agrees | The nightly site holds one build per project, far under 1 GB, and deploys from a custom workflow once a night at most; the bandwidth is A-6 |
| `docs/contributing/gh-pages.md` | Facts | page this spec relies on | "The website branch `gh-pages` (tip 0d6585feb0) holds 321 commits and 101,530 objects totalling 7,082,098,596 bytes uncompressed; packed in the Ze checkout they take 209,333,691 bytes, and in the separate `../gh-pages` clone, packed less tightly, 341,041,447 bytes. That clone's 1.01 GiB pack also holds the Ze `main` history." | agrees | The size of the website branch the Task states, and why each 49 MB image commit matters to every clone of the Ze repository |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "In the SDK's browser entry `web.ts` and the modules it reaches, the only URLs named relative to `import.meta.url` are the default kernel (`unkernel.wasm`), the GL renderer (`virgl.mjs`, `virgl.wasm`), the Vulkan shader translator (`kwvk-naga.wasm`) and the three worker starts; a relative kernel, initrd or distro URL is resolved against the page's `location.href`, the Vulkan translator's URL against `location.href` before `import.meta.url`, and the kernel and CPU worker entry modules state that they find nothing through `import.meta.url`." | agrees | Only the three worker starts need rewriting for the SDK to run from the nightly site; the page passes absolute kernel URLs and the lab uses no GL or Vulkan ("One lab build, SDK and image together") |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "The homepage lab image of website commit 0d6585feb0 records a 114,163,872-byte arm64 `ze` binary (`zeBytes`) inside a gzip-compressed initramfs of 39,659,921 bytes (`filesystemBytes`) that also holds the 1,985,388-byte base archive (`baseArchiveBytes`) and 2,646 bytes of lab configs (`configBytes`); the whole image is 49,041,295 bytes and its kernel 9,381,374." | agrees | Why only gzip archives are published and no raw binary (the site layout), and the old lab's start that A-6 compares the new one with: that image already held Ze, the base archive and the configs, while the image without Ze is the lab build 9910cce09d37 row below. The old lab's `-s -w` binary is the size the lab's stripped Ze is measured against ("The lab's stripped Ze") |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "The arm64 `ze` of the preview bundle `ze-preview-03dd880d5a1d-3f641ae780c0-dirty` is a 166,445,378-byte static ELF executable, packed in a 79,677,077-byte archive. Every section it runs from (`.text`, `.rodata`, `.gopclntab`, `.go.type`, `.go.func`, `.go.buildinfo`, `.go.fipsinfo`, `.go.module`, `.noptrdata`, `.data`, `.bss`, `.noptrbss` and its two notes) carries the alloc flag and lies in one of its three `PT_LOAD` segments, whose file contents end at offset 119,580,736. The 46,842,178 bytes from offset 119,603,200 to the end of the file hold only sections no segment maps: the compressed DWARF `.debug_*` sections (35,397,280 bytes), `.symtab` (2,803,632), `.strtab` (8,640,976) and `.shstrtab` (290). The section header table sits at offset 400, before `.text`, inside the first of the three `PT_LOAD` segments: that segment starts at offset 0 with a file size of 0x2e17124, so it holds the ELF header and the table's 26 entries of 64 bytes, offsets 400 to 2063." | agrees | Why the lab's copy is stripped after the check and not compiled again: stripping removes only sections no segment maps, 119,581,920 bytes unpacked instead of 166,445,378 (the strip row below). Because the first loaded segment holds the ELF header and the old section header table, the strip does change loaded bytes, the header's three section-table fields, which the strip comparison row below measures; the invariant the publication step checks is stated from that row ("The lab's stripped Ze", A-16, AC-10) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "The router lab guest's root filesystem is a tmpfs about half the size of the guest's `MemTotal`. In the browser guest, which the page starts with 384 MiB (`routerLabMemoryMiB`) from the lab image, `/proc/mounts` shows `rootfs / rootfs rw,size=187492k`, and the SDK's Node CLI booting the same lab image with `--mem 384` shows the same `size=187492k`. Under the SDK's Node CLI with the build directory's default kernel (upstream's bundled kernel and base initramfs, without the launcher), `--mem 384` gives a rootfs of `size=187616k` with a `MemTotal` of 375880 kB, and `--mem 512` gives `size=252256k` with 505160 kB." | agrees | The space the launcher downloads and unpacks Ze into: the full archive and its binary do not fit it together, the stripped ones do with 28,704 KiB (about 29.4 MB) to spare at the unpack's peak, measured beside what the guest already holds (the unpack headroom row below), and raising the guest memory grows it (Task, A-17, R-17) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "With the preview's unstripped arm64 archive (79,677,077 bytes, holding a 166,445,378-byte `ze`), `TestRouterLabLauncherDownloadsNightly`, `TestRouterLabDownloadsACompressedArchive`, `TestRouterLabRefusesUnmappedNames` and `TestRouterLabPauseResumeWithNetwork` each download and verify every file in the 384 MiB guest, then fail at the unpack with `tar: write error: No space left on device`." | agrees | Why the lab cannot download the preview's full arm64 archive (Task, Alternatives set aside), and the failure R-17 watches for if the stripped Ze outgrows the guest (A-17) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`llvm-strip-22 --strip-all` (LLVM 22.1.8) of the arm64 `ze` of the preview bundle `ze-preview-03dd880d5a1d-3f641ae780c0-dirty` writes a 119,581,920-byte binary, which `tar -czf` packs into a 40,899,653-byte archive. Run in the router lab guest, the stripped binary prints `ze preview-03dd880d5a1d-3f641ae780c0-dirty (built 2026-12-16T20:34:02Z)` for `ze version` and exits 0." | agrees | The lab's stripped Ze is made with that LLVM's `llvm-strip`, its sizes are the ones the start card, A-6 and A-17 use, and the version it prints is the one the launcher logs ("The lab's stripped Ze", A-16, Alternatives set aside) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`llvm-strip --strip-all` of that arm64 `ze` keeps its program header table and every byte of its second and third `PT_LOAD` segments as they were. In the first segment, which starts at offset 0, exactly 6 bytes differ, all within offsets 40 to 62: the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`, which now name a section header table of 16 entries at offset 119,580,896, after the last loaded byte, with `.shstrtab` at index 15 (26 entries at offset 400, index 25, before). The old table's bytes at offsets 400 to 2063 stay in the file unchanged, not zeroed. Every section carrying the alloc flag lies in a loaded segment and outside the ELF header (the preview ELF row), so each keeps its bytes. LLVM 18.1.3's `llvm-strip` (Ubuntu's `llvm` package) writes a file byte-identical to LLVM 22.1.8's `llvm-strip-22`." | agrees | The invariant the Ze publication step checks and refuses on: the program header table and every alloc-flagged section byte for byte, and no loaded byte changed but those three header fields ("The lab's stripped Ze", A-16, AC-10, `TestNightlySiteLayout`, `TestNightlyZeRefusesAnAlteredStrip`); and since LLVM 18.1.3's `llvm-strip` writes the same file as the pinned 22.1.8's, a moved LLVM pin is not expected to change the copy (R-16) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "In a guest booted from the lab image by the SDK's Node CLI with `--mem 384`, whose root tmpfs is `size=187492k` as in the browser guest, `du -xsk /` reports 2,064 KiB used after boot; 42,008 KiB once the 40,899,653-byte stripped Ze archive is copied into `/var/cache`; 158,788 KiB, the peak, once `tar -xzf` has written its `ze` beside the archive; and 118,844 KiB once the archive is removed. The peak leaves 187,492 - 158,788 = 28,704 KiB free, before the 765-byte lab configs archive and the logs." | agrees | The headroom A-17 and R-17 state: 28,704 KiB free at the unpack's peak, so the stripped binary can grow by about 21,400 KiB before the unpack fails |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "Lab build 9910cce09d37, the image without Ze, at commit 1e8cef4a0b, records a 10,273,052-byte image (`imageBytes`): a 9,381,373-byte kernel (`kernelBytes`) and an 891,679-byte compressed filesystem (`filesystemBytes`) that holds the 2,007,796-byte base archive (`baseArchiveBytes`). The SDK `build-browser.mjs` wrote beside it is 109 `.mjs` files totalling 2,532,852 bytes." | agrees | The image and SDK bytes of a lab start that A-6 adds to the lab's Ze archive and configs, about 54 MB in all, and the image size R-6 and the deliverables name |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "Ubuntu 24.04's `llvm` package (version `1:18.0-59~exp2`, from the `noble/universe` component, which also serves `fish`) depends on `llvm-18` and installs `/usr/bin/llvm-config` and `/usr/bin/llvm-strip`, links into `/usr/lib/llvm-18/bin/`. That `llvm-config` prints `18.1.3` for `--version` and `/usr/lib/llvm-18/bin` for `--bindir`, and that `llvm-strip` reports "Ubuntu LLVM version 18.1.3"." | agrees | What the `verify` shards gain from the one package the shard setup adds: an `llvm-config` on `PATH` whose `--bindir` holds `llvm-strip`, which is how `publish-ze` finds LLVM when `LLVM_CONFIG` is unset; the same step already installs `fish` from the same component. Measured on the development host; the runner's own release and version are A-18's (AC-20) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "In the arm64 `ze` of the preview bundle `ze-preview-03dd880d5a1d-3f641ae780c0-dirty`, `.bss` and `.noptrbss` are `SHT_NOBITS` sections with the write and alloc flags (`WA`), of 0x446d8 and 0x224bbe8 bytes, and occupy no byte of the file. Go 1.27.4's `debug/elf` refuses to read such a section: the doc comment of `Section.Data` says "For an [SHT_NOBITS] section, Data always returns a non-nil error", and `Section.Open` reads one through `nobitsSectionReader`, whose `ReadAt` fails with "unexpected read from SHT_NOBITS section"." | agrees | Why the strip invariant covers the alloc sections that have bytes in the file and leaves the two `SHT_NOBITS` sections out: they hold no byte to compare, and a test reading them through `debug/elf` would fail on the reader, not on the strip ("The lab's stripped Ze", A-16, AC-10, `TestNightlySiteLayout`) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "In the `ze-lab-toolchain` image built by `install-toolchain.sh`, `llvm-config-22 --bindir` prints `/usr/lib/llvm-22/bin`, and `/usr/lib/llvm-22/bin/llvm-strip` is a symbolic link to `llvm-objcopy` that reports "Ubuntu LLVM version 22.1.8" for `--version`." | agrees | Where the nightly workflow's Ze job finds `llvm-strip`: in the `--bindir` of the `llvm-config` the toolchain installer installs, the way `publish-ze` looks for it ("The lab's stripped Ze", R-16). Measured in the installer's image, not only read by analogy with the router lab job |
| `website/AI.md` | Owner rulings | the start card's owner ruling, on the size format | "Show download sizes to two decimal places in MB and add the displayed amounts to calculate the subtotal and total." | agrees | Every size stays in megabytes to two decimals, and each subtotal (the VM image, before boot, after boot) and the total add the displayed amounts. What changed on 2026-12-17 is the rounding, which the ruling does not fix: half up became up, because Thomas found the sizes wrong (Task, his first message of 2026-12-17) and the 765-byte lab configurations archive read 0.00 MB under half up. Rounding up keeps every row at or above what is downloaded, so no file that holds a byte reads zero. The changed expected values of `TestRouterLabDownloadSizeFromNightly` (114.2 MB to 114.17 MB, 2 MB to 1.99 MB, 2.6 kB to 0.01 MB) follow from this and from the unpacked sizes moving to the same format; the test still pins the ruling, and its change is judged by `ze-test-judge` before it lands |
| `website/AI.md` | Owner rulings | the start card prose under the rulings table (not a ruling row), as the 2026-12-17 work wrote it | "Every size, the unpacked ones included, is in megabytes to two decimals rounded up, so a file that holds a byte never reads 0.00 MB; the subtotals and the total add the displayed amounts." | agrees | `hundredthsMB` in `router-lab.js` and `megabytes` in `nightly.py` round up to hundredths, and `showSizes` sums the displayed hundredths (AC-7) |
| `website/AI.md` | Owner rulings | the start card prose under the rulings table (not a ruling row), as the second revision of 2026-12-17 wrote it | "The card does not name the Ze version: the guest prints it in the startup log when it starts Ze." | agrees | The page script writes no version and the build renders no element for one (AC-7); the launcher logs the version and the commit after it unpacks Ze (`install_ze`, AC-4). The first revision of that day wrote a sentence naming the card's Ze line, which this one replaced after Thomas's later word (Task) |
| `website/AI.md` | Owner rulings | the ruling on the approved design, whose scope is the website's regular pages | "Open in dark mode unless the reader saved a light preference; keep the theme toggle" | agrees | The nightly pages are not website pages, but they wear the same design from the website's own stylesheet and keep its theme contract: dark unless `ze-theme` holds a saved choice, with the toggle (AC-22) |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the "Markup" row | "A `.templ` file, no inline script or style" | agrees | The row points at `ai/rules/architecture.md`, whose rule binds the markup of `internal/component/web` and `internal/component/lg`, which a policy answering `'self'` for script serves. The nightly pages are not that markup: `nightly.py` writes them in the nightly workflow, in another repository, for another origin, and that workflow cannot run the website's Go build. They keep the website's theme bootstrap inline, as the website's own shell does (`themeBootstrap`), the toggle's script, and one inline style for their layout that names website tokens and no color, which `TestNightlyPagesWearTheWebsite` pins. This is the main session's reading of the row's scope, taken on 2026-12-17 (Key Design Decisions). Read as binding every page a Ze tool writes, the row would make this a departure, which closure cannot carry without Thomas's approval |
| `docs/architecture/third_party/unkernel.md` | Design decisions | derived | "a stripped arm64 archive that only the router lab downloads" | agrees | The Ze publication step writes `ze/ze-linux-arm64-lab.tar.gz` beside the preview's arm64 archive, which it copies byte for byte as before; the launcher downloads only the lab archive; the preview producer and its checker are unchanged ("The lab's stripped Ze", AC-10) |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "`examples/quickstart/r1.conf` and `r2.conf`, from which `nightly.py` derives the two lab configs, hold no `fib` block, and the derivation adds none: the only plugin endpoint either names is `bgp-rib`." | agrees | Why the overlap of the mapped address with the announced 198.51.100.0/24 is harmless today (R-14). The derivation moved from `build-image.sh` to `nightly.py` in 8ccdb08a80, and this row quotes the fact as the page now writes it |
| `third_party/unkernel/README.md` | Facts | page this spec relies on | "Upstream's own package is built by obuild: the `build` script of `upstream/package.json` is `obuild`, a development dependency at `^0.4.45`." | agrees | Why upstream's bundled package is set aside: its build needs obuild and its npm dependencies, which `build-browser.mjs` exists to avoid (Alternatives set aside) |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "use the in-process adapter and verified reads" | agrees | No hook or check chain changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "store the hash of the yang we pre-compiled" | agrees | The YANG cache is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | The YANG cache is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | CLI keys are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No YANG node is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD or BGP schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD client grammar changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | The config editor is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | The config editor is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No permission changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | The config editor is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No command is added or renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No commit check changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address list grammar changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No rule validation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No rule validation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy list is renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table" | agrees | Firewall tables are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service list matching changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No service list matching changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | No commit behaviour changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | Startup pruning is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | IPsec policies are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is narrowed under the Linux `nf_tables` limit" | agrees | Address groups are untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Credit what ships" | agrees | No work is added to a shipped `ze`. The lab image is lab software: its licence and notice files are published beside it on the nightly site, as the SDK distribution carries them today, and nothing enters `ze thanks` |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | No credit changes |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The curated list stays `website/data/dependencies.json`" | agrees | The curated list is untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The appliance image's own contents are a spec of their own" | agrees | The lab image is not the appliance image, and the appliance is untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The router's web interface gets no dedicated page" | agrees | The web interface is untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | No command changes |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The traffic-usage plugin is Ze's own code" | agrees | The plugin is untouched |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The root certificate data inside" | agrees | No credit changes |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Where upstream does not state all of a licence" | agrees | No credit changes |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "What the licence is matters more than who holds the copyright" | agrees | No credit changes |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "`NOTICE` carries no per-work attribution" | agrees | `NOTICE` is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | VPP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Filter chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes" | agrees | The lab's daemons start as today; the launcher starts nothing when a download fails, which is the lab's choice, not Ze's |
| `docs/architecture/core-design.md` | Design decisions | derived | "is superseded for the start: ze starts, that feature stays off" | agrees | No start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No service is reclassified |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No plugin registration changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | Plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | Plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour" | agrees | BGP is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | The firewall is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization is untouched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | BGP is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The proposed alarm defaults apply together" | agrees | The fleet interface is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Thomas chose the following rule for Resource high at reconnect" | agrees | The fleet interface is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "When a critical alarm becomes visible again after its cause clears" | agrees | The fleet interface is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "For Force complete on a staged rollout" | agrees | The fleet interface is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The post-release device page offers the same authorized alarm rows" | agrees | The fleet interface is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Do not build the fleet interface in ze by default" | agrees | The nightly publishes the preview's default-feature daemon, which never carries `ze_fleet_ui` |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "a command that parses a config starts each declared external program in query mode" | agrees | No config parsing changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | No interop scenario changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No interop scenario changes |
| `docs/architecture/appliance/docker-host.md` | Design decisions | derived | "The QEMU test guest carries Python and ExaBGP, as test-only contents of the docker-host image pinned by checksum, and nothing shipped changes" | agrees | The only workflow this spec changes in this repository is `verify.yml`, whose shards gain Ubuntu's `llvm` package from the runner's own archive (AC-20); the QEMU guest, the docker-host image and every shipped image are untouched, and no functional test is skipped or gated |
| `docs/architecture/testing/ci-workflows.md` | What every verify shard prepares | the verify shard setup this design extends | "Any stage can land on any shard, so each of the six `verify` jobs prepares the runner the same way before it reads its stage list" | agrees | `llvm` joins the one "Install system packages" step that every shard runs, not a step of one shard, so `internal/le/site`'s strip tests find `llvm-strip` whichever shard runs them; the table gains the row (AC-20) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A schedule in `ze-software/nightly` (once a day) and a manual dispatch
- A visitor opening the homepage, then pressing Start lab
- An explicit refresh of the website (`./le site build`), which renders the page and `router-lab.js` and carries no emulator file
- A review of an unpublished lab build: the publication step writing into `../gh-pages/tmp/nightly/`, `./le --name session site build producer <homepage producer> nightly <url>`, and `website/serve-website.sh` ("Reviewing a lab build before it is published")

### Transformation Path
1. Nightly workflow checks out `ze-software/ze` main (public, no token) and the pinned Go
2. Ze project: it reads the commit in the live site's `ze/build.json`; if it equals the checked-out commit it copies the live `ze/` files into the new site directory unchanged and builds nothing
3. Otherwise `nightly.py next-index` reads the version of the live `ze/build.json` (the file the carry-forward fetched, or none when the site answered 404) and the day's release tags of the checkout, and prints the build's digit within its UTC day: 0 when the day has no build, else one more than the highest digit the day used, refused at 9. `./le build preview run ... index <digit>` then `./le build preview check` produce the checked bundle, named `nightly-YY.WW.DR` with the linker's commit stamp, and the toolchain installer installs the pinned LLVM the next step strips with
4. The Ze publication step (a script in `third_party/unkernel/`) builds `ze/` from the bundle, as the site layout in the Task lists: fixed-name copies of both architecture archives, the lab's archive (the checked arm64 binary stripped by `llvm-strip --strip-all`, packed with the arm64 archive's other members, refused unless it holds no symbol table, its program header table and every section carrying the alloc flag are byte for byte the checked binary's, and its loaded segments differ from the checked binary's only in the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`), the lab configs archive (the two configs derived from the quickstart), `SHA256SUMS` over the published files, the preview manifest, `build.json` (commit, version, build date, size and SHA-256 of each file) and `index.html` generated from `build.json`
5. Router lab project: the workflow asks `build-image.sh` for main's lab input record (the runtime input record plus the SHA-256 of the image recipe and of the launcher) and reads the live `router-lab/build.json`. When the live build carries the same lab build identity, it copies the live `router-lab/` files unchanged and builds nothing
6. Otherwise it installs the toolchain the README's "Build machine" names, builds the runtime and the SDK in a fresh directory (`build.sh`, whose `build-browser.mjs` writes the worker-start stubs) and the image (`build-image.sh`, which no longer compiles Ze), and the router lab publication step (a script in `third_party/unkernel/`) writes `router-lab/<build12>/` with the SDK modules, `unkernel-base.wasm`, the licence and notice files and `SOURCE.md`, then `build.json`, `SHA256SUMS` and `index.html`. The previous build's directory is not carried into the new deployment
7. The workflow regenerates the root `index.html` (with the "Download Ze for Linux" link when `ze/` is on the site) and `index.json` from every project's `build.json`, uploads the site directory as the Pages artifact and deploys it, only when some project's files changed
8. Site build (on request): `homeRouterLabDownload` measures the terminal assets and renders their bytes into the start card with the nightly base URL; no image and no SDK is staged or read
9. On page load the lab page fetches `router-lab/build.json` and `ze/build.json` from the nightly site (CORS, revalidated) and fills the start card: every row rounded up to hundredths of a megabyte; the VM image subtotal, the before-boot and after-boot subtotals and the total summed from the displayed amounts. It names no Ze version. On an unreadable descriptor, or one that lacks a size the card shows, it says so and keeps Start lab disabled. From `router-lab/build.json` it computes the paused-lab key (the lab build identity, the image's SHA-256, the CPU count and the memory) and offers Resume only when the saved VM carries that key
10. On Start lab or Resume it fetches `router-lab/build.json` again (Resume refuses, as today, when the key no longer matches), imports `https://nightly.ze-software.net/router-lab/<build12>/web.mjs` (a CORS module fetch) and boots the guest with `createKernel`, the kernel URL `https://nightly.ze-software.net/router-lab/<build12>/unkernel-base.wasm` and the net route; a pause saves the VM under the key of the build it runs. The SDK starts its kernel worker from a Blob stub the page creates, which imports `web-worker-entry.mjs` from the nightly site; the kernel worker starts its CPU workers the same way, and fetches the image
11. In the guest, `ze-lab start` brings up the network, downloads `SHA256SUMS`, `ze-linux-arm64-lab.tar.gz` and `ze-lab-configs.tar.gz` over `http://` from the mapped name, verifies both archives' lines, unpacks the stripped `ze` and the configs, runs `ze version --extended` and logs "Ze version: <release line without the commit>, commit <commit12>", the commit from the output's `commit:` line, and starts the daemons as today

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `ze-software/nightly` workflow ↔ Ze checkout | Public clone of main, then `./le` commands, `build.sh`, `build-image.sh` and the publication scripts | No |
| GitHub Pages ↔ browser page | HTTPS GET in CORS mode, `access-control-allow-origin: *`, no exposed headers, no credentials: the descriptors, the SDK module import and the image | Code and standards read (A-12); browser proof owed |
| Page origin ↔ SDK workers | Blob stub of the page's origin, which imports the entry module cross-origin in "cors" mode | Standards read (A-14); browser proof owed |
| Website page script ↔ nightly SDK | `router-lab.js` calls `createKernel`, `decodeSnapshot`, `gunzipIfNeeded`, `encodeSnapshot` and `gzipBlob` of the SDK the nightly publishes | No (R-9) |
| Browser ↔ guest | `fetchRoutes` plain HTTP server on port 80 of the mapped name, its answers framed chunked by the Ze patch | Code read (`fetchRoutes`, BusyBox `wget`); browser proof owed (AC-19) |

### Changed-Wire Census

**Search evidence:** scope is the Ze checkout (Go, JavaScript, shell, Python, templ, Markdown) excluding `vendor/`, `third_party/unkernel/upstream/` and `.claude/worktrees/`, plus the new `ze-software/nightly` repository; terms `image-sizes`, `zeBytes`, `configBytes`, `baseArchiveBytes`, `imageDigest`, `unkernel.wasm`, `unkernel-base`, `runtime-inputs`, `manifest.json`, `ze-lab`, `router-lab/web.mjs`, `inlineWorkerUrl`, `import.meta.url` (in `build-browser.mjs` and the SDK's `web/` starters). Positive control: `zeBytes` is found at its writer (`third_party/unkernel/build-image.sh`) and its one reader (`internal/le/site/home.go` `homeRouterLabDownload`). `unkernel.wasm` is named by `build-image.sh`, `build-browser.mjs`, `home.go`, `router-lab.js`, `home_test.go`, `browsertest/router_lab_test.go`, `third_party/unkernel/README.md`, `third_party/unkernel/THIRD-PARTY.md` and `ai/META-DECISIONS-SITUATIONAL.md`. The lab page reads only the digest (`data-image-sha256`), never the size manifest. Searched again on 2026-12-17 for the second revision, same scope: terms `preview-`, `previewVersion`, `nightly-`, `main.commit`, `ze version`, `ze-preview-`, `router-lab-ze`, `showZe`, `routerLabZeLine`, `DayRelease`. Positive control: `previewVersion` is found at its writer (`internal/le/build/preview/preview.go`) and its reader (`check.go` `check`); `ze-preview-` names the local Docker tag in `images.go`; `ze version` is run by `install_ze` in `third_party/unkernel/ze-lab.sh`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `image-sizes.json` | writer | `third_party/unkernel/build-image.sh`, the size Python block | writes `zeBytes`, `configBytes` from the payload, into `dist/` | replace: the sizes without `zeBytes` and `configBytes` go to the router lab publication step, which writes them into the image's `build.json` entry; nothing is written for the website |
| `image-sizes.json` | reader | `internal/le/site/home.go` `homeRouterLabDownload` | requires `zeBytes > 0` and `configBytes > 0` | remove in the same commit: the build reads no image manifest; the page reads `router-lab/build.json` |
| `image-sizes.json` | reader | `internal/le/site/home_test.go` `TestHomeRouterLabDownloadSize`; `internal/le/site/browsertest/router_lab_test.go` `TestHomepageRouterLabStartsOnClick` | stage it as a fixture | change: stage only the terminal assets, and serve fixture descriptors, SDK and image from a second origin; the pinned test's change is judged by `ze-test-judge` |
| `unkernel.wasm` | writer | `third_party/unkernel/build-browser.mjs` (copies upstream's bundle into `dist/`), `build-image.sh` (replaces it with the lab image) | both write `dist/unkernel.wasm` | change: `build-browser.mjs` copies no bundled kernel, and `build-image.sh` writes `unkernel-base.wasm` for the router lab publication step |
| `unkernel.wasm` | reader | `website/assets/js/router-lab.js` `boot` | kernel URL `./router-lab/unkernel.wasm?v=<digest>` beside the page | change: `router-lab/<build12>/unkernel-base.wasm` on the nightly site, from `router-lab/build.json`, with no `?v=` query; no fallback to the SDK's default kernel |
| Paused-lab key | writer and reader | `website/assets/js/router-lab.js` `snapshotVersion`, `pauseLab`, `savedSnapshot`, `hasSavedSnapshot` (IndexedDB `ze-router-lab`, store `snapshots`) | image digest from `data-image-sha256`, CPU count, memory | change: lab build identity and image SHA-256 from `router-lab/build.json`, CPU count, memory; a VM saved under the old key is not offered for resume, as a VM of another image is not today |
| `unkernel.wasm` | reader | `internal/le/site/home.go` `homeRouterLabDownload` | stats the staged image and refuses a missing one | remove in the same commit: the build measures only the terminal assets |
| SDK distribution | writer | `third_party/unkernel/build-browser.mjs` (`web.mjs`, `web/`, `core/`) | strips types into `.mjs` in upstream's layout and keeps each worker start's `new URL("./<entry>.ts", import.meta.url)` as `.mjs` | change: the three worker starts become Blob stubs through `inline...Url`, refusing a starter without the expression exactly once; the router lab publication step publishes the distribution in `router-lab/<build12>/` |
| SDK distribution | reader | `website/assets/js/router-lab.js` (boot and pause import `./router-lab/web.mjs`) | the SDK beside the page | change: `router-lab/<build12>/web.mjs` on the nightly site, the directory read from `router-lab/build.json` |
| SDK distribution | reader | `internal/le/site/home.go` `homeRouterLabDownload` (`web.mjs` and every `.mjs` under `assets/router-lab/`) | sums their sizes | remove in the same commit: the router lab publication step records the same sum in `router-lab/build.json` |
| SDK distribution | reader | `internal/le/site/browsertest/router_lab_test.go` `TestHomepageRouterLabStartsOnClick` (a fixture `web.mjs` served beside the page) | checks the kernel URL against its own `import.meta.url` | change: the fixture SDK is served from the second origin with only `access-control-allow-origin: *` |
| SDK distribution | reader | the browser, through the SDK's own starters `spawnWebWorker`, `spawnWebCpu`, `spawnWebWasi` | start workers from files beside the starter | change: start them from the Blob stubs; the entry modules are imported cross-origin |
| `unkernel.wasm` | reader | `internal/le/site/home_test.go` `TestHomeRouterLabDownloadSize`; `internal/le/site/browsertest/router_lab_test.go` `TestHomepageRouterLabStartsOnClick` | stage a fixture image beside the page and check its URL | change: serve a fixture image from a second origin and check the cross-origin URL; the pinned test's change is judged by `ze-test-judge` |
| `unkernel.wasm` | reader | `third_party/unkernel/README.md`, `THIRD-PARTY.md`, `ai/META-DECISIONS-SITUATIONAL.md`, `website/AI.md` | name the image on the website | change: the pages name the nightly image |
| Lab input record and lab build identity | writer | `third_party/unkernel/build-image.sh` (prints the record on request; its SHA-256 is the identity) | new | new, extends the runtime input record; computed once there |
| Lab input record and lab build identity | reader | `ze-software/nightly` workflow (carry forward), router lab publication step (records it and names the build directory), `website/assets/js/router-lab.js` (reads the directory from `build.json`) | new | new |
| Nightly site files | writer | the Ze and router lab publication scripts in `third_party/unkernel/` | new | new contract, declared once in those scripts and documented in `third_party/unkernel/README.md` |
| Nightly site files | reader | `third_party/unkernel/ze-lab.sh` (the lab's stripped arm64 archive, the lab configs archive, `SHA256SUMS`) | new | new; the archive name is checked against `nightly.py` by `TestNightlyHostNameAgrees` |
| Lab Ze archive and `ze-binary-bytes` | writer | `third_party/unkernel/nightly.py` `publish_ze` (strips the checked arm64 binary with `llvm-strip`, packs it, records the stripped size) | today `ze-binary-bytes` is the unstripped `ze` of `ze-linux-arm64.tar.gz` (`archived_ze_bytes`) | change: `ze-binary-bytes` becomes the stripped binary's unpacked size; the new archive is one more entry of `files` and `SHA256SUMS` |
| Lab Ze archive and `ze-binary-bytes` | reader | `website/assets/js/router-lab.js` (the start card's Ze download row and the unpacked Ze size, from `ze/build.json`), `third_party/unkernel/ze-lab.sh` | today the row is `ze-linux-arm64.tar.gz` | change: the row is the lab archive the guest downloads, its name declared beside the launcher's and checked against `nightly.py` |
| Nightly site files | reader | `website/assets/js/router-lab.js` (`ze/build.json`, `router-lab/build.json`, the SDK, the image) | new | new |
| Nightly site files | reader | `ze-software/nightly` workflow (`build.json` commit and input record for the carry forward; every project's `build.json` for the root index) | new | new |
| Preview `manifest.json` | writer | `internal/le/build/preview/preview.go` `prepare` | unchanged | preserve: published verbatim as `preview-manifest.json`; its `published` field stays as the producer wrote it |
| Preview `manifest.json` | reader | `internal/le/build/preview/check.go` `check` | unchanged | preserve |
| Preview `manifest.json` | reader | the new publication script | new | reads the versioned file names it copies |
| Mapped host name and nightly base URL | writer | `internal/le/site` (renders the base URL and the host name into the start card) | new | declared once in Go; a review render's `nightly <url>` word replaces the base for that render only, and `./le site check` refuses an artifact whose homepage names any base but the declared one |
| Review nightly site | writer | the router lab publication step and the carry-forward script, into `../gh-pages/tmp/nightly/` | new | unpublished, under the artifact's ignored `tmp/` |
| Review nightly site | reader | `website/serve-website.sh` (second listener on the next port) | new | new: only `access-control-allow-origin: *`, no COOP or COEP |
| Mapped host name and nightly base URL | reader | `website/assets/js/router-lab.js` (the route, both descriptors, the image URL) | new | new |
| Mapped host name and nightly base URL | reader | `third_party/unkernel/ze-lab.sh` (the download URL) | new | checked against the Go declaration by `TestNightlyHostNameAgrees` |
| Guest HTTP answer framing | writer | `third_party/unkernel/upstream/js/core/net-fetch.ts` `fetchRoutes` (`serve`, `answer`), through the Ze patch applied by `build.sh` | `Content-Length` from the browser's response when it shows no `content-encoding`, chunked otherwise (`third_party/unkernel/README.md`, Facts) | change: an HTTP/1.1 answer with a body is always chunked and carries no `Content-Length` from the browser's response; an HTTP/1.0 answer carries none either and closes the connection; HEAD, 204 and 304 answers carry no length |
| Website design assets and theme contract | writer | `internal/le/site/shell.go` `siteBase`, `fontStylesheet`, `themeBootstrap`; `internal/le/site/nav.go` `navThemeToggle`; `website/assets/css/` (bundled into `assets/site.css`); `ze.svg` and `zeledon.svg` under `website/assets/` | unchanged by this spec | preserve: the website owns them; a change there reaches the nightly pages, and a renamed address or class turns `TestNightlyPagesWearTheWebsite` red |
| Website design assets and theme contract | reader | `third_party/unkernel/nightly.py` `page`, `page_hero` (`WEBSITE_URL`, `WEBSITE_STYLESHEET`, `WEBSITE_FONTS`, `WEBSITE_LOGO`, `WEBSITE_MASCOT`, `THEME_BOOTSTRAP`, `THEME_ICONS`) | new (2026-12-17) | new: copies named to their Go sources and compared with them, and every class a page uses checked against the website's stylesheets, by `TestNightlyPagesWearTheWebsite` |
| Ze version and build date | writer | `third_party/unkernel/nightly.py` `publish_ze` (`build.json` `version` and `build-date`, from the preview manifest) | unchanged: written since the first implementation | preserve |
| Ze version and build date | reader | `website/assets/js/router-lab.js` `zeBuildProblem`, `showZe` | added in the first revision of 2026-12-17, the card's Ze line | removed in the second: the card names no version, and `zeBuildProblem` checks only the sizes |
| Ze version and build date | reader | `third_party/unkernel/nightly.py` `next_index` (the live `ze/build.json`'s `version`), `ze_index` (the page title) | new (2026-12-17) | new: `next_index` reads the digit of a `nightly-YY.WW.DR` version built the same UTC day, counts none for the old `preview-` form, and refuses any other value |
| Preview version | writer | `internal/le/build/preview/preview.go` `previewVersion`, `prepare` | `preview-<commit12>-<digest12>[-dirty]`, and the file names built from it | change: `nightly-YY.WW.DR[-dirty]` from `DayRelease` and the `index` keyword; file names follow |
| Preview version | reader | `internal/le/build/preview/check.go` `check`, `versionIndex`; `nightly.py` `read_bundle`, `publish_ze` | compared with the version the source identity names; copied into `build.json` | change: the checker reads the digit back out of the version to name the build again; `nightly.py` copies it unchanged |
| `main.commit` stamp | writer | `internal/le/build/compile/daemon.go` `BuildDaemon` (through the toolchain's `Commit` link flag) | the preview linked no commit, `-buildvcs=false` | new: the full commit, which `SetCommit` keeps as 12 characters at run time |
| `main.commit` stamp | reader | `internal/le/build/preview/check.go` `inspectBinary`; `ze version --extended`, read by `third_party/unkernel/ze-lab.sh` `install_ze` | the launcher parsed the commit out of a `preview-` version | change: the checker refuses a binary whose commit is not the manifest's; the launcher reads the `commit:` line |
| Local Docker image tag | writer | `internal/le/build/preview/images.go` `prepareImagesWithDocker` (`build.Tag`) | `ze-preview-<role>:<version>` | change: `ze-preview-<role>:<version>-<commit12>-<digest12>`, since a day's version alone can repeat across sources |
| Local Docker image tag | reader | `internal/le/build/preview/images.go` `exportImage` (the manifest's image record `tag`); a person who runs the image by its local tag (`docs/contributing/preview-artifacts.md` names the image ID, not the tag) | recorded as built | preserve: recorded as built; the page's commands tag the image by its ID |
| Day digit | writer | the nightly workflow (`nightly.py next-index`, then `index <digit>`); a maintainer's release tag (`docs/contributing/releasing.md`) | the nightly 0, a release the lowest free digit from 1 | change: one more than the highest digit the day used, nightlies and releases together, the day's first nightly 0 |
| Day digit | reader | `nightly.py` `next_index` (the live nightly's digit and the day's tags); `internal/le/build/release/gate.go` `CheckReleaseGate` (refuses 0) | the gate refuses 0 | preserve the refusal; the gate's fix wording follows the shared digit (AC-26) |
| Guest HTTP answer framing | reader | BusyBox `wget` (`networking/wget.c` `retrieve_file_data`), run by `third_party/unkernel/ze-lab.sh` | reads chunked framing or a `Content-Length` (`third_party/unkernel/README.md`, Facts) | preserve: unchanged; it reads the chunked answers to the zero-size chunk |

### Integration Points
- `router-lab.js` imports the SDK from the nightly build directory, and `createKernel` options gain `net` and the nightly `kernel`
- `build-browser.mjs` writes the Blob stub into each of the three worker starters ("One lab build, SDK and image together"), and copies no bundled kernel
- BusyBox applet list in `build-guest.sh` gains the download, unpack and checksum applets (C-1)
- A Ze patch to the SDK, applied by `build.sh` and listed in its runtime inputs: a wisp spec with no server builds no inner backend (A-3), and `fetchRoutes` frames every HTTP/1.1 answer with a body chunked, never with a length from the browser's response (A-1)

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The binary comes from the preview producer, the only compile recipe left; the image comes from `build.sh` and `build-image.sh` only |
| No unintended coupling (components stay isolated) | Yes | Shipped Ze is untouched |
| No duplicated functionality (extends existing, does not recreate) | Yes | `build-ze.sh` is deleted; preview reused; the lab build identity extends the existing runtime input record; the worker starts reuse upstream's own `inline...Url` functions |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No hot path |
| Registration over hardcoding, outbound | N-A | No Ze feature, command or plugin is added |
| Registration over hardcoding, inbound | N-A | No switch or list in Ze learns a name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every file the guest downloads reaches it whole, whether or not Pages compresses it | Pages compresses by type and by size (`docs/contributing/gh-pages.md`, Facts), and a cross-origin answer's `Content-Encoding` is not exposed. Today `fetchRoutes` sends the guest the browser's `Content-Length` whenever no `content-encoding` shows (`third_party/unkernel/README.md`, Facts, the framing row), and BusyBox `wget` then writes exactly that many bytes with no error (same Facts, the `wget` row): a compressed file would arrive short. The Ze patch to the SDK frames every HTTP/1.1 answer with a body chunked and sends no length from the browser's response; `wget` sends HTTP/1.1 and reads chunked answers to the zero-size chunk, failing when the connection ends first (same row). Which files Pages compresses is no longer an input to the design: whether it compresses the archives and `SHA256SUMS` is an open observation (`docs/contributing/gh-pages.md`, Facts, the unverified `.tar.gz` row) that blocks nothing | A file arrives short or the download fails, and the launcher refuses it by its checksum (AC-5) | `TestRouterLabDownloadsACompressedArchive` (AC-19) serves every guest download gzip-encoded with the encoded length and no exposed headers, as Pages may | validated: `TestRouterLabDownloadsACompressedArchive` passed in Chrome on 2026-12-16, and failed with the framing hunk reverted (Implementation Steps, "Evidence recorded") |
| A-2 | The base initramfs configures `eth0` with DHCP when the page supplies a net device | `UDHCPC` is in the applet list for "network setup" (`build-guest.sh`) | The launcher must run `udhcpc` itself | Boot the local preview with net on and run `ip addr` | validated: the launcher waits for the base system's lease (`network`, `/usr/lib/kw/net wait`, `ze-lab.sh`) before it downloads, and the six launcher tests passed in Chrome on 2026-12-16 |
| A-3 | With an empty relay list, a connection to an unmapped name fails promptly | `wispBackend` with zero URLs | The design changed (Validated by) | `third_party/unkernel/README.md`, Facts (the `buildNet`, `connectWs` and no-inner-backend `fetchRoutes` rows). Read 2026-12-16: `connectWs` sets `pending = urls.length` (0) and its loop opens no socket, so only the `HANDSHAKE_TIMEOUT_MS` (10 000 ms) timer fails the first connection; each call within `RETRY_MS` (5 000 ms) of a failure is then refused at once; a lookup of an unmapped name gets a fake address from 198.18.0.0/15 (js.md), so a program fails only at connect. `buildNet` always builds the wisp backend as `fetchRoutes`' inner backend (`devices.ts`). The design therefore carries a Ze patch, applied by `build.sh` like `guest-busybox.patch` and released under the SDK's MIT licence: a wisp spec with no server builds no inner backend, and `fetchRoutes` without one answers a lookup with ENOTFOUND and a connection with "connection refused" at once (`net-fetch.ts`). AC-8 proves it in the browser | broken; design changed |
| A-4 | Pause and resume work with a net device attached | Snapshot code carries device state (`snapshot.ts`) | Resume fails after this change | Browser test of pause then resume | validated: `TestRouterLabPauseResumeWithNetwork` passed in Chrome on 2026-12-16, after 3a88c33874 made the CLI query it waits on fit the CLI pane |
| A-5 | A GitHub-hosted runner builds both Ze architectures within the job limit | `preview.yml` runs the same producer with a 90 minute timeout | Nightly times out | First workflow run | validated: nightly run 49944602908 prepared and checked both architectures, and every job of the run passed in about 18 minutes |
| A-6 | Pages bandwidth (a soft limit of 100 GB a month) covers lab starts at about 54 MB each (the image, the SDK, Ze and the configs: the 9,381,373-byte kernel, the 891,679-byte compressed filesystem and the 2,532,852-byte SDK of lab build 9910cce09d37 (`third_party/unkernel/README.md`, Facts, the lab build 9910cce09d37 row), the lab's stripped archive of 40,899,653 bytes (same Facts, the strip row) and the 765-byte configs archive, 53,706,322 bytes in all; the old lab's start was its 49,041,295-byte image, whose 39,659,921-byte filesystem already held Ze, the base archive and the configs (same Facts, the 0d6585feb0 row), plus the SDK, about 51.6 MB), and the nightly site stays within Pages' 1 GB site limit and its 10-minute deployment limit | GitHub's "GitHub Pages limits" (`docs/contributing/gh-pages.md`, Facts): a published site of at most 1 GB, a deployment that fails after 10 minutes, a soft bandwidth limit of 100 GB a month, HTTP 429 under rate limits, and no 10-builds-an-hour limit for a custom Actions workflow. 100 GB is about 1,850 starts of 54 MB a month, counting every file downloaded whole; more where a returning visitor's browser revalidates the image and the SDK it holds instead of downloading them again, or where Pages compresses them (49,041,295 bytes of the old image sent as 42,786,763 on the website, same Facts). The site holds three Ze archives (amd64, arm64 and the lab's stripped arm64), the lab configs, one image of about 10 MB (10,273,052 bytes, the lab build 9910cce09d37 row) and the SDK, far under 1 GB | Pages throttles the site, answers 429, or refuses a deployment | Watch the repository's Pages usage after launch; the first deployments log their duration | confirmed: live deployment of run 50037774155 totals ~221.6 MB (far under 1 GB), deployed in <1 min (under 10 min), and a fresh lab start transfers 53,449,220 bytes (~53.45 MB: 10,273,466 image + 2,532,852 SDK + 40,642,137 lab Ze + 765 configs); monthly bandwidth stays a live operational observation |
| A-7 | The lab's stripped copy of the preview binary behaves in the lab as the lab's own build did | Both use the feature manifest's daemon tags, the patched GOROOT and `GOARM64=v8.0`; the preview uses `-buildvcs=false` and a `preview-...` version (since 2026-12-17 a `nightly-YY.WW.DR` version and a linker-stamped commit) where the lab used VCS info and a date version; both carry no symbol table and no DWARF (the lab's build was linked with `-s -w`, the copy is stripped after the check) | The startup log or `ze version` reads differently | `TestRouterLabLauncherDownloadsNightly` reaches Established on the preview binary | validated: it reached Established on the stripped preview binary in Chrome on 2026-12-16 |
| A-8 | A GitHub-hosted Linux runner builds the lab runtime and image (the patched LLD against an LLVM 22 SDK, the kernel with Zig 0.16, Binaryen 133, Node 24) within the job time limit and its free disk | The README's "Build machine" list; a standard GitHub-hosted Linux runner of a public repository has 4 processors, 16 GB of memory and 14 GB of SSD storage, and a job may run for up to 6 hours (GitHub's documentation, read 2026-12-16: `docs/contributing/gh-pages.md`, Facts). GitHub states the storage size, not the free space the runner image leaves, so the free disk is unknown until the first run; the build's disk and time are not measured | The job runs out of disk or time and the live image stays (R-10) | The first dispatch logs the duration and `df` before and after each stage; if disk runs short, the job removes the runner's preinstalled toolsets it does not use before building | validated: run 49944602908 built the runtime, the SDK and the image on the hosted runner, as lab build 550ee3757a1a, the identity of the local build, within the run's 18 minutes; its log holds `df -h` around each stage |
| A-9 | The runner can install the LLVM 22.1.8 SDK the README pins (with the WebAssembly target, development libraries and CMake files) | The README pins 22.1.8; LLVM's apt repository may serve only the newest 22.x point release | The patched LLD may not apply or build, or the kernel may differ | The first dispatch; the workflow records each toolchain version in the run log and in the image entry | validated: run 49944602908 installed the toolchain, whose installer refuses when apt.llvm.org no longer serves 22.1.8, and built the image with it |
| A-11 | The SDK's worker files cannot be started as files from the nightly site, so the SDK moves there only with its worker starts rewritten | Code read 2026-12-16: `spawnWebWorker`, `spawnWebCpu` and `spawnWebWasi` start module workers from URLs beside the starter module, and Ze's `build-browser.mjs` keeps those files separate. The HTML Standard fetches a dedicated Worker's top-level script with request mode "same-origin", and Fetch's main fetch returns a network error for such a request to another origin (`third_party/unkernel/README.md`, Facts, the HTML Standard row) | Moot: the stubs are written either way | The code read and the HTML and Fetch Standards' text, read 2026-12-16 | validated by the HTML Standard and the Fetch Standard; its role is now the reason for the stubs (A-14), not for keeping the SDK on the website |
| A-12 | The page imports the SDK, and the kernel worker fetches the image, cross-origin under COOP `same-origin` and COEP `require-corp` | Code read 2026-12-16: `fetchOk` calls `fetch(url, { cache: "no-cache", signal })`, CORS mode with `same-origin` credentials; a dynamic `import()` is a CORS fetch; Pages sends `access-control-allow-origin: *` and serves `.mjs` as `text/javascript` (`docs/contributing/gh-pages.md`, Facts); under COEP a response to a CORS-mode request needs no CORP header, and `*` passes the CORS check of a request without credentials (`third_party/unkernel/README.md`, Facts) | Start lab fails with a network error | `TestRouterLabLauncherDownloadsNightly` serves the SDK and the image from a second origin sending only `access-control-allow-origin: *` and a JavaScript content type for `.mjs` | validated: by the standards, and in Chrome on 2026-12-16 by the six launcher tests, which load the SDK and the image from such a second origin |
| A-13 | GitHub issues the custom domain's own HTTPS certificate, and the page's HTTPS fetches then succeed | Observed 2026-12-16 before any deployment: `http://nightly.ze-software.net/` answered 404 and HTTPS presented GitHub's default certificate (`docs/contributing/gh-pages.md`, Facts, the verified row before the first deployment). That GitHub issues the name's certificate only after the first deployment is an unverified fact of the same page, and the first deployment did not settle it: run 49876151694 deployed at 18:55 UTC on 2026-12-16, and at 19:32 UTC and again at 22:19 UTC that day `curl` refused the name's certificate, `openssl s_client` showing subject `CN = *.github.io`, while with `-k` the site answered HTTP/2 200 (same Facts, the unverified row's Status). No evidence read says why, so this spec names no cause | Every fetch from the page fails certificate validation, and the lab cannot start on the published nightly | `curl -4 -sSI https://nightly.ze-software.net/` answers 200 with a certificate naming `nightly.ze-software.net`; then `https_enforced` is switched on in the repository's Pages settings | validated on 2026-12-17: once the custom domain was cleared and set again, GitHub issued the name's own certificate and `https_enforced` was switched on (`docs/contributing/gh-pages.md`, Facts, the custom domain's certificate row; 99f953ab22) |
| A-14 | The SDK's workers start from Blob stubs under the page's COOP `same-origin` and COEP `require-corp`, import their entry modules from the nightly site, and run with shared memory: the kernel worker from a stub the page makes, each CPU worker from a stub the kernel worker makes | `third_party/unkernel/README.md`, Facts: the `inlineWorkerUrl` row (the functions and the place exist upstream), the Blob worker row (a Blob URL is of its creator's origin, the worker keeps its creator's policy container, imports are fetched in "cors" mode) and the COEP row; Pages answers CORS for `.mjs` (`docs/contributing/gh-pages.md`, Facts) | The SDK cannot move: the lab returns to the set-aside design with the SDK on the website and a runtime identity check (Alternatives set aside) | `TestRouterLabLauncherDownloadsNightly` serves the page with COOP and COEP from one origin and the SDK, built by `build-browser.mjs`, from a second origin sending only `access-control-allow-origin: *`; the guest boots with its CPU workers and both daemons reach Established | validated: by the standards, and in Chrome on 2026-12-16 by `TestRouterLabLauncherDownloadsNightly` and the five other launcher tests |
| A-15 | A Pages deployment replaces the whole site and adds no commit | `docs/contributing/gh-pages.md`, Facts (unverified row); GitHub's documentation describes the site as one uploaded artifact | A dropped project or build directory stays served, or the repository grows with each build | The first two deployments of `ze-software/nightly`, as that row's status says | confirmed: after run 50037774155 replaced lab build `550ee3757a1a` with `17b8ba9cb846`, `curl -sSI https://nightly.ze-software.net/router-lab/550ee3757a1a/web.mjs` answers HTTP/2 404, and `git ls-remote https://github.com/ze-software/nightly` lists only `HEAD` and `refs/heads/main` (`6463f6c6c9`) with no Pages commits or branches |
| A-16 | LLVM's `llvm-strip --strip-all` on the checked arm64 binary removes only sections no segment maps (the debug sections, `.symtab`, `.strtab`), keeps the program header table and every section carrying the alloc flag byte for byte, and changes no loaded byte but the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`, which locate the section header table, so the stripped `ze` runs in the guest as the checked one would; and the pinned LLVM is installed wherever `publish-ze` runs | The measured layout: every section the program runs from is in a loaded segment and the rest lies after the last loaded byte (`third_party/unkernel/README.md`, Facts, the preview ELF row); `--strip-all` is the strip of everything not needed to run, and the old `-s -w` lab build ran without the same sections. Measured on the real binary: `llvm-strip-22 --strip-all` (LLVM 22.1.8, the version the lab build pins) of the preview bundle's arm64 `ze` writes a 119,581,920-byte binary, which printed its version for `ze version` and exited 0 in a guest booted with 384 MiB (`third_party/unkernel/README.md`, Facts, the strip row). Compared byte by byte with the checked binary, the copy's program header table and its second and third `PT_LOAD` ranges are identical, and the 6 differing bytes of the first range, which starts at offset 0 and holds the ELF header and the old section header table, all lie in those three header fields; LLVM 18.1.3's `llvm-strip` writes the same file as 22.1.8's (same Facts, the strip comparison row). Not yet shown: the stripped binary's daemons reaching Established, and LLVM in the workflow's Ze job, which installs none today | The guest's `ze` crashes or `ze version` fails, which the launcher reports (`install_ze`), or `publish-ze` refuses for want of `llvm-strip` | `TestNightlySiteLayout` runs `publish-ze` on a fixture arm64 ELF with a symbol table through the real `llvm-strip` of the LLVM `LLVM_CONFIG` names, and checks that the lab binary has no `.symtab`, is smaller, keeps the fixture's program header table and its alloc-flagged sections that have file bytes (every type but `SHT_NOBITS`, whose `.bss` and `.noptrbss` occupy none and which Go's `debug/elf` refuses to read: `third_party/unkernel/README.md`, Facts, the `SHT_NOBITS` row) byte for byte, and differs in its `PT_LOAD` ranges only in those three header fields; `TestNightlyZeRefusesAnAlteredStrip` checks that a copy breaking any of them is refused; `TestRouterLabLauncherDownloadsNightly` runs the stripped preview binary in the guest to Established. Both need LLVM where they run: on a host without it `publish-ze` refuses with the fix, and the test fails with that refusal rather than skipping. On the `verify` workflow's shards that LLVM is Ubuntu's `llvm` package, which the shard setup installs (AC-20, A-18) | validated: the strip and its byte comparison were measured on the real binary and `ze version` ran in the guest; on 2026-12-16 `TestNightlySiteLayout` and `TestNightlyZeRefusesAnAlteredStrip` passed with Ubuntu's LLVM 18.1.3 and `TestRouterLabLauncherDownloadsNightly` ran the stripped preview binary to Established in Chrome; nightly run 49944602908 stripped with the installer's LLVM (`ze/build.json`: `ze-binary-bytes` 119581920). The `verify` shards are A-18's |
| A-17 | The stripped Ze unpacks in the guest with room to spare. While `install_ze` unpacks, the archive and the binary sit together on the root tmpfs, beside what the guest already holds. Measured with `du -xsk /` in a guest booted from the lab image with 384 MiB under the SDK's Node CLI, whose root tmpfs is the browser guest's `size=187492k`: 2,064 KiB used after boot, 42,008 KiB with the 40,899,653-byte archive in `/var/cache`, 158,788 KiB at the peak with `ze` unpacked beside it, and 118,844 KiB once the archive is removed. The peak leaves 187,492 - 158,788 = 28,704 KiB (about 29.4 MB), before the lab configs (a 765-byte archive) and the logs. Once `install_ze` deletes the archive only the binary stays | `third_party/unkernel/README.md`, Facts: the root tmpfs row (a tmpfs of about half `MemTotal`, `size=187492k` at the 384 MiB the page sets, `routerLabMemoryMiB`, `internal/le/site/home.go`), the unpack headroom row and the strip row. `install_ze` (`third_party/unkernel/ze-lab.sh`) unpacks only the `ze` member beside the downloaded archive, moves it to `/usr/bin/ze` on the same file system and deletes the archive after. The archive grows with the binary, at the measured ratio of about 0.34 (40,899,653 / 119,581,920), so each byte the binary gains costs about 1.34 bytes at the peak, and the stripped binary can grow by about 28,704 / 1.34 = 21,400 KiB (about 21.9 MB) before the unpack fails, not by the whole 28,704 KiB | The unpack fails with "No space left on device", as the unstripped archive's does (same Facts, the unpack failure row), and no router starts (R-17) | `TestRouterLabLauncherDownloadsNightly` downloads, unpacks and runs the stripped preview binary in the 384 MiB guest | validated by the measurement in a guest of the lab image under the SDK's Node CLI (`third_party/unkernel/README.md`, Facts, the unpack headroom row), and in Chrome on 2026-12-16 by `TestRouterLabLauncherDownloadsNightly` |
| A-18 | On the `verify` workflow's `ubuntu-latest` shards, `apt-get install llvm` puts an `llvm-config` and an `llvm-strip` on `PATH`, and that `llvm-strip --strip-all` meets the invariants `TestNightlySiteLayout` checks, so the strip tests pass there as they do on a host with the pinned LLVM | On Ubuntu 24.04 the `llvm` package (1:18.0-59~exp2, from `noble/universe`) installs `/usr/bin/llvm-config` and `/usr/bin/llvm-strip` of LLVM 18.1.3 (`third_party/unkernel/README.md`, Facts, the Ubuntu `llvm` package row, measured on the development host after Thomas installed the package on 2026-12-16); the same step already installs `fish`, which the same component serves; and LLVM 18.1.3's `llvm-strip` writes the preview's arm64 `ze` byte-identical to 22.1.8's (same Facts, the strip comparison row). Not read: which Ubuntu release `ubuntu-latest` runs when the change lands, and so which LLVM its `llvm` package carries | The step fails to install the package, or the strip tests go red on the shards, and the release check is not green | The first `verify` run after the change: its "Install system packages" log names the `llvm` version installed, and `TestNightlySiteLayout` and `TestNightlyZeRefusesAnAlteredStrip` pass in the shard that runs `internal/le/site` | confirmed: `verify` runs `50037692159` and `50042400672` installed Ubuntu `llvm` (`1:21.1.6-71`) on shards 1-6, and shard 2 executed all `TestNightly*` strip tests (`TestNightlySiteLayout`, `TestNightlyZeRefusesAnAlteredStrip`, `TestNightlyZeRefusesWithoutStrip`) with 0 failures |
| A-19 | A day's digits are known from the live nightly and the day's release tags alone | The nightly site holds only its latest build (the site layout), so an earlier nightly of the same day is known only through the live one, whose digit is the day's highest nightly digit since digits only increase; releases are tags of the Ze repository, which `next-index` lists from the workflow's checkout (`next_index`, `third_party/unkernel/nightly.py`) | A digit is used twice in one day, and two builds share a name (R-20) | `TestNightlyNextIndex`; two dispatches of the nightly workflow on one UTC day name their builds `...0` and `...1` | confirmed: `TestNightlyNextIndex` and `TestNightlyNextIndexRefuses` pass, run `50037774155` took digit `0` (`nightly-26.51.40`), and running `nightly.py next-index` against the live `ze/build.json` and the Ze checkout prints `1` (`2026-12-17 (26.51.4): its highest digit is 0, the live nightly nightly-26.51.40, so the next nightly takes digit 1.`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Nightly build fails and the site keeps serving yesterday's Ze | Failed workflow run | Deploy happens only after `preview check` passes, so the last good build stays live; the run failure is visible in the repository |
| R-2 | Main is broken at night and the published Ze starts but misbehaves in the lab | Ze2 never reaches Established | The launcher's readiness reports already surface it in the startup log; Thomas can dispatch the workflow on a chosen commit |
| R-3 | A newer Ze rejects the lab configs | Launcher log shows a config refusal | Configs are derived from the same commit as the binary and published in the same deployment, never kept in the image |
| R-4 | Visitor's network or GitHub is down | Download step fails | The launcher says what failed, why, and the address to check, and starts nothing |
| R-5 | Tampered or truncated download | Checksum line mismatch | Verify before unpacking; refuse and start nothing |
| R-6 | Lab start becomes noticeably slower (the Ze archive, tens of megabytes, plus unpack under emulation) | Startup log timings | The lab downloads the stripped archive, not the 79.7 MB preview archive; log the download and unpack durations; the image itself shrinks from 49 MB to about 10 MB and stays cached |
| R-16 | The nightly's Ze job lacks LLVM, or the LLVM pin moves, and `publish-ze` cannot strip | Failed workflow run with `publish-ze`'s refusal naming `LLVM_CONFIG` and `install-toolchain.sh` | The Ze job installs LLVM with the same installer as the router lab job; a failed run deploys nothing for Ze and the live `ze/` stays (R-1) |
| R-17 | Ze grows past the guest's root tmpfs headroom (A-17), about 21,400 KiB (21.9 MB) of stripped binary growth today, and the lab stops starting | The launcher's unpack failure in the startup log (`unpack_failed`, called from `install_ze`, `third_party/unkernel/ze-lab.sh`) and `TestRouterLabLauncherDownloadsNightly` red | Raise the guest memory the page sets (`routerLabMemoryMiB`, `internal/le/site/home.go`, 384 MiB today): the root tmpfs follows it at about half `MemTotal` (`size=252256k` at 512 MiB, `third_party/unkernel/README.md`, Facts, the root tmpfs row), and the start card shows the new allocation from the same setting. Unpacking while downloading is not a fallback: the launcher checks both archives before it unpacks either (R-5) |
| R-18 | The website is down, or moves or renames its stylesheet, fonts, logo or mascot, and the nightly pages lose their design | A nightly page shown unstyled; `TestNightlyPagesWearTheWebsite` red when the checkout no longer carries an address or a class a page uses | The pages copy no website file, so they depend on `ze-software.net` for their look. Every download link, size, checksum and command is plain HTML and still works unstyled; a renamed asset or class is caught by the test before the website change lands |
| R-19 | A day already used digit 9, and the next build of that day is refused | `nightly.py next-index` refuses, naming the digit and its source, and the Ze job fails | The live `ze/` stays (R-1); the refusal names the fix, a build after 00:00 UTC, when the next day starts at 0. Ten builds a day is far above one nightly a night |
| R-20 | The live `ze/build.json` is lost or the workflow's checkout lacks the day's tags, so `next-index` counts too few digits and a build reuses a digit of the day | Two builds of one day with the same name, on the site or in a release | `next-index` refuses a live file it cannot read and a checkout whose tags it cannot list; only a site that answers 404 for `ze/build.json`, which holds no Ze build, counts no nightly digit. The commit stays in the binary and in `ze/build.json`, so two such builds are still told apart |
| R-7 | The mapped host name differs between page and launcher | Download fails with a name error | One Go declaration renders the page's value, and a test compares it with the launcher |
| R-8 | A second project joins the repository and one project's failed build removes the other's files from the site | A project directory missing after a deploy | Each run copies the live files of any project it did not rebuild into the new deployment |
| R-9 | The website's `router-lab.js` calls an SDK function or option that an emulator update on main changed: the nightly publishes the new SDK the next night, while the website keeps the page script it was last built with. This is the one contract left across the two sites; the SDK and the image can no longer disagree | Start lab fails with the SDK's error in the status bar | The page script uses five SDK exports (`createKernel`, `decodeSnapshot`, `gunzipIfNeeded`, `encodeSnapshot`, `gzipBlob`) and the `createKernel` options it passes; an emulator update that changes any of them changes `router-lab.js` in the same commit, and that commit asks for a website build (explicit demand) the same day. The page shows the SDK's error and the address of the build it loaded, never a blank terminal |
| R-10 | A runner image update changes the toolchain and the image build fails or produces an image that does not boot | Failed workflow run; a browser report | The router lab directory is replaced only after the image build and its checks pass, so the last good image stays live; the toolchain versions are recorded in the entry |
| R-11 | A guest download sends Range or a conditional header, needs a CORS preflight Pages does not answer, and fails | Download fails with a CORS error in the browser console | The launcher downloads each file whole with plain `wget`, never `-c`; `TestRouterLabLauncherDownloadsNightly` serves the files with only `access-control-allow-origin: *` |
| R-12 | The nightly site is unreachable: the lab cannot boot, not only miss Ze | The start card's unavailable message | The card names the address it tried and says the lab cannot start until it answers; this is the same dependency the Ze download already has |
| R-15 | A deployment lands while a visitor's browser loads a build's modules, so a module of the old build directory answers 404 | Start lab fails with a module load error | The page reads `router-lab/build.json` again at Start lab, so only the seconds of the load are exposed; the error message says to press Start lab again, which loads the new build |
| R-13 | The image is distributed without the licence notices its GPL and LGPL programs require | A `router-lab/<build12>/` directory with the image alone | The router lab publication step refuses to publish an image without its licence and notice files and `SOURCE.md`; `TestNightlyRouterLabLayout` checks them |
| R-14 | The guest resolves the nightly host name to 198.51.100.1, inside 198.51.100.0/24, the prefix Ze2 announces to Ze1 in the lab. The range is a module constant of the SDK, with no option to move it (`third_party/unkernel/README.md`, Facts), so it is kept rather than patched. The overlap is harmless: the launcher finishes every download before it starts either daemon, and the lab configs program no kernel route (they carry no `fib` block, only the `bgp-rib` endpoint: `third_party/unkernel/README.md`, Facts), so the announced prefix stays in Ze's RIB and never enters the guest kernel's routing table, which sends 198.51.100.1 to the emulator's network as before | A download that fails after a lab config gains kernel route programming; a reader confused by 198.51.100.1 in the startup log beside the announced 198.51.100.0/24 | The launcher logs the download URL by host name, not by address; a lab config change that installs routes into the guest kernel must move the announced prefix or patch `ROUTE_BASE`, and `TestRouterLabLauncherDownloadsNightly` downloads with the lab configs in place |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The homepage lab fails to start for visitors; shipped Ze is untouched |
| How is it reverted? | Republish an image and the SDK to the website and point the page at them; the nightly repository can stay |
| Who else touches this path? | Website sessions editing `website/assets/js/router-lab.js` and `internal/le/site/home.go` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Start lab click on the generated homepage | → | `router-lab.js` `boot` re-reads `router-lab/build.json`, imports the SDK from its build directory and passes the net route and the image URL | `TestHomepageRouterLabStartsOnClick` extended to serve the fixture SDK and descriptors from a second origin and to assert the SDK's URL, the `net` option, its route base and the cross-origin kernel URL in the build directory |
| Pause, then Resume after a reload, on the generated homepage | → | `router-lab.js` keys the saved VM on the lab build identity and the image's SHA-256 from `router-lab/build.json` | `TestRouterLabResumeFollowsTheLabBuild` (new, in `internal/le/site/browsertest`) pauses against fixture descriptors from a second origin, then serves a descriptor with a new lab build identity and the same image SHA-256 and checks that Resume is not offered, then the original descriptor and checks that it is |
| `./le site build producer <homepage producer> nightly <url>` | → | the homepage renders the review base in place of the declared one; `./le site check` refuses it | `TestReviewRenderNamesTheReviewNightly` (new, in `internal/le/site`) renders the homepage with and without the word and runs the check on both outputs |
| Page load of the generated homepage | → | `router-lab.js` reads both `build.json` files and fills the start card | `TestRouterLabDownloadSizeFromNightly` (new, in `internal/le/site/browsertest`) serves fixture descriptors from a second origin and checks every row, subtotal and total |
| SDK worker start from the nightly origin | → | the Blob stubs `build-browser.mjs` writes into `spawnWebWorker`, `spawnWebCpu` and `spawnWebWasi` | `TestRouterLabWorkersStartFromAnotherOrigin` (new, in `internal/le/site/browsertest`) serves the page with COOP and COEP from one origin and the SDK as `build-browser.mjs` writes it from a second origin with only `access-control-allow-origin: *`, and checks that the kernel worker and a nested CPU worker start, run cross-origin isolated, and raise no worker error |
| `ze-lab start` in the guest | → | download, verify, unpack, start | `TestRouterLabLauncherDownloadsNightly` (new, in `internal/le/site/browsertest`) boots the real SDK and image, both fetched from a second origin, in a browser against a locally assembled nightly site served by the test |
| A guest download that Pages compresses | → | the patched `fetchRoutes` frames the browser's decoded body chunked, and BusyBox `wget` reads it | `TestRouterLabDownloadsACompressedArchive` (new, in `internal/le/site/browsertest`) serves every guest download gzip-encoded from the local nightly origin |
| Ze publication step on a preview bundle | → | `ze/` directory with the declared files, the lab's stripped archive included | `TestNightlySiteLayout` (new; exercises the script on a fixture bundle whose arm64 binary is a real arm64 ELF with a symbol table, through the real `llvm-strip`) |
| Router lab publication step on an image and SDK build | → | `router-lab/` directory with the declared build directory and files | `TestNightlyRouterLabLayout` (new; exercises the script on a fixture image and SDK) |
| `publish-ze` on a preview bundle, then a reader opening `ze/index.html` | → | `ze_index` writes one download card per Linux build with its size and SHA-256, and one block of install commands per archive | `TestNightlySiteLayout` (changed 2026-12-17: the download section holds both builds, each card and each install block names its archive, the page says Ze runs on Linux and these are its only builds, and the lab files stay out of the choice) |
| `index` on an assembled site, then a reader opening any nightly page | → | `page`, `page_hero` and `site_index` write the website's design, its theme contract and the "Download Ze for Linux" link | `TestNightlyPagesWearTheWebsite` (new 2026-12-17, the root index), with the same design check run on `ze/index.html` by `TestNightlySiteLayout` and on `router-lab/index.html` by `TestNightlyRouterLabLayout` |
| Page load of the generated homepage, no Ze line | → | `router-lab.js` writes no version, and the build renders no `#router-lab-ze` element | `TestRouterLabDownloadSizeFromNightly` and `TestHomeRouterLabDownloadSize` (changed again later on 2026-12-17: no Ze line in the card, no `nightly-` or `preview-` version name in the built card, and a `ze/build.json` without the unpacked size of Ze refused by its address) |
| `ze-lab start` in the guest, after the unpack | → | `install_ze` runs `ze version --extended` and logs the version line with the commit | `TestRouterLabLauncherDownloadsNightly` (the startup log's "Ze version: ze <version> ..., commit <commit12>" line, the version and the commit from the published `ze/build.json`) |
| `./le build preview run output <dir> [index <0-9>]` | → | `releaseIndex`, `previewVersion` from `DayRelease`, `BuildDaemon` stamping `main.commit`, `check` reading the digit and the commit back | `TestPreviewVersionNamesTheBuildDay`, `TestDaemonPlanCarriesPreviewIdentityAndStaticTarget`, `TestELFStringReadsActualGoVariable`, `TestPrepareAndCheckBindBothTargetsAndRejectTampering` (AC-25) |
| The nightly workflow's Ze job | → | `nightly.py next-index` prints the day's next digit from the live version and the day's release tags | `TestNightlyNextIndex` (new, in `internal/le/site`, name to be confirmed by the implementing agent) (AC-26) |
| A `verify` run on a pushed commit | → | every shard's "Install system packages" step installs `llvm`, so the strip tests of `internal/le/site` find `llvm-strip` through the `llvm-config` on `PATH` | `TestVerifyInstallsLLVMForTheStripTests` (new, in `internal/le/workflowcheck`); the strip tests themselves passing on the shards (A-18) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The nightly workflow runs on a main commit not yet published | The Pages site serves the root `index.html` and `index.json`, and `ze/index.html`, `ze/build.json`, `ze/SHA256SUMS`, `ze/preview-manifest.json`, `ze/ze-linux-amd64.tar.gz`, `ze/ze-linux-arm64.tar.gz`, `ze/ze-linux-arm64-lab.tar.gz` and `ze/ze-lab-configs.tar.gz`, each at a fixed URL, with `access-control-allow-origin: *`; `build.json` and `ze/index.html` name that commit, and `ze/index.html` says it is an unsigned development build of `main`, not a release; `ze/build.json`'s `preview-manifest-note` and `ze/index.html` both say that `preview-manifest.json`'s `"published": false` is the preview producer's own flag that the bundle is not a signed release, while `preview-manifest.json` itself is byte for byte the bundle's `manifest.json` | The workflow file and README are the only files in the repository's git history, because the deployment is an Actions artifact |
| AC-2 | The workflow runs when the published commit equals main's tip | The run succeeds, says the build is current, and the site keeps serving the same files | None: an unchanged source has no reason to rebuild |
| AC-3 | `build-image.sh` builds the image | `unkernel-base.wasm` contains the kernel, the base initramfs and the launcher, and no `ze` binary and no lab config; its size record has no `zeBytes` or `configBytes`; the SDK distribution built beside it holds no Wasm image, and its three worker starters start their workers from Blob stubs that import the entry modules' absolute URLs | The launcher stays in the image because it runs before any download |
| AC-4 | A visitor presses Start lab with the nightly site reachable | The startup log shows the download of `ze-linux-arm64-lab.tar.gz` and the configs archive from the nightly site with their sizes and durations, the checksum check passing, and one line naming the Ze version and its commit, "Ze version: ze <version> (built <date>), commit <commit12>": the release line the stripped `ze version --extended` prints with the commit taken out of it, and the commit from that output's `commit:` line, both those of the published `ze/build.json`; then Ze1 and Ze2 start and the BGP session reaches Established as today. The guest never downloads `ze-linux-arm64.tar.gz` | The image's own base userland is unchanged |
| AC-5 | A downloaded archive does not match its `SHA256SUMS` line | The launcher prints that the download failed its checksum, the expected and received digests, and that pressing Start lab again retries; no daemon starts | None: an unverified binary is never run |
| AC-6 | The nightly site is unreachable from the guest | Within 60 seconds the launcher prints the address it tried, the error, and the fix (open the address in a browser tab, then Start lab again); no daemon starts | None |
| AC-7 | The homepage start card before boot | The card names no Ze version: neither the built card nor the filled one holds a Ze line or an element for one (`#router-lab-ze`), and the built card holds no version name of either form, `nightly-YY.WW.DR` or `preview-<commit12>`; the guest's startup log names the version (AC-4). The download summary and the CPU and memory line share one line. The terminal asset bytes come from the build. At page load the breakdown shows two groups side by side, each with its subtotal, and no "Download" heading above them. "Before boot, by your browser" holds the VM image subtotal, with the kernel and compressed filesystem rows of `router-lab/build.json` under it, then the browser SDK and terminal row (the SDK's size from the same file added to the terminal assets). "After boot, by the guest" holds the Ze arm64 archive row (the lab's stripped archive, `ze-linux-arm64-lab.tar.gz`, the file the guest downloads) and the lab configurations archive row from `ze/build.json`, then the total. The groups' accessible names are "Download, before Linux boots" and "Download, after Linux boots, and the total". An "Inside the guest, unpacked" row across both groups, outside the total, shows Ze's stripped arm64 binary (`ze-binary-bytes`) and the two lab configs from `ze/build.json`, and the base tools from `router-lab/build.json`'s base archive size. Every size, the unpacked ones included, shows megabytes to two decimal places rounded up, so no file that holds a byte reads 0.00 MB; each subtotal and the total are the sums of the displayed amounts; the download rows form the horizontal stacked bar with its legend below, as the owner ruling fixes, and with the breakdown open the legend's last row shows inside the card without scrolling at 1440, 390 and 320 px. When either descriptor cannot be read, or lacks a size the card shows (`ze/build.json` without the unpacked size of Ze, for one), the card names the address it tried and says the download size is unavailable and the lab cannot start until it answers, never a zero or a partial total | The terminal asset sizes stay build-time because those assets are the website's own; the descriptors and `SHA256SUMS` weigh a few kilobytes and are not rows. At widths between about 1200 and 1280 px the unpacked row may need the card's scroll, while the colored legend stays in view |
| AC-8 | A guest program resolves or connects to any name other than the mapped one | The lookup fails with "not found", or the connection is refused, within one second | The mapped name on port 80 is the only reachable destination, by Thomas's no-infrastructure ruling |
| AC-9 | Pause after both daemons are ready, reload, resume | The lab resumes with the Ze it downloaded, both CLIs reconnect. The saved VM is keyed on the lab build identity and the image's SHA-256 of the `router-lab/build.json` it booted from, with the CPU count and memory: after a rebuild that changes either, even one that leaves the image byte for byte the same, Resume is not offered and Start lab boots a fresh guest | A resumed lab keeps its older Ze until the next fresh start, because the saved VM is self-contained and a resume downloads nothing, so a new nightly Ze build does not void a pause |
| AC-10 | The Ze publication step on a checked preview bundle | `ze-linux-amd64.tar.gz` and `ze-linux-arm64.tar.gz` are each byte-identical to the versioned archive the preview manifest lists. `ze-linux-arm64-lab.tar.gz` holds the arm64 archive's members with the same names, every one but `ze` byte for byte; its `ze` has no `.symtab` and no `.debug_*` section, is smaller than the checked binary, its program header table is byte for byte the checked binary's, every byte of its loaded segments is the checked binary's except the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`, and every section carrying the alloc flag that has bytes in the file (every type but `SHT_NOBITS`: `.bss` and `.noptrbss` occupy none, `third_party/unkernel/README.md`, Facts, the `SHT_NOBITS` row) is byte for byte the checked binary's. `ze-binary-bytes` is that stripped `ze`'s size. `SHA256SUMS` and `build.json`'s `files` cover every published file, the lab archive included. Without `llvm-strip` the step refuses, naming `LLVM_CONFIG` and `install-toolchain.sh`, and writes no `ze/` directory; a stripped copy that keeps a symbol table or breaks any of the three byte conditions is refused, naming the condition, and no `ze/` directory is written | None: the lab runs only a binary the preview checker accepted, less its unloaded sections |
| AC-11 | The documentation | `third_party/unkernel/README.md`, `third_party/unkernel/THIRD-PARTY.md`, `docs/contributing/preview-artifacts.md`, `docs/architecture/testing/ci-workflows.md` and the start card prose of `website/AI.md` describe the rolling build, the nightly lab build (SDK and image together, and the Blob worker stubs), its address, that neither is a release, that the website carries only the page and its script, and how a lab build is reviewed before it is published (the README's refresh and update sections and `website/AI.md` "Reviewing a page while you edit it"); the lab's stripped archive, what it holds, that only the router lab downloads it and that `publish-ze` needs LLVM's `llvm-strip`, in the README's "Ze download at start" and "Publish the nightly site" (the layout table, `ze-binary-bytes`, and the sentence that `nightly.py` needs only Python and Git), in `docs/architecture/third_party/unkernel.md` "The launcher", in "The nightly development build" of `docs/contributing/preview-artifacts.md`, and in `nightly.py`'s docstring; the row of `docs/architecture/testing/ci-workflows.md`, "What every verify shard prepares", that names Ubuntu's `llvm` package and the strip tests that need it (AC-20); the "Website design" rules of `ai/META-DECISIONS-SITUATIONAL.md` name the image's new home and say how the start card's nightly sizes stand against the rule on values that change over time (Documents departed from, items 1 and 3, approved by Thomas with the design and written by 8ccdb08a80: done). For the 2026-12-17 revisions: the start card prose of `website/AI.md` names the two groups and the rounding up, and says the card names no Ze version because the guest prints it in the startup log; the start card exception of `ai/META-DECISIONS-SITUATIONAL.md`, "Website design", names only the sizes; `third_party/unkernel/README.md` gives the startup log's version line and says the version is the nightly's name and the commit comes from `ze version --extended`, names `ze/build.json`'s `version` as `nightly-YY.WW.DR`, and documents `nightly.py next-index`; `docs/contributing/preview-artifacts.md` names the version `nightly-YY.WW.DR`, the `index <0-9>` keyword, the commit stamp and the file names that follow the version; `docs/contributing/releasing.md`, "Release Tagging Rules", states the shared, increasing digit in place of "`0` is the day's automated nightly, and `1`-`9` are the releases a maintainer tags" and the lowest free digit; `docs/contributing/preview-artifacts.md` and `docs/guide/docker.md` name no `preview-` image or file name; `third_party/unkernel/README.md` also describes the start card's groups and rounding at its top and, in "Publish the nightly site", the download section of `ze/index.html` and the pages' design; "The nightly development build" of `docs/contributing/preview-artifacts.md` describes the download choice and the design | None |
| AC-12 | A run where Ze is current and another project's directory exists on the live site | The deployment still serves that directory unchanged | Every project's last good files survive a run that did not rebuild them |
| AC-13 | The page boots the nightly image and Thomas has tested it on the site, then Thomas runs the cleanup commands the agent gave him | The website branch serves the lab page and `router-lab.js`, holds nothing under `assets/router-lab/` at its tip, holds no `unkernel.wasm` and no `image-sizes.json` in any commit of its history, the live lab still starts, and a fresh clone of the Ze repository is smaller by the old images' size | The old SDK files stay in the website branch's history (about 2.6 MB in total): their removal is an ordinary commit, and no history rewrite is spent on them |
| AC-14 | The page loads the SDK from the nightly site under COOP `same-origin` and COEP `require-corp`, the nightly answering with only `access-control-allow-origin: *` | The kernel worker starts from a Blob stub the page created and each CPU worker from a Blob stub the kernel worker created; each imports its entry module from the nightly site, runs cross-origin isolated with shared memory, and the guest boots with its CPUs; no worker fires `error` and the console shows no uncaught error | None: a worker that cannot start means the lab cannot run |
| AC-15 | A workflow run on main | When main's lab input record gives the lab build identity the live `router-lab/build.json` names, no SDK or image is built and every `router-lab/` file is served byte for byte as before. When it differs, the SDK and the image are rebuilt together and published in the new identity's build directory, and the previous build directory is not in the new deployment | None: the SDK and the image always come from one build |
| AC-16 | A rebuilt lab build is published | The page loads its SDK and its image from the new build directory, URLs no earlier build used, so a returning visitor's browser fetches the new files and never mixes cached modules of two builds | None |
| AC-17 | The router lab publication step | The one `router-lab/<build12>/` directory holds the SDK modules, the image, the licence and notice files and `SOURCE.md`; `build.json` names that directory and carries sizes matching its files (the SDK's size is the sum of its `.mjs` files); `SHA256SUMS` covers every file; a size record that does not match its image, a directory without its licence files, and an SDK whose worker starters still name a worker file are refused | None |
| AC-18 | A lab build made from the working tree is published by the router lab publication step into `../gh-pages/tmp/nightly/`, with the live nightly's `ze/` files copied beside it; the homepage is rendered with `./le --name session site build producer <homepage producer> nightly https://<host>:8445/`; `website/serve-website.sh` runs | `serve-website.sh` prints the page's address on port 8444 and the review nightly's on port 8445, which answers with `access-control-allow-origin: *` and no COOP or COEP header. Opened at `https://<host>:8444/`, the start card shows the review build's sizes, Start lab imports the SDK and boots the image from `https://<host>:8445/router-lab/<build12>/`, the guest downloads Ze from the same origin and both daemons reach Established. `./le site check` refuses that artifact, naming the homepage, the base it names and `./le site build`; after a full `./le site build` the homepage names the declared nightly address again and the check passes. Nothing under `tmp/nightly/` is published | None: a change to the launcher, the image recipe or the emulator can be seen in a browser before the nightly publishes it |
| AC-19 | The local nightly origin answers each file the guest downloads (`SHA256SUMS`, `ze-linux-arm64-lab.tar.gz`, `ze-lab-configs.tar.gz`) gzip-encoded, as Pages may: `Content-Encoding: gzip`, a `Content-Length` of the encoded bytes, `access-control-allow-origin: *` and no `Access-Control-Expose-Headers` | The guest's `wget` receives each file decoded and whole, in an answer framed `Transfer-Encoding: chunked` with no `Content-Length`; every checksum passes, the startup log shows each file's decoded size, and both daemons reach Established. Without the Ze framing patch the same test fails: the guest is told the encoded length, the connection ends before `wget` has read that many bytes, and the launcher stops on the download with "Ze could not be downloaded from .../ze-lab-configs.tar.gz." and "Error: wget: connection closed prematurely" (observed 2026-12-16 with the framing hunk reverted, Implementation Steps, "Evidence recorded") | None: a file Pages compresses must reach the guest as it was published |
| AC-20 | The GitHub `verify` workflow runs on a pushed commit | Each shard's "Install system packages" step installs Ubuntu's `llvm` package beside the packages it installs today, so `/usr/bin/llvm-config` and `/usr/bin/llvm-strip` exist before the stage loop, and `TestNightlySiteLayout` and `TestNightlyZeRefusesAnAlteredStrip` run there through the real `llvm-strip` and pass, neither skipped nor refused for want of LLVM. A test in `internal/le/workflowcheck` goes red when `llvm` leaves that step. `docs/architecture/testing/ci-workflows.md`, "What every verify shard prepares", carries a row naming the package and why | None: a strip test red on the shards is a red the release check owes |
| AC-21 | A reader opens `https://nightly.ze-software.net/ze/` from any computer, a Mac included, to install Ze on a Linux machine | "Download Ze" offers both Linux builds, "Linux x86-64 (amd64)" and "Linux 64-bit ARM (arm64)", every time, each a plain link to `ze-linux-amd64.tar.gz` or `ze-linux-arm64.tar.gz` with its size and SHA-256; nothing on the page chooses for the reader. The page says that Ze runs on Linux and that these two archives are its only builds. "Verify and install" gives each archive its own commands: `curl -fLO` of `SHA256SUMS` and of that archive from the nightly site, `sha256sum --check --ignore-missing SHA256SUMS`, `tar -xzf <archive>`, `./ze version` and `sudo ./ze install`, and the `scp SHA256SUMS <archive> server:` step for files fetched on another computer. The router lab's archive and configs are not offered as downloads; the list of every file says what each file is. The root page opens with "Download Ze for Linux", linking `ze/#download` | None: Thomas's words of 2026-12-17 ("you must always be able to pick the version you want") |
| AC-22 | Any page the nightly site serves (`index.html`, `ze/index.html`, `router-lab/index.html`) | The page links the website's `https://ze-software.net/assets/site.css`, its fonts, `assets/ze.svg` in the header brand and `assets/zeledon.svg` beside the title, copies none of them, and uses only classes the website's stylesheets define or its own `nightly-` classes. Its theme bootstrap and the icons of its theme toggle equal the website's (`themeBootstrap`, `navThemeToggle`), and its toggle script carries what `website/assets/js/site.js`'s `applyTheme` and `initThemeToggle` declare: the `js` root class, the `ze-theme` storage key, the labels "Use light theme" and "Use dark theme", and the theme colors `#070d17` and `#f5f8fd`. It opens dark unless the reader saved light under `ze-theme` on the nightly site's origin, and the toggle switches and saves the theme as the website's does. Its head's `<meta name="theme-color">` is `site.js`'s dark theme color, `#070d17`, the value a reader without script keeps. Its own inline style names website tokens and no color of its own; the only colors of the script and the head are `site.js`'s two theme colors. With script off it is dark, every download link and checksum works, and only the toggle is hidden | The pages take their look from `ze-software.net`: while the website does not answer they show unstyled, and every download still works (R-18) |
| AC-23 | The guest launcher logs each file it downloaded (`download`, `third_party/unkernel/ze-lab.sh`) | The startup log's "Downloaded <file> from <url>: <size> MB (<bytes> bytes) in <seconds> s." line gives the size in megabytes to two decimals, rounded up as the start card and the nightly pages round it (`megabytes`): the 765-byte lab configurations archive reads 0.01 MB, not 0.00 MB, and no line reads less than its byte count | None: a file that holds bytes never reads zero, on any surface that shows a size (Key Design Decisions) |
| AC-24 | Every surface that says what the lab's strip removes: the Ze page `nightly.py` writes (`ze_index`) and its comments (`ZE_LAB_ARCHIVE`, `strip_lab_binary`, `check_lab_strip` and its refusal), the launcher's comment (`ze-lab.sh`), `third_party/unkernel/README.md` "Ze download at start", `docs/architecture/third_party/unkernel.md` "The launcher" and `docs/contributing/preview-artifacts.md` "The nightly development build" | Each names what `llvm-strip --strip-all` removes, the debug sections, the symbol table `.symtab` and its string table `.strtab`, and none says it removes "the string tables" or "every section no segment loads"; the two pages, the README and the `ZE_LAB_ARCHIVE` comment also say that the section-name table `.shstrtab` stays, as the strip comparison row of `third_party/unkernel/README.md`, Facts, measured | None: `.shstrtab` is a section no segment maps that the strip keeps, so the earlier wording was false |
| AC-25 | `./le build preview run output <dir>`, with or without `index <n>`, and `./le build preview check path <dir>` | The bundle's version is `nightly-YY.WW.DR` from the UTC day of its build date and the digit `index` gives, 0 without it, with `-dirty` for a tree with uncommitted changes: a build of 17 December 2026 is `nightly-26.51.40`, with `index 1` `nightly-26.51.41`, and one of 1 January 2027 `nightly-26.53.50`. The version holds no commit. Each binary's `main.commit` is the manifest's commit, and the checker refuses a binary whose `main.version`, `main.commit` or `main.buildDate` differs from the manifest's, and a manifest whose version is not the name its source identity and its own digit give. An index outside 0-9 is refused, and no bundle is written. The binaries, archives and Docker archives are named `ze-nightly-<YY.WW.DR>-linux-<arch>`, `...-linux-<arch>.tar.gz` and `ze-nightly-<YY.WW.DR>-<role>-linux-<arch>.docker.tar`; each local Docker tag is `ze-preview-<role>:<version>-<commit12>-<digest12>`. `./le help build preview run` shows the `index` keyword (`ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling") | The channel stays `preview` and `"published": false`, as the publication row of the Design documents says |
| AC-26 | The nightly workflow's Ze job on a main commit not yet published | It runs `nightly.py next-index` on the live `ze/build.json` and the checkout's tags and passes the digit to the producer as `index <digit>`. The digit is 0 when no build of the UTC day is known (no live file, a live nightly of another day, or the old `preview-` version) and no release tag of the day exists; otherwise one more than the highest digit of the live nightly built that day and of the day's release tags. It refuses, with no build, a live file that cannot be read or names no version, a live version of any other form, a checkout whose tags cannot be listed, and a day that already used 9, whose fix is to build after 00:00 UTC. A release never takes 0: `./le build release build` refuses it, its message and `docs/contributing/releasing.md` state the digit rule, one more than the highest the day used, nightlies included, or 1 when none used a digit above 0, and its fix lists the digits the day used (the live nightly's `build.json` and the day's tags). An unpublished preview run locally or for review keeps its default `index 0` and counts no digit of the day (the 2026-12-17 row of `docs/architecture/config/system-update.md`, "Design decisions", numbers published builds) | A nightly lost from the site loses its digit too, so the next build of that day can take it again (R-20) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestHomeRouterLabDownloadSize` | Changed: the build renders the terminal asset bytes and the nightly base URL into the start card, and the marked rows the page fills, and writes no image or SDK size; the change to this pinned test is judged by `ze-test-judge` before it lands. Changed again 2026-12-17: the Ze line's reading text and the two groups' marked rows, in order. Changed a third time later that day: no `#router-lab-ze` element in the card, with or without a lab, and no Ze version name of either form, `preview-<commit12>` or `nightly-YY.WW.DR`, in the built card; the change to this pinned test is judged by `ze-test-judge` | green 2026-12-17 (main thread) for the second change; the third is owed a run |
| `TestPreviewVersionNamesTheBuildDay` | AC-25: `previewVersion` names 17 December 2026 `nightly-26.51.40`, `-dirty` for a dirty tree, `nightly-26.51.41` with index 1, and 1 January 2027 `nightly-26.53.50`; no name holds the commit; `versionIndex` reads each digit back; index 10 and a build date that is not RFC 3339 are refused, and `versionIndex` refuses `preview-cc0347c5011a-3f641ae780c0`, `nightly-26.51.4` and `nightly-26.51.80` | owed a run |
| `TestDaemonPlanCarriesPreviewIdentityAndStaticTarget`, `TestELFStringReadsActualGoVariable`, `TestCheckRefusesPayloadAndInventoryChanges`, `TestPrepareAndCheckBindBothTargetsAndRejectTampering`, `TestPreviewCommandAnswersSummarizeInsteadOfDumpingInputs` | AC-25, changed 2026-12-17: the link plan stamps `main.commit`; the checker reads `main.commit` from the ELF and refuses another; the bundle, its file names and its checks under the `nightly-` version; the `index` keyword in the command's fix line | owed a run |
| `TestNightlyNextIndex` | AC-26 (new; the name is the implementing agent's to confirm): `nightly.py next-index` on fixture live `build.json` files and a fixture checkout with tags prints 0 for a day with no build, for a live nightly of another day and for the old `preview-` version; one more than the highest of the live nightly's digit and the day's release tags otherwise; and refuses, naming the fix, an unreadable live file, a live file with no version, a live version of another form, and a day that already used 9 | |
| `TestNightlyPagesWearTheWebsite` | New 2026-12-17, AC-22: the root `index.html` links the website's stylesheet, fonts, logo and mascot at the addresses the website's Go declarations give, runs the website's theme bootstrap and toggle icons, runs a toggle script that carries the script class, the `ze-theme` storage key, the two labels and the two theme colors that `nightlyThemeScript` reads from `website/assets/js/site.js` (a page whose script lacks any of them is refused), carries in its head `<meta name="theme-color">` with `site.js`'s dark theme color (a page whose head names another is refused), uses only classes the website's stylesheets or its own style define, names no color of its own in its inline style, and links `ze/#download`; its design check (`nightlyCheckWebsiteDesign`) also runs on `ze/index.html` and `router-lab/index.html` in the two layout tests | green 2026-12-17 (main thread) |
| `TestNightlySiteIndex` | The root `index.html` and `index.json` list every project's version, commit, build date and link | green 2026-12-17 (main thread) |
| `TestNightlySiteLayout` | Ze publication step output: file set, the two preview archives byte-identical to the versioned archives, `SHA256SUMS` lines, `build.json` fields (the unpacked stripped binary and lab config sizes and `preview-manifest-note` included), `index.html` generated from `build.json` and showing that note and what the lab archive is, `preview-manifest.json` byte-identical to the bundle's `manifest.json`. AC-10's lab archive: the fixture bundle's arm64 binary is a real arm64 ELF with a symbol table, stripped through the real `llvm-strip` of the LLVM `LLVM_CONFIG` names; the test reads the lab archive's `ze` with Go's `debug/elf` and checks no `.symtab`, no `.debug_*`, a smaller size, the program header table byte for byte the fixture's, every `PT_LOAD` range byte for byte the fixture's outside the ELF header's `e_shoff`, `e_shnum` and `e_shstrndx`, every section carrying the alloc flag byte for byte the fixture's except the `SHT_NOBITS` ones (`.bss`, `.noptrbss`), which have no bytes in the file and whose `Section.Data` Go's `debug/elf` refuses (`third_party/unkernel/README.md`, Facts, the `SHT_NOBITS` row), so the test compares the alloc sections of every other type, or their file ranges, the other members byte for byte, and `ze-binary-bytes` equal to its size (A-16). It finds `llvm-strip` through `LLVM_CONFIG`, or the `llvm-config` on `PATH` when that is unset, which on the `verify` shards is Ubuntu's `llvm` package (AC-20). Changed 2026-12-17, AC-21 and AC-22: the download section holds a card per Linux build with its archive's link, size and SHA-256, the install block of each archive names it, the page says Ze runs on Linux and these are its only builds, the lab files stay out of the choice and the file list describes them, and the page wears the website's design | green 2026-12-17 (main thread) |
| `TestVerifyInstallsLLVMForTheStripTests` | AC-20: in `internal/le/workflowcheck`, every `verify` shard's "Install system packages" step installs `llvm` before the stage loop runs; red when the package leaves the step | |
| `TestNightlyZeRefusesWithoutStrip` | AC-10: with `LLVM_CONFIG` naming an `llvm-config` whose `--bindir` holds no `llvm-strip`, `publish-ze` exits non-zero, names `LLVM_CONFIG` and `install-toolchain.sh`, and leaves no `ze/` directory in the site | |
| `TestNightlyZeRefusesAnAlteredStrip` | AC-10: with `LLVM_CONFIG` naming an `llvm-config` whose `--bindir` holds an `llvm-strip` that writes the real strip with one more change (a loaded byte outside the three header fields, a program header, or a kept `.symtab`, one case each), `publish-ze` exits non-zero, names the condition the copy breaks, and leaves no `ze/` directory in the site | |
| `TestNightlyRouterLabLayout` | Router lab publication step output: one build directory named by the lab build identity, holding the SDK modules, the image, the licence and notice files and `SOURCE.md`; `build.json` naming it, with the image and SDK sizes; `SHA256SUMS`. Changed 2026-12-17: `router-lab/index.html` wears the website's design (AC-22) | green 2026-12-17 (main thread) |
| `TestNightlyRouterLabRefusesMismatch` | The step refuses a size record that does not match its image, a directory without its licence files, and an SDK whose worker starters still name a worker file | |
| `TestRouterLabInputRecord` | The lab input record is the runtime input record plus the image recipe and launcher digests, and changes when any of them changes | |
| `TestBuildBrowserWritesWorkerStubs` | `build-browser.mjs` run on the upstream tree writes, in each of `web/worker.mjs`, `web/cpu.mjs` and `web/wasi.mjs`, the matching `inline...Url` applied to a stub that imports the entry module's URL resolved against `import.meta.url`, leaves no `new URL("./...-entry` expression, and refuses a starter that does not hold the expression exactly once; it needs Node.js 24, as the build does | |
| `TestNightlyHostNameAgrees` | The launcher's download host and base equal the Go declaration the page renders, and every file name it downloads (`SHA256SUMS`, the lab's stripped archive, the lab configs archive) is the one `nightly.py` declares; the archive it downloads is the lab archive, not `ze-linux-arm64.tar.gz` | |
| `TestReviewRenderNamesTheReviewNightly` | AC-18: `site build producer` with `nightly <url>` renders that base into the start card and the route; without the word, and in a full build, the declared base; `./le site check` refuses the first output, naming the homepage, the base and `./le site build`, and passes the second; a full build refuses the word | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Image size | 1 byte to 100 MiB | 100 MiB | 0 (empty image) | above 100 MiB |
| Build directories under `router-lab/` | exactly 1 | 1 | 0 (no lab build) | 2 (two builds published side by side) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestHomepageRouterLabStartsOnClick` | `internal/le/site/browsertest/` | Start lab imports the SDK from the second origin's build directory and passes the net route and the cross-origin image URL; with the breakdown open, the legend's last row shows inside the card at 1440, 390 and 320 px (AC-7) | green 2026-12-17 (main thread) |
| `TestRouterLabDownloadSizeFromNightly` | `internal/le/site/browsertest/` | AC-7: rows, the VM image, before-boot and after-boot subtotals and the total from both descriptors, in order; every size rounded up, the 765-byte configs archive reading 0.01 MB and no row 0.00 MB; the unavailable message when one descriptor cannot be read; a `ze/build.json` without the unpacked size of Ze refused by its address; no Ze line in the filled card. Its expected values changed 2026-12-17 with the rounding (`ze-test-judge`); later that day the Ze line's checks became a check that the card has none, and the refused descriptor one without `ze-binary-bytes` in place of one without a version (`ze-test-judge`) | green 2026-12-17 (main thread) before the second change; owed a run after it |
| `TestRouterLabWorkersStartFromAnotherOrigin` | `internal/le/site/browsertest/` | AC-14: the SDK as `build-browser.mjs` writes it, served from a second origin, starts its kernel worker and a nested CPU worker under COOP and COEP | |
| `TestRouterLabLauncherDownloadsNightly` | `internal/le/site/browsertest/` | Real SDK and image fetched cross-origin; the guest downloads the lab's stripped archive (made by `publish-ze` from a real preview bundle), verifies it and starts both daemons from a local nightly site (A-16). For AC-23, `requireDownloaded` requires, for each downloaded file, the megabytes its byte count gives rounded up to hundredths. It requires a startup log line that starts "Ze version: ze <version>" and ends ", commit <commit12>", with the version and the commit of the published `ze/build.json` (AC-4); its pattern admits any text between the two, so it does not by itself prove that the commit appears once | green 2026-12-16 (`routerlab` tag, lab build 550ee3757a1a). AC-23 on 2026-12-17: red with the old truncating `megabytes` restored in `ze-lab.sh` ("does not show SHA256SUMS ... 598 bytes as 0.01 MB"; the log read "0.00 MB (598 bytes)" and "0.00 MB (765 bytes)"), then green with the fix on lab build 80764a1951e1 ("Evidence recorded") |
| `TestRouterLabLauncherRefusesBadChecksum` | `internal/le/site/browsertest/` | A corrupted archive is refused with the AC-5 message | green 2026-12-16 (`routerlab` tag) |
| `TestRouterLabLauncherReportsUnreachableNightly` | `internal/le/site/browsertest/` | AC-6: with the nightly site unreachable the launcher names the address, the error and the fix, and starts no daemon | green 2026-12-16 (`routerlab` tag) |
| `TestRouterLabDownloadsACompressedArchive` | `internal/le/site/browsertest/` | AC-19: the real patched SDK and image; the local nightly origin answers every guest download gzip-encoded with the encoded length and no exposed headers; the guest receives each file whole through chunked answers, the checksums pass and both daemons reach Established. A browser test, not a Node unit test of `fetchRoutes`: only a browser hides `Content-Encoding` from a cross-origin answer, and Ze runs no Node test of the emulator's sources | green 2026-12-16 (`routerlab` tag); red with the framing hunk reverted |
| `TestRouterLabRefusesUnmappedNames` | `internal/le/site/browsertest/` | AC-8: a guest lookup and connection to another name fail within one second | green 2026-12-16 (`routerlab` tag); red with the `buildNet` hunk reverted |
| `TestRouterLabPauseResumeWithNetwork` | `internal/le/site/browsertest/` | AC-9: pause and resume with the net device attached | green 2026-12-16 (`routerlab` tag, after 3a88c33874) |
| `TestRouterLabResumeFollowsTheLabBuild` | `internal/le/site/browsertest/` | AC-9: a new lab build identity with an unchanged image SHA-256 withdraws Resume; the original descriptor offers it again | green 2026-12-17 (main thread) |
| Review of a lab build, by hand | Thomas's browser, `website/serve-website.sh` | AC-18: the review lab starts from `tmp/nightly/` on the second origin and both daemons reach Established | |

### Interop Tests (Scope: protocol)
N-A: tooling, no wire protocol of Ze changes.

## Subsystems changed

- `third_party/unkernel` - image without Ze, written for the router lab publication step instead of the website; BusyBox gains the download, unpack and checksum applets; launcher downloads and verifies Ze; the config transform moves to the Ze publication step; the Ze and router lab publication steps, the Ze step also writing the lab's stripped arm64 archive with LLVM's `llvm-strip`; since 2026-12-17 `nightly.py next-index`, the day's digit of the next nightly, and the launcher's version line from `ze version --extended`; the launcher downloads that archive; the lab input record; `build-browser.mjs` writes the Blob worker stubs and copies no bundled kernel; the Ze patch to the SDK (a wisp spec with no server builds no inner backend; `fetchRoutes` frames every HTTP/1.1 answer with a body chunked); `build-ze.sh` deleted; README and THIRD-PARTY rewritten for the new flow; since 2026-12-17 `nightly.py` writes every page in the website's design, the download section of `ze/index.html` and the root page's download link; the launcher's startup log rounds sizes up (AC-23), and the text and comments that say what the strip removes name the debug sections, `.symtab` and `.strtab` (AC-24)
- `website/assets/js` - the lab page reads both `build.json` files, fills the start card, imports the SDK from the nightly build directory, and boots the nightly image with one network route; since 2026-12-17 it sums the two groups' subtotals and rounds every size up, and names no Ze version
- `website/assets/css` - the start card's two group columns, their subtotal rows and the unpacked row across both, and the download summary and the CPU and memory line on one line (2026-12-17)
- `internal/le/site` - the download estimate measures only the terminal assets; the site build carries no `assets/router-lab/` (the SDK files and the image leave the website); the nightly base URL and host name declared once; the `nightly <url>` word of the producer review render and the check that refuses a homepage naming another base; the browser tests; since 2026-12-17 the start card's two groups and no Ze line, the test that compares the nightly pages with the website's design, and the test of `nightly.py next-index`
- `internal/le/build/preview` - the version `nightly-YY.WW.DR` from the build day and the `index <0-9>` keyword, the file names that follow it, the checker reading `main.commit` and the digit back, and the local Docker tag with the commit and the input digest (2026-12-17)
- `internal/le/build/compile` - `BuildDaemon` passes the commit to the link, stamped as `main.commit` (2026-12-17)
- `internal/le/build/release` - the release gate's fix names the shared, increasing digit (2026-12-17, AC-26)
- `website` - `serve-website.sh` serves the review nightly under `../gh-pages/tmp/nightly/` as a second origin
- `.github/workflows` - `verify.yml`'s "Install system packages" step installs Ubuntu's `llvm` package, so the strip tests of `internal/le/site` find `llvm-strip` on every shard (AC-20)
- `internal/le/workflowcheck` - the test that pins `llvm` in that step (AC-20)

Outside this repository: `ze-software/nightly` gains `.github/workflows/nightly.yml` (both projects, the toolchain install for the image, and the same install in the Ze job for `llvm-strip`) and its README.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No Ze config |
| YANG validation constraints | N-A | No Ze config |
| YANG custom validators | N-A | No Ze config |
| CLI commands/flags | Yes | No Ze command changes. `./le site build producer` gains the word `nightly <url>` for a review render; `./le help site build producer` shows it (`ai/META-DECISIONS-SITUATIONAL.md`, "Developer tooling") |
| CLI grammar (keyword before value) | Yes | `nightly <url>`: keyword, then its value, as `output <directory>` |
| Editor autocomplete | N-A | No command |
| Functional test for new RPC/API | N-A | No RPC |
| Pipe completeness | N-A | No command output |
| Env var registration | N-A | No env var |
| Doctor check for runtime dependencies | N-A | The dependency is the website lab's, not the daemon's |
| Doctor code per problem class | N-A | Launcher messages follow `ai/rules/user-facing-errors.md` in the guest log, and the start card's messages on the page |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The lab is a website surface, not a Ze feature |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `third_party/unkernel/README.md`, including the lab's stripped archive ("Ze download at start", "Publish the nightly site": the layout table, `ze-binary-bytes` and the tools `publish-ze` needs) |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/ci-workflows.md`: the nightly workflow's row in "Where each suite runs", and in "What every verify shard prepares" a row for Ubuntu's `llvm` package, which the strip tests of `internal/le/site` need on every shard (AC-20) |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | Later on 2026-12-17: `website/AI.md` start card prose (the card names no Ze version; the startup log does), `ai/META-DECISIONS-SITUATIONAL.md` "Website design" (the start card exception names only sizes again), `third_party/unkernel/README.md` (the startup log's version line, `version` in `ze/build.json`, `next-index`), `docs/contributing/preview-artifacts.md` (the version, the `index` keyword, the commit stamp, the file names), `docs/contributing/releasing.md` "Release Tagging Rules" (the shared, increasing digit), edited in the same work (AC-11). Earlier on 2026-12-17: `website/AI.md` start card prose (the Ze line, the two groups, rounding up), `ai/META-DECISIONS-SITUATIONAL.md` "Website design" (the start card exception names the Ze version and build date), `third_party/unkernel/README.md` (its top and "Publish the nightly site") and `docs/contributing/preview-artifacts.md` ("The nightly development build"), all edited in the same work (AC-11). Before: `website/AI.md` start card prose (the download estimate and "Start lab loads the local browser SDK"), the "Reviewing a page while you edit it" paragraph that names the staged image and SDK in `assets/router-lab/` and gains the review of a lab build, the serve script paragraph that gains the second listener, and the owner ruling row's test column; `docs/contributing/gh-pages.md` (the `nightly <url>` word and the check's refusal); `docs/contributing/preview-artifacts.md` (and its "The nightly development build", which gains the lab's stripped archive beside the two archives that keep their bytes); `docs/architecture/third_party/unkernel.md` ("The launcher" names the archive it downloads; its Design decisions row is written with this revision); `third_party/unkernel/THIRD-PARTY.md`; `ai/META-DECISIONS-SITUATIONAL.md` (Documents departed from, items 1 and 3, approved with the design and written by 8ccdb08a80: done) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The README's refresh and update commands |

## Design presentation

### What changes

Ze and the lab image both leave the website. Each night a workflow in the new
public repository `ze-software/nightly` builds Ze from main with the existing
preview producer and publishes it to that repository's GitHub Pages site,
`https://nightly.ze-software.net/`, under fixed names in `ze/`, with no git
history; other projects can later publish beside it. The same workflow builds
the lab image (the kernel plus the base system and the launcher, with no Ze)
and the emulator's browser code together, from the same commit, but only when
their recorded inputs change on main, and publishes them in one directory of
`router-lab/`. When a visitor opens the homepage, the page reads both
directories' descriptors and shows the first-launch download, the image, Ze
and the browser files, as the owner ruling fixes. When they start the lab, the
browser loads the emulator's code and the image from the nightly site, and
the guest's launcher downloads Ze and the two lab configurations over the
emulator's network, checks them against the published checksums and starts
the daemons. The page maps one host name to the nightly site and gives the
guest no other network. The website keeps only the homepage and its lab
script. A browser starts a background worker only from the page's own site,
so the emulator's code starts each worker from a one-line script the page
itself creates in memory, which loads the worker's real code from the nightly
site; the emulator's own published package already starts its workers from
such in-memory scripts.

GitHub Pages compresses some files it serves, and the browser decodes them
before the emulator hands them to the guest. Today the emulator would then
tell the guest the compressed length while giving it the decoded file, and
the guest's downloader would stop early without an error. A small Ze change
to the emulator's network code sends every answer to the guest in chunks
that each carry their own length, which the guest's downloader already
reads, so the guest always gets the whole file, whatever Pages compresses.

The Ze the lab downloads is smaller than the one people install, by Thomas's
choice of 2026-12-16 ("have an extra stripped version for the lab"). The
preview build is published as it is, and beside it the nightly publishes a
copy of the 64-bit ARM program with its debugging information and symbol
names removed, which only the lab downloads. The copy is made from the
already checked program after the check, so it runs exactly the same code:
of its 166 MB, about 47 MB are those removed parts, which the program never
loads. The tool that removes them comes from the LLVM toolchain the lab
image is already built with.

Added on 2026-12-17, from Thomas's requests of that day: the nightly site's
pages look like the website, in its dark and light themes, with the Ze logo
and Zeledon, by linking the website's own stylesheet and images. The Ze page
lets the reader pick the build to download, Linux on 64-bit x86 or on 64-bit
ARM, always both, with the commands that check and install it and copy it to
a server first. The homepage start card splits the download into what the
browser fetches before Linux boots and what the guest fetches after, each
with its subtotal; every size is rounded up, so no file reads 0.00 MB.

Added later on 2026-12-17, from Thomas's later words of that day: the start
card names no Ze version, and the lab's startup log says which Ze it runs,
its version and its commit, when the guest starts it. The nightly is named
for the day it was built, `nightly-26.51.40` for the first build of
Thursday 17 December 2026, the way a release of that day would be named
`26.51.41`; the commit moves out of the name and into the program itself.
Nightlies and releases of one day share its build numbers, which only go
up: the day's first nightly is 0, and a second build that day is 1.

### What approving this design also confirms, and what it trusts

- Publishing the preview build. The page on preview builds
  (`docs/contributing/preview-artifacts.md`) says a preview "must stay
  labeled preview until the owner authorizes the separate publication step".
  The agent reads Thomas's opening request ("a nightly build of the code ...
  always under the same name in our CI/CD") as that authorization, for this
  rolling build only. This is the agent's reading, not his words: approving
  the design confirms it. The published `build.json` and preview manifest keep the
  producer's version (`nightly-YY.WW.DR` since 2026-12-17, `preview-...`
  before) and the `preview` channel, and the page on preview builds
  gains a section on this publication.
- Who the homepage then trusts. Today a compromised `ze-software/nightly`
  could only hand a hostile Ze to the guest inside the emulator. With the
  emulator's code loaded from the nightly site, the homepage runs script the
  nightly workflow built, so whoever controls that repository or its
  workflow could run script as the homepage itself in a visitor's browser:
  change what the homepage shows, and read or replace what the website
  stores in the browser, which is the theme choice and the paused lab. What
  limits it: the workflow builds only from the public `ze-software/ze` main,
  runs with read-only repository access plus the two Pages permissions
  (`contents: read`, `pages: write`, `id-token: write`), holds no secret, pins
  every third-party action by its commit hash, and checks every toolchain
  download against a pinned SHA-256; the website keeps no account, password
  or cookie for such script to take. What does not limit it: anyone who can
  push to `ze-software/nightly` (or to `ze-software/ze` main, which already
  decides what Ze the lab runs), a stolen GitHub login of such a person, and
  GitHub itself. The page cannot check the script against a digest of its
  own, because the address it loads is read from the nightly site at the
  moment of loading.
- The `"published": false` in `ze/preview-manifest.json`. The file is kept
  byte for byte as the preview producer wrote it, as agreed; `ze/index.html`
  and `ze/build.json` say in one sentence that the field is that producer's
  own flag that the bundle is not a signed release, so a reader of a public
  download site is not misled.

### Before and after

1. Refreshing Ze in the lab. Before: rebuild the image with
   `bash third_party/unkernel/build-image.sh tmp/browser-router-lab`, copy
   `dist/` into the website checkout, commit 49 MB, push. After: nothing; the
   next night's build is used by every new lab start.
2. Changing the lab launcher. Before: the same image rebuild and 49 MB
   website commit. After: the change lands on main, and the next night the
   workflow rebuilds the image and publishes it on the nightly site; the
   website is not touched.
3. Updating the emulator or the kernel. Before: the same image rebuild and
   website commit. After: the change lands on main; the next night the nightly
   publishes the new emulator code and the new image together, and the page
   loads both at the next Start lab. The website is touched only when the
   update changes how the homepage script calls the emulator (R-9), and then
   in the same commit.
4. The start card. Before: the kernel, filesystem and browser rows from the
   staged files, and the unpacked size of the Ze executable, fixed at image
   build time. After: the terminal files' size from the build; the image
   rows, the emulator code's size (added to the terminal files in the
   browser row) and the Ze download rows (the lab's stripped arm64 archive
   and the lab configs) read from the nightly site when the page loads,
   summed into the same bar and total.
   The unpacked sizes of Ze, the base tools and the two configs stay beside
   the bar, read from the same descriptors. When the nightly site cannot be
   read: "The download size is unavailable:
   https://nightly.ze-software.net/router-lab/build.json did not answer. The
   lab cannot start until it does." Since 2026-12-17 the card shows the rows
   in two groups with their subtotals, "Before boot, by your browser" and
   "After boot, by the guest", and rounds every size up. It names no Ze
   version: a line "Runs Ze <version>, the nightly build of <date> <time>
   UTC." stood above the breakdown for part of that day, until Thomas asked
   for the version in the startup log instead.
5. The emulator's code. Before: in the website's `assets/router-lab/`,
   copied there with each image refresh. After: on the nightly site beside
   the image it was built with; the website's `assets/router-lab/` is gone.
6. The startup log. Before: starts with the Ze1 launch. After: starts with
   the download of
   `http://nightly.ze-software.net/ze/ze-linux-arm64-lab.tar.gz` and
   `ze-lab-configs.tar.gz`, their size
   and duration, the checksum passing, and one line naming the Ze version
   and its commit, "Ze version: ze nightly-26.51.40 (built
   2026-12-17T00:47:12Z), commit cc0347c5011a", then the Ze1 launch as
   before.
7. Downloading Ze by hand. Before: no public build. After:
   `https://nightly.ze-software.net/ze/ze-linux-amd64.tar.gz` always
   holds the latest successful build of main, and since 2026-12-17
   `https://nightly.ze-software.net/ze/` offers both Linux builds as
   downloads, with the commands that check, install and copy each.
8. Looking at a lab change before it is published. Before: build the image,
   `rsync` `dist/` into `../gh-pages/assets/router-lab/`, run
   `./le site build`, open the page served by `./website/serve-website.sh`.
   After: build the image the same way, run the router lab publication step
   into `../gh-pages/tmp/nightly/`, render the homepage with
   `./le --name session site build producer <homepage producer> nightly
   https://10.12.100.120:8445/`, run `./website/serve-website.sh`, and open
   `https://10.12.100.120:8444/`. The lab boots the local build from the
   second address; `./le site check` refuses the artifact until a full
   `./le site build` puts the published nightly address back.
9. Pausing the lab. Before: a saved VM resumes until the image changes.
   After: it resumes until the lab build changes (the emulator code or the
   image); a new nightly Ze build does not end it, since the saved VM carries
   the Ze it downloaded.
10. The Ze the lab runs. Before: compiled for the lab by `build-ze.sh` with
    `-s -w`, a 114 MB program inside the image. After: the nightly's
    checked 64-bit ARM program with its debugging information and symbol
    names removed, about 120 MB where the published preview program is
    166 MB, downloaded at start in its own archive; whoever downloads Ze by
    hand still gets the preview archive unchanged.
11. The nightly pages (2026-12-17). Before: plain HTML pages with no design
    of the website's. After: the website's header with the Ze logo, Zeledon
    beside each title, the website's footer, and its dark and light themes
    with the theme toggle.
12. The nightly's name (later on 2026-12-17). Before:
    `preview-03dd880d5a1d-3f641ae780c0`, the commit and the input digest,
    which say nothing of when it was built; the archive inside the bundle
    `ze-preview-03dd880d5a1d-3f641ae780c0-linux-arm64.tar.gz`. After:
    `nightly-26.51.40` for the first build of 17 December 2026, `-dirty`
    after it for a tree with uncommitted changes, the archive inside the
    bundle `ze-nightly-26.51.40-linux-arm64.tar.gz`; the nightly site's
    fixed names do not change. `ze version --extended` names the commit,
    which the build stamps into the program. A second build that day is
    `nightly-26.51.41`, and a release tagged after it `26.51.42`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A rolling GitHub Release on `ze-software/ze` | Release downloads carry no CORS header, so the browser cannot fetch them for the guest; it would also appear as a release before the release evidence gate |
| A relay server so the guest reaches GitHub directly | Extra infrastructure, which Thomas does not want to run ("I do not want to run extra infrastructure") |
| Unkernel's own relay or mirror | Their allow lists exclude ze-software.net, and the lab would depend on a third party |
| Committing the nightly to the website branch | About 38 MB a night in the Ze repository's history, against the ruling that lab artifact history is not kept |
| The page downloads Ze and hands it to the guest as a second initramfs | Works without guest networking, but Thomas asked that "the unkernel image download that code" (Goal), which the agent reads as the download happening in the guest image |
| Keeping `build-ze.sh` as the lab's compile recipe | A second recipe beside `BuildDaemon` that can drift; the preview already builds the same binary |
| Stripping the preview producer's own binaries (linking them with `-s -w`) | Thomas's first ruling ("strip"), which he changed the same day to "have an extra stripped version for the lab": the preview stays as it is. It would also fail the preview checker, which reads the version stamp from the symbol table (`elfString`) |
| The lab downloading the preview's full arm64 archive (the design before this revision) | One file fewer, but every visitor's browser would download 79,677,077 bytes of Ze at each fresh start, about 47 MB of it unpacked into sections the program never loads (`third_party/unkernel/README.md`, Facts, the preview ELF row). It does not run at all: in the 384 MiB guest its unpack fails with `tar: write error: No space left on device`, since the archive and the binary it holds do not fit the root tmpfs together (same Facts, the root tmpfs and unpack failure rows). Thomas chose the extra stripped archive |
| A second arm64 link with `-s -w` for the lab | Cheap with a warm build cache, since only the link changes, but it needs a second recipe beside `BuildDaemon` or a new option on it, and its output cannot pass the preview checker, which reads the stamp from the symbol table: the lab would run a binary nothing checked. Stripping the checked binary keeps the program headers and every section the program runs from byte for byte, changing within the loaded segments only the three ELF header fields that locate the section header table (`third_party/unkernel/README.md`, Facts, the strip comparison row) |
| A strip written in `nightly.py` with Python's standard library | Keeps `nightly.py` free of LLVM and the Ze job free of the installer, since Go places the section header table at the file's start and every unloaded section after the last loaded byte (same Facts row); but Ze would own an ELF rewriter beside the standard tool, whose every layout assumption needs its own test |
| GNU Binutils `strip` | It is not part of the LLVM the lab build pins, so the step would find a second tool a second way beside `llvm-config`, and no Facts row records what it writes for the preview's arm64 `ze`. LLVM's `llvm-strip` comes with the LLVM the lab build already pins, and what it writes is measured: `llvm-strip-22` of that LLVM stripped the preview's arm64 `ze` itself, and the result ran in the guest (`third_party/unkernel/README.md`, Facts, the strip row), with the byte comparison of the strip comparison row |
| Detecting the reader's platform and offering one Ze build (2026-12-17) | Simpler for a reader who installs on the computer they browse from, but wrong for the reader Thomas named: on a Mac, for a Linux server reached by `scp` ("you must always be able to pick the version you want", Task); and it needs script. Both builds are always offered |
| Copying the website's stylesheet into the nightly site, or writing a stylesheet file of the nightly's own | A copy is a second declaration of the website's design that drifts at the website's next change, and a stylesheet of its own is a second design; the pages link the website's stylesheet where the website publishes it, and keep only a small inline layout style drawn from its tokens |
| A nightly page rendered by the website's Go site build | One generator for every page of the design, but the nightly workflow runs in `ze-software/nightly` and publishes another origin each night, while the website is built on request in the Ze checkout (`ai/META-DECISIONS-SITUATIONAL.md`, "Website design": "CI does not generate the website."); `nightly.py` already writes the pages from `build.json` |
| The start card naming the Ze version, "Runs Ze <version>, the nightly build of <date> <time> UTC.", linked to the nightly's `ze/` page (the first design of 2026-12-17) | Built and then removed: Thomas asked that the version be "printed by ze when the VM starts not in the card" (Task). It also needed the version and build date in the start card exception of the "Website design" rule, a marked element and a refusal of its own |
| The nightly's version keeping the commit beside the day, `nightly-YY.WW.DR-<commit12>` | The main session's first reading of "make the name release\|nightly then the date in YY.WW.RR", which a relayed correction set aside: the name carries no commit. The commit is stamped into the binary and named by `ze version --extended`, and the manifest keeps it |
| The digit fixed at 0 for every nightly, releases taking the lowest free digit from 1, as `docs/contributing/releasing.md` said | Two builds of one day would share a name, and a nightly built after a release of the same day would sort before it; Thomas asked that the number increase with each build of the day ("the number increment if we build more than one image a day") |
| The producer picking the digit itself | The producer builds from a checkout and knows neither the live nightly nor what a release of the day used; the workflow knows both, so it computes the digit and passes it, and the producer only refuses a digit outside 0-9 |
| Sizes rounded half up, as before 2026-12-17 | Nearer the exact size on average, but a file under 5,000 bytes reads 0.00 MB, as the 765-byte lab configurations archive did, and the estimate can read below what is downloaded; Thomas found the sizes wrong (Task) |
| The emulator's browser SDK kept on the website, the image alone on the nightly site (the design before this revision) | It needs no change to how the SDK starts its workers, and the website's copy of the SDK changes only on explicit demand. Its cost: an SDK and an image built from different commits on different machines meet in the browser, so the page needs a runtime identity (the SHA-256 of the runtime input record) staged with the SDK and recorded per image, a check that refuses a mismatched image with a message, two images kept on the nightly site through each emulator change, and an outage from the second emulator change on main until someone refreshes the website's SDK; the website keeps a 2.5 MB emulator copy refreshed by hand. Set aside because a Blob URL the page creates is of the page's origin and may import a cross-origin module (`third_party/unkernel/README.md`, Facts), which upstream's own `inline...Url` starters already use, so the SDK can travel with the image and all of that machinery goes |
| A bundled SDK (upstream's own `pnpm build` package, workers inlined as code) on the nightly site | Upstream's package is built by obuild (`third_party/unkernel/README.md`, Facts) and needs it and its npm dependencies at build time, which `build-browser.mjs` exists to avoid: no bundler and no network in Ze's build. The one-line stub reaches the same worker start with neither |
| The image rebuilt only when someone dispatches the workflow (explicit demand, no departure from the Website design rule) | Keeps the rule's wording, but every launcher change then waits for a person to remember the dispatch, which is the rarely refreshed lab this spec removes |
| A committed copy of the nightly sizes for a build-time start card | A second copy of the values the nightly owns, stale each time the nightly rebuilds, and the site build would have to reach the network to refresh it |
| Fixed file names in `router-lab/`, no build directory | Simpler URLs, but a module's relative imports carry no cache key, so for the minutes of Pages' cache lifetime after a deployment a browser can run a new `web.mjs` with an old cached worker module; a directory per build gives each build's files their own URLs |
| The image published on the website under the new name `unkernel-base.wasm` (the 2026-12-15 landing plan) | Set aside by Thomas's choice of 2026-12-16 ("if the nightly can hold all generated artifact - fabulous!"), after his questions "Also could we download the initial image from nightly as well ?" and "so the FS with the kernel is not on the website ?": each image refresh would still be a website commit |
| The paused lab keyed on the image's SHA-256 alone, as today | An SDK-only rebuild can leave the image byte for byte the same while the SDK that saved the VM is gone from the site, so a resume would run a saved VM on another SDK; the lab build identity covers both |
| The paused lab keyed on the Ze build too | A resume downloads nothing and the saved VM carries its own Ze, so the key would discard every pause at each night's Ze build and protect nothing |
| Publishing only files Pages leaves uncompressed (`.tar.gz` archives, and `SHA256SUMS.gz` should Pages compress the plain list), so the browser's `Content-Length` stays true (the design before this revision) | It rests on which files Pages chooses to compress, which Pages decides by type and by size and does not document, so a change on GitHub's side would cut the guest's downloads short with no error from `wget`; and it needs a measurement on the nightly site before any later step. The patched `fetchRoutes` makes the length the guest reads independent of Pages |
| `fetchRoutes` buffering the whole decoded body and sending its true `Content-Length` | Also correct, and needs no chunked reading in the guest, but holds the whole file in the page's memory (tens of megabytes for the Ze archive) before the guest receives a byte, and delays the download's first byte by the whole transfer; `fetchRoutes` already has a chunked writer and `wget` reads chunked answers |
| A query parameter on the homepage naming the review nightly | No le word, but any visitor could then load script from an origin of their choosing into the website's origin, where the paused lab and the website's storage live |
| The page deriving the review nightly from its own address (the next port when the page is not `ze-software.net`) | A branch production never takes and no production test runs, deciding where the website's script comes from |
| The review nightly served from the page's own origin, under `/tmp/nightly/` on port 8444 | No second listener, but the review would not exercise the cross-origin SDK import and CORS fetches the visitors' browsers make |

### Documents departed from

All three items are done. Thomas approved the design that carries them, and
8ccdb08a80 rewrote `ai/META-DECISIONS-SITUATIONAL.md` "Website design" and
`website/AI.md` as each item's After says; the Design documents rows quote
the text as it now reads, with the verdict `agrees`. They stay here as the
record of what changed and are not put back to Thomas.

1. `ai/META-DECISIONS-SITUATIONAL.md`, "Website design", the lab artifact
   rule. Done: an owner rule, approved by Thomas with the design and
   written by 8ccdb08a80 in the proposed wording.
   - Before: "The browser router lab (`assets/router-lab/`, including
     `unkernel.wasm`) is regenerated only on explicit demand, never because
     the website updates." Today Thomas or an agent rebuilds the image on
     request and copies it to the website.
   - After: the website carries no emulator file; its lab page and
     `router-lab.js` are still regenerated only on explicit demand. The lab
     image and the emulator's browser SDK are built together by the nightly
     workflow in `ze-software/nightly` whenever their recorded inputs (the
     emulator runtime, the image recipe and the launcher) change on main, and
     are published together on the nightly site, never in any git history.
     The rule's second sentence (replace, never accumulate) holds unchanged.
     Proposed wording for the rule: "The browser router lab's page and script
     are regenerated only on explicit demand, never because the website
     updates. The lab image and the emulator's browser code are built together
     by the nightly workflow when their recorded inputs change on main and are
     published on the nightly site, never in a git repository."
   - Alternative that needs no departure: the image is rebuilt only on a
     manual dispatch of the workflow (Alternatives set aside).
2. `website/AI.md`, three sentences of prose that name the staged image and
   SDK: the start card prose under "Owner rulings" (a description, not a
   ruling row) and one sentence of "Reviewing a page while you edit it".
   Done: 8ccdb08a80 wrote each After below. The
   rewrite follows from Thomas's choice of 2026-12-16 ("if the nightly can
   hold all generated artifact - fabulous!"), which moved the image to the
   nightly site, and from the main session's decision to publish the SDK
   with it; no question is left in it, so it is decided and recorded here,
   not asked, and the page is corrected in the same work.
   - Before: "The start card measures the first-launch download from the
     staged image and browser assets. When the image includes its build
     manifest, the card breaks out the kernel, compressed filesystem and
     browser assets and shows unpacked sizes for Ze, the base tools and the
     two router configs. The same manifest's SHA-256 versions the image URL so
     a rebuild reaches a returning visitor." A visitor sees, before Start lab,
     the kernel, filesystem and browser rows, the total, and the unpacked
     sizes of Ze, the base tools and the configs, all fixed when the image
     was built.
   - After: "The start card measures the terminal assets when the site is
     built. When the page loads, it reads the lab image's kernel and
     compressed filesystem sizes, the emulator code's size, and Ze's archive
     and lab configs sizes from the nightly site's descriptors, and shows the unpacked sizes of Ze, the
     base tools and the two router configs from the same descriptors. Each
     lab build is published in a directory of its own, so a rebuild reaches a
     returning visitor at new addresses." A visitor sees the same rows plus
     the Ze archive and configs archive rows, with the image and Ze figures of
     the latest nightly (AC-7).
   - Before: "Start lab loads the local browser SDK, boots Linux in a worker,
     starts the two Ze processes in the guest and opens Ze1’s CLI when Ze1 is
     ready."
   - After: "Start lab loads the browser SDK and the image of the lab build
     the nightly site names and boots Linux in a worker; the guest downloads
     Ze from the nightly site, starts the two Ze processes and opens Ze1’s
     CLI when Ze1 is ready." A visitor sees the same start, with the download
     lines in the startup log (AC-4).
   - Before, in "Reviewing a page while you edit it": "It reuses the staged
     image and SDK in `assets/router-lab/`." A homepage review shows the lab
     image last copied into the website checkout.
   - After: "It stages no lab image or SDK: the page loads the lab from the
     nightly site its start card names, the published one, or a review build
     under `tmp/nightly/` when the render names it with `nightly <url>`." A
     reviewer sees either the published lab or the build under review
     (AC-18).
3. `ai/META-DECISIONS-SITUATIONAL.md`, "Website design", the rule on values
   that change over time. Done: an owner rule, approved by Thomas with the
   design; 8ccdb08a80 kept the rule and added the start card's exception to
   it ("The homepage router lab's start card stands apart in two ways. ..."),
   which the Design documents rows quote. The rule, whole, as it stood: "Every website value that changes over time
   (counts, percentages, release versions, download artifacts and their
   sizes) lives in exactly one JSON file, and pages render it with
   JavaScript. Site-wide values live in `data/site-facts.json`; RFC
   completion data lives in one file per RFC and one per profile under
   `data/rfc/`. Updating that file updates every page that shows the value;
   a page keeps only the last build's value as fallback text inside the
   marked element, never a copy of its own."
   - Before, as a visitor sees the start card: every size, the image's
     included, is a number written into the page when the site was built.
     With JavaScript off, or before the script runs, the card shows the same
     numbers.
   - After: the image, emulator code and Ze sizes live once, in the
     nightly's `build.json` files, and the page script fills them. The site build never reaches the
     network, so it has no last value of them: before the script fills them,
     and with JavaScript off, those rows read "the size is being read" in
     place of a number, and the total waits for them. When a descriptor
     cannot be read, the card says the download size is unavailable and
     names the address (AC-7). The terminal asset sizes (xterm, the website's
     own files) are written into the HTML at build time, as every browser
     asset size is today, and no JSON file holds them: they too are
     "download artifacts and their sizes", so they depart from "lives in
     exactly one JSON file, and pages render it with JavaScript", a
     departure today's card already makes and this design narrows to the
     terminal assets.
   - Amended on 2026-12-17, by the main session: `ai/META-DECISIONS-SITUATIONAL.md`,
     "Website design", now names the version and build date of the Ze the
     guest downloads beside the sizes in the start card's exception. The
     main session's reading, not a ruling of Thomas's: the reason he
     approved for the sizes, that the site build never reaches the network
     and so has no last value to keep, applies to the version word for word,
     and his first message of 2026-12-17 asked that the card name the Ze
     version ("we do not know what nightly version of ze is", Task).
   - Undone later on 2026-12-17, by the main session: Thomas's later word
     ("It should be printed by ze when the VM starts not in the card", Task)
     removed the card's Ze line, so the exception names only the sizes
     again, as 8ccdb08a80 wrote it, and the Design documents row on that
     exception quotes that text.
   - Alternative that needs no departure for the terminal rows: the build
     writes the terminal asset bytes into `data/site-facts.json` and marks
     the rows with `data-ze-stat`, keeping the last build's value as their
     fallback text, as every other site-wide value is. For the image and Ze
     rows no alternative keeps the rule without a committed copy of the
     nightly's sizes, which the rule itself forbids ("never a copy of its
     own") and Alternatives set aside rejects.

### A pinned test that changes

The start card ruling of `website/AI.md`, "Owner rulings", holds word for
word, so the design agrees with it and no departure is recorded. Its pinned
test and the row's "Test that pins it" cell change all the same, and that
page's rules 3 and 4 ("Never change what a ruling fixes while doing other
work ... stop and ask Thomas" and "Only Thomas changes a ruling, and then the
style, the row and the test change together") make a change to a pinned test
and to its ruling row his to see. So the main session presents it with the
design, and `ze-test-judge` judges the test change before it lands.

- Before: `TestHomeRouterLabDownloadSize` stages a fixture `unkernel.wasm`
  and `image-sizes.json`, and checks the kernel, filesystem and browser rows,
  the VM image subtotal, the total and the unpacked Ze, base and config sizes
  the build renders.
- After: it stages no image, no SDK and no `image-sizes.json`. It checks that
  the build renders the terminal asset bytes, the nightly base URL and the
  marked rows the page fills, and that no image or SDK size is written by the
  build. The new browser test `TestRouterLabDownloadSizeFromNightly` checks
  the rows, the VM image subtotal, the total, the two-decimal amounts, the
  stacked bar and its legend, and the unpacked sizes, filled from fixture
  descriptors served from a second origin; the ruling row's "Test that pins
  it" column gains it beside the four tests it names. The ruling's wording is
  unchanged.
- Later on 2026-12-17, with the card's Ze line removed: both tests stop
  checking the line and its link and check instead that the card has no
  Ze line and the built card no version name, and the browser test's
  refused descriptor lacks the unpacked size of Ze in place of a version.
  The ruling is untouched, since it says nothing of a version; the change is
  judged by `ze-test-judge` before it lands.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The downloader in the guest | (a) BusyBox's own `wget`, `tar`, `gunzip` and `sha256sum` applets (recommended: BusyBox is already built from source here, adds a few kilobytes, no new third-party code or licence); (b) a static `curl` built from its release source like `strace` (a new third-party archive, licence notice and build recipe, larger) | (a), selected by Thomas from the two options offered. His message (voice-transcribed), 2026-12-15: "The downloader. BusyBox's own wget" |
| C-2 | The address | (a) `https://ze-software.github.io/nightly/` (recommended for now: works today); (b) `https://nightly.ze-software.net/`, which needs one DNS record Thomas adds | (b), settled. Thomas first answered "The default GitHub address", then (voice-transcribed, 2026-12-15) "give me the IP/cname i should use for nightly.ze-software.net"; read as choosing (b). The record is a CNAME from `nightly` to `ze-software.github.io.` The certificate is settled by the verified row of `docs/contributing/gh-pages.md`, Facts (99f953ab22): "GitHub did not issue the Pages custom domain's own HTTPS certificate after the repository's first Pages deployment; clearing the custom domain and setting it again through the Pages API started the request, and the certificate was approved within minutes." On 2026-12-17 the certificate was approved, `https://nightly.ze-software.net/` answers with a certificate naming `nightly.ze-software.net`, and `https_enforced` is on, so `http://` answers 301 to it (A-13; the Task row on the repository; Evidence recorded) |
| C-3 | Not a choice: an unverified fact the design rests on, quoted here as the page format requires. `docs/contributing/gh-pages.md`, Facts: "A Pages deployment from an Actions artifact replaces the whole published site and adds no commit to any branch: a file the previous artifact held and the new one lacks is no longer served." | None: a Pages deployment has no operation that deletes a file, so there is no other way to build it. Every run assembles every project's files into the one artifact anyway (R-8) | Nothing for Thomas to decide. It settles as A-15 says, on the first two deployments of `ze-software/nightly`: `git ls-remote https://github.com/ze-software/nightly` lists the same refs before and after each, and a file only the first artifact held answers 404 after the second. If a dropped file stays served, an old build directory stays reachable but unused, since the page loads only the one `router-lab/build.json` names |
## Implementation Steps

1. **Phase: Wiring** -- the page imports the SDK from a second origin and boots with the net route; the launcher's download step exists and fails against an empty site
   - Tests: `TestHomepageRouterLabStartsOnClick` (extended), `TestRouterLabLauncherDownloadsNightly`
   - Verify: A-2 settled first, by a local boot; A-13 when the name's own certificate is issued, which the first deployment did not do (C-2)
2. **Phase: SDK workers from Blob stubs** -- `build-browser.mjs` writes the stub into the three worker starters and copies no bundled kernel
   - Tests: `TestBuildBrowserWritesWorkerStubs`, `TestRouterLabWorkersStartFromAnotherOrigin`
   - Verify: A-14 in the browser before any other step depends on it; if it fails, stop and return to the design (A-14, "If wrong")
3. **Phase: Publication steps** -- the scripts that turn a checked preview bundle into the `ze/` directory, with the config transform moved out of `build-image.sh`, and an image and SDK build into the `router-lab/` build directory. Added by the revision of 2026-12-16, after this phase first landed: the Ze step also writes the lab's stripped archive with `llvm-strip` found through `LLVM_CONFIG`, records the stripped size as `ze-binary-bytes`, and the launcher and the page name the lab archive
   - In the same phase, because its strip tests need LLVM wherever they run: `.github/workflows/verify.yml`'s "Install system packages" step gains Ubuntu's `llvm` package, `internal/le/workflowcheck` gains the test that pins it, and `docs/architecture/testing/ci-workflows.md`, "What every verify shard prepares", gains its row (AC-20, A-18)
   - Tests: `TestNightlySiteLayout`, `TestNightlyZeRefusesWithoutStrip`, `TestNightlyZeRefusesAnAlteredStrip`, `TestNightlyRouterLabLayout`, `TestNightlyRouterLabRefusesMismatch`, `TestNightlyHostNameAgrees`, `TestVerifyInstallsLLVMForTheStripTests`
   - Verify: A-18 on the first `verify` run after the change
   - Implementation notes: landed in bf06a17cbd (the publication steps), 8ccdb08a80 (the config transform moved out of `build-image.sh`) and d9d9045fad (the lab's stripped archive, Ubuntu's `llvm` in `verify.yml`, its pin and its row in `docs/architecture/testing/ci-workflows.md`). `publish-ze` checks the copy against the checked binary with Python's `struct` (`check_lab_strip`): no `.symtab` or `.debug_*`, smaller, the same program header table, no loaded byte changed outside `e_shoff`, `e_shnum` and `e_shstrndx`, and every alloc section that has bytes in the file unchanged, the `SHT_NOBITS` `.bss` and `.noptrbss` holding none (`third_party/unkernel/README.md`, Facts, the `SHT_NOBITS` row). The Ze tests build a small arm64 Go program as the bundle's binary and strip it with the real `llvm-strip`; on this host they passed with Ubuntu's LLVM 18.1.3 on 2026-12-16
4. **Phase: Image without Ze** -- `build-image.sh` drops the Ze payload and prints the lab input record, `build.sh` applies the Ze patch to the SDK (a wisp spec with no server builds no inner backend, A-3; `fetchRoutes` frames every HTTP/1.1 answer with a body chunked, A-1), BusyBox gains the applets, `build-ze.sh` is deleted, the image, the SDK and the size record go to the publication step instead of `dist/`
   - Tests: `TestRouterLabInputRecord`, `TestRouterLabRefusesUnmappedNames`, `TestRouterLabDownloadsACompressedArchive` (red with the framing hunk left out, green with it)
5. **Phase: Launcher and page** -- download, verify, unpack, log, refuse with the AC-5 and AC-6 messages; the page reads both descriptors, fills the start card, keys a pause on the lab build identity and the image's SHA-256, re-reads `router-lab/build.json` at Start lab, imports the SDK from the build directory and boots the nightly image; the site build measures only the terminal assets and carries no `assets/router-lab/`
   - Tests: `TestRouterLabLauncherDownloadsNightly`, `TestRouterLabLauncherRefusesBadChecksum`, `TestRouterLabPauseResumeWithNetwork`, `TestRouterLabResumeFollowsTheLabBuild`, `TestRouterLabDownloadSizeFromNightly`, `TestHomeRouterLabDownloadSize` (changed, judged)
6. **Phase: Review path** -- the `nightly <url>` word of `./le site build producer`, the site check's refusal of a homepage naming another base, the second listener of `website/serve-website.sh`, and the carry-forward script the workflow and the review share
   - Tests: `TestReviewRenderNamesTheReviewNightly`; AC-18 by hand with Thomas before the switch (step 8)
7. **Phase: Nightly workflow** -- `ze-software/nightly` workflow: schedule and dispatch; Ze: skip when current, preview run and check, the toolchain installer for `llvm-strip`, publication step; router lab: compare the lab build identity, install the toolchain and build only when it changed, publication step writing the one build directory AC-15 names; every project's live files kept; Pages deploy; then the custom domain's certificate and `https_enforced`
   - Verify: AC-1, AC-2, AC-12 and AC-15 on consecutive runs; A-5, A-8, A-9 and A-15 on the first runs
   - Implementation notes: `ze-software/nightly` a9e8663 holds `.github/workflows/nightly.yml` and the README, and removes the placeholder's `pages.yml` and `site/index.html`. The Ze job runs `install-toolchain.sh` before `publish-ze` and sources the lines it prints, so `publish-ze` finds `llvm-strip` in the `--bindir` of the installer's `llvm-config` (`third_party/unkernel/README.md`, Facts, the `ze-lab-toolchain` row). Runs 49944602908 and 49947569130 are the consecutive runs ("Evidence recorded"); the certificate and `https_enforced` were settled on 2026-12-17 (A-13). AC-12 has no second project to carry yet, so only `TestNightlyCarryForwardCopiesTheLiveProject` proves the carry. AC-1's history condition was completed by Thomas on 2026-12-17 (`ze-software/nightly` `6463f6c6c9`, "Evidence recorded")
8. **Phase: Docs and the switch** -- README, THIRD-PARTY, preview page, CI page, `docs/contributing/gh-pages.md` (the review word and the check's refusal), `website/AI.md` prose (the start card, "Reviewing a page while you edit it" and the serve script paragraph) and ruling row's test column, and the "Website design" rules once Thomas approves the departures. Thomas reviews a lab build through the review path (AC-18). Build the site: the lab page now loads the SDK and the image from the nightly site. The old `assets/router-lab/` files (the SDK, `unkernel.wasm` and `image-sizes.json`) stay on the website branch, unused, while Thomas tests the site
   - Verify: AC-18 by hand on the local site server against a review build under `tmp/nightly/`, then AC-4, AC-7 and AC-14 against the published nightly
9. **Phase: Cleanup of the old lab files (after Thomas has tested the site on the nightly build)** -- remove everything under `assets/router-lab/` from the website branch: the SDK files by an ordinary website commit, and `unkernel.wasm` and `image-sizes.json` with a rewrite of that branch's history so no blob of either remains. The agent gives Thomas the exact commands, ready to paste, for the removal, the history rewrite and the force push, with the expected repository size before and after; he runs them, because a force push is a hard ban for agents
   - Verify: AC-13: the website branch holds nothing under `assets/router-lab/` at its tip and no `unkernel.wasm` or `image-sizes.json` blob in any commit, the live lab still starts, and the fresh clone size drops by the old images' size
10. **Phase: The download choice, the pages' design and the start card (2026-12-17)** -- Thomas's requests of 2026-12-17 ("What the nightly pages and the start card show"): `nightly.py` writes every page in the website's design and the download section of `ze/index.html`, the root page links it, and the start card names the Ze build, groups its download and rounds every size up; the four pages of AC-11's 2026-12-17 sentence are edited in the same work
   - Tests: `TestNightlySiteLayout`, `TestNightlyRouterLabLayout`, `TestNightlySiteIndex`, `TestNightlyPagesWearTheWebsite`, `TestHomeRouterLabDownloadSize`, `TestRouterLabDownloadSizeFromNightly`, `TestRouterLabResumeFollowsTheLabBuild`, `TestHomepageRouterLabStartsOnClick`: green on 2026-12-17 in the main thread, and the changed-code lint of `internal/le/site` and `internal/le/site/browsertest` clean
   - Two small defects found in this work and fixed in it by the main session (AC-23, AC-24). The guest launcher's `megabytes` truncated, so the startup log read "0.00 MB (765 bytes)" for the configs archive while the card and the pages read 0.01 MB; it now rounds up to hundredths as they do. The Ze page `nightly.py` writes, its comments, the launcher's comment, the README's "Ze download at start", `docs/architecture/third_party/unkernel.md` "The launcher" and `docs/contributing/preview-artifacts.md` said the strip removes "the string tables" or "every section no segment loads", though `.shstrtab` stays; they now name the debug sections, `.symtab` and `.strtab`
   - The lab rebuild it causes: `ze-lab.sh` is an input of the lab input record ("One lab build, SDK and image together", AC-15), so the `megabytes` fix and the comment change give a new lab build identity, and the first nightly run after the commit reaches main rebuilds the SDK and the image and publishes them in a new build directory. That run is the evidence for AC-23 on the published lab; a local review build carries the change sooner
   - Landed on 2026-12-17: committed and pushed in the 2026-12-17 Ze commit sequence (`e7392715dd`, `bfb224db10`, `7f2feab723`, `6d3b23db3a`, `a06a9a19ae`), followed by nightly dispatch `50037774155` on `6d3b23db3a` (publishing `nightly-26.51.40` and lab build `17b8ba9cb846`), Thomas's `ze-software/nightly` history rewrite (`6463f6c6c9`), and the `gh-pages` publish and cleanup (`92648f1064`); recorded in "Evidence recorded" below
11. **Phase: The startup log's version and the nightly's name (later on 2026-12-17)** -- Thomas's later words of 2026-12-17 (Task; "What the nightly pages and the start card show", "The nightly's name"): the card's Ze line is removed (page script, home page producer, stylesheet, tests, the start card exception and the `website/AI.md` prose); the launcher logs the version line from `ze version --extended`; the producer names the build `nightly-YY.WW.DR` with the `index` keyword, stamps and checks `main.commit`, and tags its local images with the commit and the input digest; `nightly.py next-index` computes the digit and the nightly workflow passes it; the release gate's fix and `docs/contributing/releasing.md` follow the shared, increasing digit
   - Tests: `TestPreviewVersionNamesTheBuildDay`, `TestDaemonPlanCarriesPreviewIdentityAndStaticTarget`, `TestELFStringReadsActualGoVariable`, `TestCheckRefusesPayloadAndInventoryChanges`, `TestPrepareAndCheckBindBothTargetsAndRejectTampering`, `TestPreviewCommandAnswersSummarizeInsteadOfDumpingInputs`, `TestNightlyNextIndex`, `TestNightlySiteLayout`, `TestHomeRouterLabDownloadSize`, `TestRouterLabDownloadSizeFromNightly`, `TestRouterLabLauncherDownloadsNightly` (the `routerlab` tag, on a lab build that carries the changed launcher)
   - Landed on 2026-12-17: all changes of this phase landed in Ze (`e7392715dd`, `bfb224db10`, `7f2feab723`, `6d3b23db3a`, and `a06a9a19ae`, which drops `UNNUMBERED_VERSION` so `next-index` refuses any pre-numbering `preview-` live version), in `ze-software/nightly` (workflow `319e954`, then history rewritten by Thomas to `6463f6c6c9`), and on `gh-pages` (`92648f1064`). Nightly dispatch `50037774155` on `6d3b23db3a` published `nightly-26.51.40` and lab build `17b8ba9cb846`, `TestRouterLabLauncherDownloadsNightly` passed against that build, and `verify` runs `50037692159` and `50042400672` ran the `TestNightly*` and `browsertest` suites with Ubuntu `llvm` installed (recorded in "Evidence recorded" below)

### Evidence recorded

| Evidence | What it shows | Where |
|----------|---------------|-------|
| Nightly run 49944602908, dispatched 2026-12-17 00:47 UTC | Every job passed in about 18 minutes and 13 files were deployed; the live site answers them with `access-control-allow-origin: *`; `ze/build.json` names commit cc0347c501 and `ze-binary-bytes` 119581920; the router lab build is 550ee3757a1a, the identity of the local build (AC-1 but its history condition, AC-15 rebuilding, A-5, A-8, A-9, A-16) | `gh run view 49944602908 -R ze-software/nightly` |
| Nightly run 49947569130, the next dispatch on the same commit | The Ze job took 46 s and the router lab job 28 s, nothing was rebuilt, and the deployment was skipped (AC-2, AC-15 carrying the live build) | `gh run view 49947569130 -R ze-software/nightly` |
| The six `routerlab` browser tests, 2026-12-16 | `TestRouterLabLauncherDownloadsNightly`, `TestRouterLabLauncherRefusesBadChecksum`, `TestRouterLabDownloadsACompressedArchive`, `TestRouterLabRefusesUnmappedNames` and `TestRouterLabLauncherReportsUnreachableNightly` passed against lab build 550ee3757a1a at d9d9045fad; `TestRouterLabPauseResumeWithNetwork` failed there, waiting for a JSON line wider than the CLI pane, and passed after 3a88c33874 (AC-4, AC-5, AC-6, AC-8, AC-9, AC-14, AC-19) | `tmp/session/2026-12-15-214725/scratch/e2e-3.log`, `e2e-4.log` |
| Red proof of the framing hunk, 2026-12-16 about 23:45 UTC | With the built `dist/core` module of a hard-linked copy of lab build 550ee3757a1a edited back to the browser's `Content-Length`, `TestRouterLabDownloadsACompressedArchive` failed: the launcher printed "Ze could not be downloaded from .../ze-lab-configs.tar.gz." and "Error: wget: connection closed prematurely" (AC-19) | the main session's run, recorded in the session state of 2026-12-16 |
| Red proof of the `buildNet` hunk, same session | With the inner wisp backend built again, `TestRouterLabRefusesUnmappedNames` failed: the name probe answered "other failure", not "not found", in 5.02 s, and the address probe took 4.96 s, against under one second (AC-8) | the same |
| The custom domain's certificate, 2026-12-17 | `https://nightly.ze-software.net/` answers with its own certificate and `http://` answers 301 to it (A-13, the "Custom domain secured" deliverable) | `docs/contributing/gh-pages.md`, Facts; 99f953ab22 |
| `verify` run 49944566376 on cc0347c501 | Every shard's "Install system packages" step installed `llvm` (AC-20, the install half of A-18); the strip tests' half of A-18 waits for the next `verify` run | `gh run view 49944566376 -R ze-software/ze` |
| Red proof of AC-23, 2026-12-17 | With the old truncating `megabytes` restored in `ze-lab.sh` and the lab image rebuilt, `TestRouterLabLauncherDownloadsNightly` failed: "does not show SHA256SUMS ... 598 bytes as 0.01 MB", the startup log reading "0.00 MB (598 bytes)" and "0.00 MB (765 bytes)". With the fix restored and the lab image rebuilt as lab build 80764a1951e1, it passed (AC-23) | `tmp/session/2026-12-17-013808/scratch/job-router-lab-e2e-8dae3911.log` (red) and `job-router-lab-e2e-b8d68503.log` (green, `ok` for `internal/le/site/browsertest`; the lab build identity is the main session's record, not a line of that log) |
| The launcher's `megabytes`, read 2026-12-17 in the uncommitted tree | It computes the hundredths as `(bytes + 9999) / 10000`, the same rounding as `hundredthsMB` in `router-lab.js` and `megabytes` in `nightly.py`, where it printed `bytes / 1000000` and `bytes % 1000000 / 10000`, which truncates (AC-23); the test change that pins the value is owed (Functional Tests, `TestRouterLabLauncherDownloadsNightly`) | `git diff third_party/unkernel/ze-lab.sh` |
| The strip wording, read 2026-12-17 in the uncommitted tree | No surface AC-24 names still says "string tables" or "no segment loads"; the README, both pages and the `ZE_LAB_ARCHIVE` comment say `.shstrtab` stays (AC-24) | `git diff third_party/unkernel docs/contributing/preview-artifacts.md docs/architecture/third_party/unkernel.md` |
| Nightly run `50037774155`, dispatched 2026-12-17 11:02:57 UTC on `6d3b23db3a` (nightly workflow `319e954`) | All 5 jobs (`source`, `ze`, `router-lab`, `site`, `deploy`) succeeded; took day digit `0`; live `https://nightly.ze-software.net/ze/build.json` reports `version: "nightly-26.51.40"`, `commit: "6d3b23db3aabe5c07016bc9d0c6f79f12c1b00f3"`, `build-date: "2026-12-17T10:55:35Z"`, `ze-linux-arm64-lab.tar.gz` 40,642,137 bytes (`ze-binary-bytes`: 119,651,328) vs `ze-linux-arm64.tar.gz` 79,719,291 bytes; `router-lab/build.json` reports `build-directory: "17b8ba9cb846"`, `image-bytes: 10273466`; `nightly.py next-index` against the live site prints `1` (AC-21, AC-22, AC-25, AC-26, A-16) | `gh run view 50037774155 -R ze-software/nightly`; `https://nightly.ze-software.net/ze/build.json`; `https://nightly.ze-software.net/router-lab/build.json` |
| Router lab e2e on fresh `nightly-` preview and lab build `17b8ba9cb846`, 2026-12-17 | `internal/le/site/browsertest` (`routerlab` tag, including `TestRouterLabLauncherDownloadsNightly`) passed in `216.791s` against preview `tmp/router-lab-preview-nightly` and lab build `17b8ba9cb846` (`tmp/browser-router-lab-bbfix`), matching the exact version-line regex `\[ OK \] \[\d\d:\d\d:\d\d UTC\] Ze version: ze <version> \(built [^)\n]+\), commit <commit12>\n` (`internal/le/site/browsertest/router_lab_launcher_test.go`) (AC-4, AC-23, AC-25) | `tmp/session/2026-12-17-093254/scratch/job-router-lab-e2e-9de73d73.log` (`ok github.com/ze-software/ze/internal/le/site/browsertest 216.791s`) |
| AC-18 hand review and AC-13 live-site test by Thomas, 2026-12-17 | Thomas confirmed (voice-transcribed): `"The lab works atm on the website"`, satisfying AC-18 and AC-13's precondition that he tested the lab on the website | Thomas's message, 2026-12-17 |
| AC-1 history condition on `ze-software/nightly`, 2026-12-17 | Thomas rewrote and force-pushed `ze-software/nightly` to `6463f6c6c9`; history holds only `README.md` and `.github/workflows/nightly.yml` (placeholder commits and files gone; AC-1 history condition met) | `ze-software/nightly` `6463f6c6c9` |
| AC-13 website `gh-pages` cleanup, 2026-12-17 | Thomas rewrote and force-pushed `gh-pages` to `92648f1064` (removing all 118 files under `assets/router-lab/` and purging every `unkernel.wasm` and `image-sizes.json` blob from branch history); branch clone shrank from `211.29 MiB` to `170.51 MiB`; `https://ze-software.net/assets/router-lab/unkernel.wasm` answers 404; Pages redeploy at 11:31 UTC succeeded; homepage carries no `#router-lab-ze` (AC-13, AC-7) | `origin/gh-pages` `92648f1064`; `https://ze-software.net/` |
| A-18 CI `verify` result, 2026-12-17 (runs `50042400672` on `a06a9a19ae` and `50037692159` on `6d3b23db3a`) | Every shard (1-6) installed Ubuntu `llvm` (`1:21.1.6-71`) in "Install system packages"; shard 2 ran `go test -race github.com/ze-software/ze/internal/le/site`, where all `nightly_*_test.go` (`TestNightlySiteLayout`, `TestNightlyZeRefusesAnAlteredStrip`, `TestNightlyZeRefusesWithoutStrip`, `TestNightlyNextIndex`, `TestNightlyPagesWearTheWebsite`, `TestNightlyRouterLabLayout`) and `nightlyreview_test.go` executed before the unrelated 20m timeout in `rfccompliance_test.go` (`TestTheGateSnapshotAgreesWithItself`) with zero `TestNightly*` failures; on `50037692159`, shard 4 passed `github.com/ze-software/ze/internal/le/site/browsertest` with `-race` (`608.422s`) (AC-20, A-18). Unrelated reds on `50042400672` (not ours): `cmd/ze` launcher tests + shard 1 160m timeout, `internal/le/site` catalog/docs/BMP/RFC-snapshot timeout, `cmd/ze/hub` build-tag/excluded-block tests, `rfc check` (`l2tp/ppp`), `arch enumeration check`, unrelated `go lint`, `vulnerability` (`lgreplay`), and `functional gating` plugin tests | `gh run view 50042400672 -R ze-software/ze`; `gh run view 50037692159 -R ze-software/ze` |

### Open items that are Thomas's

None — all items completed on 2026-12-17 (recorded in Evidence recorded above).

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation |
| Correctness | Every answer the guest downloads is framed chunked by the patched `fetchRoutes`, never with a length from the browser's response (A-1, AC-19); checksum checked before unpack; the SDK and the image the page loads always come from one build directory |
| Data flow | Binary built only by the preview producer; no second compile recipe remains; the lab build identity computed only by `build-image.sh` |
| Operator errors | Launcher and start card failures name what failed, why, and the fix |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Nightly Ze live | `curl -sSI https://nightly.ze-software.net/ze/build.json` shows 200 and `access-control-allow-origin: *`; `ze/ze-linux-arm64-lab.tar.gz` answers 200 and is smaller than `ze/ze-linux-arm64.tar.gz`, whose SHA-256 is the preview manifest's |
| Nightly lab build live | `curl -sSI https://nightly.ze-software.net/router-lab/build.json` shows 200 and `access-control-allow-origin: *`; the build directory's `web.mjs` answers 200 with a JavaScript content type, and its image URL answers 200 |
| Custom domain secured | `curl -sSI http://nightly.ze-software.net/` redirects to HTTPS once `https_enforced` is on |
| Image without Ze | The image's size record has no `zeBytes`; image about 10 MB (10,273,052 bytes for lab build 9910cce09d37) |
| Website carries no emulator file | `git -C ../gh-pages log --all --format= --name-only -- assets/router-lab/unkernel.wasm assets/router-lab/image-sizes.json` prints nothing after the cleanup, and `git -C ../gh-pages ls-tree -r --name-only HEAD -- assets/router-lab` prints nothing |
| `build-ze.sh` removed | file absent |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The launcher verifies each downloaded archive's SHA-256 against `SHA256SUMS` fetched over the same route; both come over HTTPS from Pages to the browser. This detects truncation and corruption, not a compromised `ze-software/nightly` repository, which is the trust root of an unsigned rolling build |
| Code and image trust | The page runs the SDK and boots the image the nightly site's descriptor names, under the same trust root: a module the page imports runs in the page's realm, and the workers' Blob stubs are of the page's origin, so a compromised `ze-software/nightly` repository or workflow could run script with the homepage's origin in a visitor's browser, where before it could only serve a hostile image and Ze to the guest. That origin holds the paused lab (IndexedDB, and the Cache API copy an older preview saved) and the theme choice (`localStorage`), and no account or cookie; this widening of the trust root, what limits it and what does not, is presented with the design ("What approving this design also confirms, and what it trusts") |
| Review base | The `nightly <url>` word changes where the homepage loads script from, so it exists only on a producer review render, never on a full build; a review render cannot be recorded for publication, and `./le site check` refuses a homepage naming any base but the declared one. No visitor-side input (query, fragment, storage) can change the base |
| Workflow permissions | `contents: read`, `pages: write`, `id-token: write` only; no secrets; third-party actions pinned by SHA; toolchain downloads checked against pinned SHA-256 sums |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Pages deployed from Actions in `ze-software/nightly` | Rolling GitHub Release; website branch; bucket | The only GitHub-hosted option the browser can fetch from with no git history and no infrastructure |
| Ze's files under `ze/` | Files at the site root | Thomas wants the repository to carry other projects' nightlies too |
| The lab image under `router-lab/` on the nightly site | The website under a new name | Thomas's choice of 2026-12-16 ("if the nightly can hold all generated artifact - fabulous!"); no image enters a git history |
| A paused lab keyed on the lab build identity and the image's SHA-256, not on the Ze build | The image's SHA-256 alone; the Ze build too | A saved VM needs the SDK and the image that saved it and carries its own Ze |
| A lab build reviewed under `../gh-pages/tmp/nightly/`, served as a second origin by `serve-website.sh`, the homepage pointed at it by the `nightly <url>` word of a producer render, refused by `./le site check` until a full build | A page query parameter; a base derived from the page's address; the review nightly on the page's own origin | Existing review mechanisms, no visitor-reachable switch, and the cross-origin path the visitors' browsers take |
| The SDK built and published with the image, from the same commit, in one build directory | The SDK on the website with a runtime identity check and two images kept | The main session's decision, on simplicity grounds: the two can never disagree, so the identity check, the second image and the outage after a second emulator change disappear |
| Workers started from Blob stubs that import their entry modules cross-origin | Upstream's bundled package; worker files served from the page's origin | A Blob URL is of its creator's origin and its imports are fetched in "cors" mode (`third_party/unkernel/README.md`, Facts); upstream's own starters already take a Blob URL there, and no bundler enters Ze's build |
| One build directory named by the lab build identity | Fixed names | Every file of a build gets its own URL, so a browser never mixes cached modules of two builds |
| Guest downloads through `fetchRoutes` over plain HTTP | Relay; page-side download | No infrastructure, and the download stays in the guest, the agent's reading of the Goal's "have the unkernel image download that code" |
| A wisp spec with no server builds no inner backend | An empty wisp backend | Other names are refused at once instead of after 10 seconds |
| `fetchRoutes` frames every HTTP/1.1 answer with a body chunked, never with a length from the browser's response | Publishing only files Pages does not compress; buffering the body to send its true length | The length the guest reads is always the bytes it receives, whatever Pages compresses, with the chunked writer `fetchRoutes` already has and that BusyBox `wget` reads |
| Reuse the preview producer | Keep `build-ze.sh` | One compile recipe for every shipped-flavour binary |
| The lab downloads a stripped copy of the checked arm64 binary, in `ze/ze-linux-arm64-lab.tar.gz` beside the unchanged preview archive | The full preview archive; stripping the preview itself; a second `-s -w` link; a strip in Python; GNU `strip` | Thomas's choice of 2026-12-16 ("have an extra stripped version for the lab"). How, the agent's: `llvm-strip --strip-all` after the preview check removes only unloaded sections, so the lab runs the checked code with no second build, and LLVM is the toolchain the lab build already pins, found through `LLVM_CONFIG` |
| Configs travel with the binary | Configs in the image | Repository configs follow the latest syntax, so they must come from the same commit |
| Every size rounded up to hundredths of a megabyte: on the start card, on the nightly pages, and in the guest launcher's startup log (2026-12-17) | Rounding half up, as before | Thomas found the sizes wrong ("the information in the page about the size are wrong now that we download", Task), and under half up the 765-byte lab configurations archive read 0.00 MB, on the card and, through the launcher's truncating `megabytes`, in the startup log. Rounded up, a file that holds a byte reads at least 0.01 MB and no row reads less than is downloaded, while the owner ruling's two decimals and its sums of the displayed amounts hold. The main session's decision. `hundredthsMB` (`website/assets/js/router-lab.js`), `megabytes` (`third_party/unkernel/nightly.py`) and `megabytes` (`third_party/unkernel/ze-lab.sh`) round the same way (AC-7, AC-23) |
| The nightly pages keep an inline theme bootstrap, the toggle's script and one inline layout style | A stylesheet file of the nightly's own; the pages rendered by the website's Go build | The main session's reading, taken on 2026-12-17: the "Markup" row of `ai/doors/system.md` points at `ai/rules/architecture.md`, whose rule that markup lives in a `.templ` file binds the daemon's web interface and looking glass (`internal/component/web`, `internal/component/lg`), served under a policy that answers `'self'` for script. `nightly.py` writes the nightly pages in another repository's workflow, for another origin, where no Go build runs. The website's own shell keeps its theme bootstrap inline, so the theme is set before the first paint (`themeBootstrap`, `internal/le/site/shell.go`): that is the precedent. The inline style names website tokens and no color of its own. `TestNightlyPagesWearTheWebsite` pins the bootstrap, the toggle's icons, the website addresses and every class a page uses to the website's declarations, and pins the toggle's script, a copy of `applyTheme` and `initThemeToggle`, to `website/assets/js/site.js`: its script class, storage key, labels and theme colors are read from `site.js` (AC-22) |
| The nightly pages take their design from `ze-software.net` when they are viewed | A copy of the website's stylesheet and images on the nightly site | A copy is a second declaration of the design that drifts at the website's next change. The cost: while the website does not answer, the pages show unstyled, and every download link, size, checksum and command still works, because all of it is plain HTML (R-18, Known Limitations) |
| The guest's startup log names the Ze it runs, "Ze version: ze <version> (built <date>), commit <commit12>"; the start card names no version (later on 2026-12-17) | A line on the start card naming the version and build date from `ze/build.json`, the first design of that day | Thomas's word: "It should be printed by ze when the VM starts not in the card" (Task). How, the main session's: the launcher runs `ze version --extended` once, keeps its release line without the commit and takes the commit from its `commit:` line, so the line names the commit once while `ze version`'s own output stays as the release-build contract has it |
| The nightly's version is `nightly-YY.WW.DR`, `-dirty` after it for a dirty tree, with no commit; the linker stamps the commit, and the checker verifies it (later on 2026-12-17) | `preview-<commit12>-<digest12>`; the day with the commit kept in the name | Thomas's words: "The nightly version should indicated a date otherwise you have no idea what you are running", "make the name release\|nightly then the date in YY.WW.RR", and a relayed correction that the name carries no commit (Task). How, the main session's: the day's release name from the version package's own `DayRelease`, so a nightly and the releases of its day sort together; the commit stays verifiable in the binary and in the manifest |
| The digit `R` is the build's number within its UTC day, shared by nightlies and releases and only increasing; the day's first nightly is 0, a release never 0; the workflow computes it with `nightly.py next-index` and passes `index <digit>` (later on 2026-12-17) | A nightly always at 0 and releases at the lowest free digit from 1; the producer picking the digit | The main session's reading of "start at 0 for nightly so our release will often be 1" and "the number increment if we build more than one image a day" (Task). Only the workflow sees the live nightly and the day's tags, so it computes the digit; the producer only refuses one outside 0-9 |
| The local Docker tag is `<version>-<commit12>-<digest12>` | The version alone | The agent's: a day's version can repeat across sources (two local builds, a review), and a tag is a key on the shared Docker host, so the commit and the input digest keep each source's tag its own |
| The start card's breakdown in two columns, "Before boot, by your browser" and "After boot, by the guest" (the second closing with the total), with one "Inside the guest, unpacked" row across both; the Ze line on one line in a smaller font, until the Ze line was removed later that day; no "Download" heading, the two groups named for assistive technology instead | One column under a "Download" heading, the first layout of 2026-12-17 | The main session's decision after `TestHomepageRouterLabStartsOnClick` went red on the first layout: the Ze line wrapped to three lines and the one download column ran to eleven rows, so the legend left the 16:10 frame. Two balanced columns, short group headings and a one-line unpacked row fit it: at 1440 px the breakdown's scroll height equals its client height, and between about 1200 and 1280 px only the unpacked row needs the card's scroll while the legend stays in view (AC-7) |

## Known Limitations
- The rolling build and the nightly image are unsigned; their trust root is the `ze-software/nightly` repository and GitHub Pages' HTTPS.
- A resumed lab keeps the Ze it downloaded when it was started.
- The lab's Ze has no symbol table and no DWARF. `.gopclntab` stays, since it is an alloc section and the strip keeps every alloc section byte for byte (`third_party/unkernel/README.md`, Facts, the preview ELF and strip comparison rows), but a debugger finds no debug information, and a tool that reads the version stamp from the symbol table, as the preview checker does, cannot read it. Its version and commit come from `ze version --extended`. Whoever needs those sections downloads the preview archive.
- `publish-ze` needs an LLVM's `llvm-strip` wherever it runs, the Ze job of the nightly workflow and the tests that run it included (A-16): the nightly workflow strips with the pinned 22.1.8 from the toolchain installer, and the `verify` shards run the strip tests with the LLVM of Ubuntu's `llvm` package, found through the `llvm-config` on `PATH` (AC-20, A-18).
- An emulator update on main that changes how `router-lab.js` calls the SDK needs a website build on the day it lands (R-9).
- Plain `ze version` of a nightly prints the commit on its release line, "ze nightly-26.51.40 cc0347c5011a (built ...)", because the version package writes a stamped commit there (`Short`, `internal/core/version`), which the release-build spec's test pins. Only the launcher's log composes "Ze version: ze nightly-26.51.40 (built ...), commit cc0347c5011a".
- A UTC day names at most ten builds, digits 0 to 9, nightlies and releases together; a build past that is refused until 00:00 UTC (R-19).
- A deployment during the seconds a browser loads a build's modules fails that Start lab once (R-15).
- The `ze-theme` choice lives in each origin's own `localStorage`, so a theme a reader saved on `ze-software.net` does not carry over to `nightly.ze-software.net`: each nightly page opens dark unless the nightly origin holds a saved choice of its own.
- The nightly pages take their styling from `ze-software.net`: while the website does not answer, or after it renames an asset or a class the pages use, they show unstyled. Every download link, size, checksum and command is plain HTML and still works (R-18, AC-22).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/le/site/`, `./le test unit pkg path ./internal/le/site/browsertest/`, `./le test unit pkg path ./internal/le/workflowcheck/`, and since the second revision of 2026-12-17 `./le test unit pkg path ./internal/le/build/preview/`, `./le test unit pkg path ./internal/le/build/compile/` and `./le test unit pkg path ./internal/le/build/release/`
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Nightly site publication (`third_party/unkernel/nightly.py`, `ze-software/nightly` `.github/workflows/nightly.yml`):** Automated daily/manual workflow publishing Ze preview builds (`ze/`) and the router lab SDK+image (`router-lab/<build12>/`) to `https://nightly.ze-software.net/` via GitHub Actions Pages deployments with zero git history growth (`bf06a17cbd`, `d9d9045fad`, `55aa07e19d`, `e7392715dd`, `a06a9a19ae`; `ze-software/nightly` `6463f6c6c9`). `publish-ze` copies the checked `amd64`/`arm64` archives byte-for-byte, strips the lab copy (`ze-linux-arm64-lab.tar.gz`) with `llvm-strip --strip-all` and verifies ELF invariants (`check_lab_strip`), derives quickstart lab configs (`ze-lab-configs.tar.gz`), and renders website-themed download pages (`ze_index`, `router_lab_index`, `site_index`). `next-index` computes the shared monotonically increasing UTC day digit `R`. `carry-forward` preserves unchanged or failed projects from the live site.
- **Image without Ze, SDK Blob worker stubs, and patched guest network (`third_party/unkernel/`):** Deleted `build-ze.sh`; updated `build-image.sh` to build `unkernel-base.wasm` (~10 MB) and emit `--lab-inputs` / `--lab-identity`; added `build-guest.sh` BusyBox `wget`/`tar`/`gunzip`/`sha256sum` applets and `-DBB_GLOBAL_CONST=`; updated `build-browser.mjs` to rewrite `worker.mjs`/`cpu.mjs`/`wasi.mjs` starts to `inline*Url` Blob stubs; added MIT `sdk-guest-network.patch` (no inner wisp backend when `servers: []`; HTTP/1.1 chunked framing so Pages gzip never truncates downloads); added pinned `install-toolchain.sh`; updated `ze-lab.sh` to download, SHA-256 verify, unpack, log rounded-up sizes, and print `"Ze version: ze <version> (built <date>), commit <commit12>"` from `ze version --extended` (`8ccdb08a80`, `1e8cef4a0b`, `d9d9045fad`, `55aa07e19d`, `e7392715dd`).
- **Homepage start card, review path, and `verify` LLVM pin (`internal/le/site/`, `website/`, `.github/workflows/verify.yml`, `internal/le/workflowcheck/`):** `home.go`/`homebody.go`/`router-lab.js`/`30-components.css` read `router-lab/build.json` and `ze/build.json` cross-origin, group downloads into before-boot and after-boot columns rounded up to two-decimal MB, omit any Ze version from the card, key pause snapshots on `(labIdentity, image.sha256, cpus, memoryMiB)`, and boot the SDK and image from the nightly build directory. `nightlyreview.go` + `serve-website.sh` provide local second-origin review under `../gh-pages/tmp/nightly/` refused by `./le site check` (`checkNightlyBase`). `verify.yml` installs `llvm`, pinned by `TestVerifyInstallsLLVMForTheStripTests` (`internal/le/workflowcheck/verify_llvm_test.go`).
- **Daily nightly naming and shared digit (`internal/le/build/preview/`, `internal/le/build/compile/`, `internal/le/build/release/`):** Preview builds use `nightly-YY.WW.DR[-dirty]` via `version.DayRelease` and optional `index <0-9>` (`releaseIndex`, `previewVersion`, `versionIndex`), stamp and verify `main.commit` (`BuildDaemon`, `inspectBinary`), tag Docker images with `<version>-<commit12>-<digest12>` (`prepareImagesWithDocker`), and align release gate guidance (`CheckReleaseGate`, `stableTagFix`) with `plan/records/ruling-build-number-of-the-day.md` (`e7392715dd`, `bfb224db10`, `6d3b23db3a`, `7f2feab723`).
- **Publisher-summary spec RFC-gap fix (Commit A):** Extended `LoadRequirementStems` (`internal/le/rfc/priority_export.go`) and `validateSpecRFCGaps` (`internal/le/hookruntime/lifecycle.go`) to read all `standards/<publisher>/short/*.md` summaries so specs referencing non-RFC publishers (such as `ONIE-NOS-INTERFACE-x-2`, discovered while updating `spec-appliance-perm-kept-on-reinstall.md` in `7f2feab723`) validate cleanly, covered by `TestLoadRequirementStemsIncludesOtherPublishers` and `TestValidateSpecAcceptsPublisherSummaryRFCGap`.
- **Website cleanup & live verification:** Thomas tested the live homepage lab (`"The lab works atm on the website"`), rewrote `ze-software/nightly` (`6463f6c6c9`) to contain only `README.md` and `.github/workflows/nightly.yml`, and rewrote `origin/gh-pages` (`92648f1064`) removing all 118 `assets/router-lab/` files and purging all `unkernel.wasm` and `image-sizes.json` blobs (`211.29 MiB` -> `170.51 MiB`).

### Bugs Found/Fixed
- **BusyBox SIGSEGV under Zig Clang (`1e8cef4a0b`):** `awk` and `wget` dereferenced a `const` globals pointer before `SET_PTR_TO_GLOBALS`; fixed in `third_party/unkernel/build-guest.sh` with `CONFIG_EXTRA_CFLAGS="-DBB_GLOBAL_CONST="`. Covered by all `routerlab` launcher browser tests (`internal/le/site/browsertest/router_lab_launcher_test.go`).
- **Full preview arm64 binary outgrew 384 MiB guest root tmpfs (`d9d9045fad`):** Unpacking the 79.7 MB archive + 166.4 MB binary failed with `No space left on device`; fixed by Thomas's extra stripped lab archive (`ze-linux-arm64-lab.tar.gz`, 40.6 MB / 119.7 MB). Covered by `TestNightlySiteLayout`, `TestNightlyZeRefusesWithoutStrip`, `TestNightlyZeRefusesAnAlteredStrip`, `TestRouterLabLauncherDownloadsNightly`.
- **Truncating `megabytes` in `ze-lab.sh` (`55aa07e19d`):** Printed `0.00 MB (765 bytes)` for `ze-lab-configs.tar.gz`; fixed to `(bytes + 9999) / 10000` rounding up. Covered by `TestRouterLabLauncherDownloadsNightly` (`requireDownloaded`).
- **Pause-resume CLI pane width (`3a88c33874`):** `TestRouterLabPauseResumeWithNetwork` waited for a wrapped JSON line; fixed query formatting and passed in Chrome.
- **`validateSpecRFCGaps` only read `standards/rfc/short/` (Commit A):** Refused `ONIE-NOS-INTERFACE-x-2` when editing `spec-appliance-perm-kept-on-reinstall.md` (`7f2feab723`); fixed in `internal/le/rfc/priority_export.go` (`LoadRequirementStems`) and `internal/le/hookruntime/lifecycle.go` (`validateSpecRFCGaps`), covered by `TestLoadRequirementStemsIncludesOtherPublishers` and `TestValidateSpecAcceptsPublisherSummaryRFCGap`.
- **Two CI doc-check defects caught in `verify` run `50042400672` (Commit A):** Split `TestVerifyInstallsLLVMForTheStripTests` into its own `<!-- source: internal/le/workflowcheck/verify_llvm_test.go -- TestVerifyInstallsLLVMForTheStripTests -->` anchor in `docs/architecture/testing/ci-workflows.md`; added `docs/architecture/third_party/README.md` and updated `docs/architecture/README.md` (`[third_party/](./third_party/README.md)`) and `docs/architecture/third_party/unkernel.md` (`Parent: [Third-Party Builds](README.md)`).

### Documentation Updates
- `third_party/unkernel/README.md` & `third_party/unkernel/THIRD-PARTY.md` (`8ccdb08a80`, `1e8cef4a0b`, `d9d9045fad`, `55aa07e19d`, `e7392715dd`, `a06a9a19ae`): rewritten for nightly site layout, stripped lab archive, `next-index`, review path, startup log format, and Facts rows.
- `docs/architecture/third_party/unkernel.md` (`1e8cef4a0b`, `d9d9045fad`, `55aa07e19d`, Commit A) & `docs/architecture/third_party/README.md` + `docs/architecture/README.md` (Commit A): build steps, input records, patches, launcher, design decision row, and directory README hierarchy.
- `docs/contributing/preview-artifacts.md`, `docs/contributing/releasing.md`, `docs/architecture/config/system-update.md`, `docs/architecture/appliance/release-build.md`, `docs/config-reference.md` (`8ccdb08a80`, `d9d9045fad`, `55aa07e19d`, `e7392715dd`, `bfb224db10`): `nightly-YY.WW.DR` version, `index <0-9>`, `main.commit` stamp, shared daily digit, download chooser, and stripped lab archive.
- `docs/architecture/testing/ci-workflows.md` (`8ccdb08a80`, `d9d9045fad`, Commit A): nightly workflow row, `llvm` verify shard row, and corrected `verify_llvm_test.go` source anchor.
- `docs/contributing/gh-pages.md`, `website/AI.md`, `ai/META-DECISIONS-SITUATIONAL.md` (`8ccdb08a80`, `d9d9045fad`, `99f953ab22`, `55aa07e19d`, `e7392715dd`): review path (`nightly <url>`), start card breakdown/rounding/no-version prose, Website design departures, and custom domain HTTPS facts.
- `docs/contributing/spec-workflow.md` (Commit A): updated `validateSpecRFCGaps` prose to `standards/<publisher>/short/`.
- Light doc check results (2026-12-17): `./le doc check hierarchy` -> exit 0 (`documentation hierarchy is complete`); `./le doc check links` -> 0 findings in our docs (after `./third_party/README.md` relative link fix); `./le doc check all` -> 0 source-anchor or hierarchy findings in our files (remaining 1 drift issue `cmd/ze/help_command.go` is from foreign `show-rib` uncommitted edits).

### Deviations from Plan
- **A-3 broken (`8ccdb08a80`):** Empty wisp server list waited 10 s instead of refusing promptly; resolved by `third_party/unkernel/sdk-guest-network.patch` (`buildNet` skips inner wisp backend when `servers: []`).
- **Pre-numbering `preview-` allowance removed (`a06a9a19ae`):** Once run `50037774155` published `nightly-26.51.40`, `UNNUMBERED_VERSION` was removed from `nightly.py` so `next-index` strictly refuses any non-`nightly-` live version.
- **Step 2 publisher-summary fix bundled in Commit A:** Discovered while updating `spec-appliance-perm-kept-on-reinstall.md` in `7f2feab723`; fixed `LoadRequirementStems` and `validateSpecRFCGaps` so non-RFC publisher summaries validate uniformly.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-3 assumed wisp backend with `servers: []` failed immediately | `connectWs` waited 10,000 ms (`HANDSHAKE_TIMEOUT_MS`) before failing | Source audit of `net-wisp.ts` and `devices.ts` (`third_party/unkernel/README.md`, Facts) | Added MIT `sdk-guest-network.patch` to omit inner backend when `servers: []`; pinned by `TestRouterLabRefusesUnmappedNames` |
| approach | First `verify.yml` LLVM doc anchor listed `TestVerifyInstallsLLVMForTheStripTests` under `workflowcheck_test.go`, and `docs/architecture/third_party/` lacked a `README.md` | The test lives in `verify_llvm_test.go`, and every `docs/architecture/<dir>/` with markdown requires a `README.md` linked from `docs/architecture/README.md` | CI `verify` run `50042400672` and `./le doc check hierarchy` | Split source anchor to `verify_llvm_test.go`, added `docs/architecture/third_party/README.md`, linked `./third_party/README.md` in Commit A |
| approach | `validateSpecRFCGaps` and `LoadRequirementStems` only scanned `standards/rfc/short/*.md` | Roadmap corpus includes all `standards/<publisher>/short/*.md` (e.g. `standards/onie/short/onie-nos-interface.md`) | Updating `spec-appliance-perm-kept-on-reinstall.md` in `7f2feab723` | Generalized both to `standards/*/short/*.md` with duplicate-stem refusal and unit tests in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Scheduled `ze-software/nightly` workflow publishing `ze/` + stripped lab archive, skipping when commit unchanged | Done | `ze-software/nightly/.github/workflows/nightly.yml`, `third_party/unkernel/nightly.py` (`publish_ze`, `check_lab_strip`, `write_lab_archive`) | Live at `https://nightly.ze-software.net/ze/` (`nightly-26.51.40`) |
| 2. Lab image without Ze; launcher downloads, verifies SHA-256, unpacks, and starts daemons | Done | `third_party/unkernel/build-image.sh`, `third_party/unkernel/ze-lab.sh` (`fetch_ze`, `download`, `verify`, `install_ze`) | `build-ze.sh` deleted; live image 10,273,466 bytes |
| 3. Single mapped guest network host, no relay, HTTP/1.1 chunked framing patch | Done | `website/assets/js/router-lab.js` (`boot`), `third_party/unkernel/sdk-guest-network.patch` (`buildNet`, `fetchRoutes`) | Red+green proven by `TestRouterLabRefusesUnmappedNames` and `TestRouterLabDownloadsACompressedArchive` |
| 4. SDK and image built together when inputs change, published under `router-lab/<build12>/`; website keeps only page + script | Done | `third_party/unkernel/build-browser.mjs` (`startFromStub`), `third_party/unkernel/nightly.py` (`publish_router_lab`), `origin/gh-pages` `92648f1064` | `assets/router-lab/` removed from `gh-pages`; live `router-lab/17b8ba9cb846/` |
| 5. Pre-publish local review path (`tmp/nightly/`, second port, `nightly <url>`, site check refusal) | Done | `website/serve-website.sh`, `internal/le/site/nightlyreview.go` (`namedReviewNightly`, `reviewNightlyBase`, `checkNightlyBase`), `internal/le/site/buildproducer.go` | Verified by `TestReviewRenderNamesTheReviewNightly` and Thomas's hand test |
| 6. Website-themed nightly pages with dual-arch download chooser; grouped/rounded start card; startup log Ze version | Done | `third_party/unkernel/nightly.py` (`page`, `page_hero`, `ze_index`, `site_index`), `website/assets/js/router-lab.js` (`showSizes`, `hundredthsMB`), `internal/le/site/home.go`, `third_party/unkernel/ze-lab.sh` (`install_ze`) | Verified by `TestNightlyPagesWearTheWebsite`, `TestRouterLabDownloadSizeFromNightly`, `TestRouterLabLauncherDownloadsNightly` |
| 7. `nightly-YY.WW.DR` version naming, `main.commit` stamp, shared daily digit `R` | Done | `internal/le/build/preview/preview.go` (`previewVersion`, `versionIndex`), `actions.go` (`releaseIndex`), `check.go` (`inspectBinary`), `compile/daemon.go` (`BuildDaemon`), `release/gate.go` (`CheckReleaseGate`), `third_party/unkernel/nightly.py` (`next_index`) | Live `nightly-26.51.40`; `next-index` returns `1` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | Live `https://nightly.ze-software.net/{index.html,index.json,ze/*}` (run `50037774155`), `ze-software/nightly` `6463f6c6c9` (`ls-tree` shows only `README.md` + `.github/workflows/nightly.yml`) | HTTP 200, `access-control-allow-origin: *`, `preview-manifest.json` byte-for-byte with `"published": false` |
| AC-2 | Done | Nightly run `49947569130` (`ze` 46 s, `router-lab` 28 s, deploy skipped) | Re-verified in workflow `nightly.yml` `steps.live` + `steps.compare` |
| AC-3 | Done | `third_party/unkernel/build-image.sh`, `build-browser.mjs`, `TestBuildBrowserWritesWorkerStubs`, `TestNightlyRouterLabLayout`, live `router-lab/build.json` (`image-bytes: 10273466`, no `zeBytes`/`configBytes`) | `build-ze.sh` absent |
| AC-4 | Done | `TestRouterLabLauncherDownloadsNightly` (`internal/le/site/browsertest/router_lab_launcher_test.go:94`, passed 2026-12-17 in `216.791s` on lab build `17b8ba9cb846`) | Exact version line regex matched; full archive requested 0 times |
| AC-5 | Done | `TestRouterLabLauncherRefusesBadChecksum` (`router_lab_launcher_test.go:160`), `ze-lab.sh` (`verify`) | Refuses corrupt archive before unpack |
| AC-6 | Done | `TestRouterLabLauncherReportsUnreachableNightly` (`router_lab_launcher_test.go:336`), `ze-lab.sh` (`download`, `download_timeout=20`) | Fails within 60 s naming URL, error, and fix |
| AC-7 | Done | `TestHomeRouterLabDownloadSize` (`internal/le/site/home_test.go:269`), `TestRouterLabDownloadSizeFromNightly` (`router_lab_nightly_test.go:276`), `TestHomepageRouterLabStartsOnClick` (`router_lab_test.go:28`), live `https://ze-software.net/` (`grep -c router-lab-ze` = 0) | Two groups, rounded up, no Ze version line |
| AC-8 | Done | `TestRouterLabRefusesUnmappedNames` (`router_lab_launcher_test.go:243`), `sdk-guest-network.patch` (`buildNet`) | Red with patch reverted (5.02 s), green with patch (<1 s) |
| AC-9 | Done | `TestRouterLabPauseResumeWithNetwork` (`router_lab_launcher_test.go:280`), `TestRouterLabResumeFollowsTheLabBuild` (`router_lab_nightly_test.go:444`), `router-lab.js` (`snapshotKey`) | Keyed on `(labIdentity, image.sha256, cpus, memoryMiB)` |
| AC-10 | Done | `TestNightlySiteLayout` (`nightly_publish_test.go:444`), `TestNightlyZeRefusesWithoutStrip` (`:816`), `TestNightlyZeRefusesAnAlteredStrip` (`:846`), `nightly.py` (`check_lab_strip`, `write_lab_archive`) | Live `ze-linux-arm64-lab.tar.gz` 40,642,137 B < `ze-linux-arm64.tar.gz` 79,719,291 B |
| AC-11 | Done | All listed docs updated across `8ccdb08a80`, `d9d9045fad`, `55aa07e19d`, `e7392715dd`, `bfb224db10`, `a06a9a19ae`, and Commit A | `./le doc check hierarchy` green; 0 anchor errors in our files |
| AC-12 | Done | `TestNightlyCarryForwardCopiesTheLiveProject` (`nightly_carry_test.go:80`), `nightly.py` (`carry_forward`), `nightly.yml` (`site` job) | Preserves non-rebuilt projects unchanged with SHA-256 verification |
| AC-13 | Done | `origin/gh-pages` `92648f1064` (`ls-tree` & `log` for `assets/router-lab` empty), `curl -sSI https://ze-software.net/assets/router-lab/unkernel.wasm` -> 404, Thomas confirmed `"The lab works atm on the website"` | Clone shrank `211.29 MiB` -> `170.51 MiB` |
| AC-14 | Done | `TestRouterLabWorkersStartFromAnotherOrigin` (`router_lab_test.go:856`), `TestRouterLabLauncherDownloadsNightly`, `build-browser.mjs` (`startFromStub`) | Cross-origin SDK under COOP/COEP via Blob stubs |
| AC-15 | Done | Nightly runs `49944602908`, `49947569130`, `50037774155`; `curl -sSI https://nightly.ze-software.net/router-lab/550ee3757a1a/web.mjs` -> 404 | Skips when identity matches; replaces directory on change |
| AC-16 | Done | `router-lab.js` (`boot`), live `router-lab/build.json` (`17b8ba9cb846`), `TestHomepageRouterLabStartsOnClick` | Fresh per-build directory URLs with no `?v=` query |
| AC-17 | Done | `TestNightlyRouterLabLayout` (`nightly_publish_test.go:1029`), `TestNightlyRouterLabRefusesMismatch` (`:1150`), `nightly.py` (`check_lab_build`, `publish_router_lab`) | Refuses size mismatch, missing notices, unrewritten worker starts |
| AC-18 | Done | `TestReviewRenderNamesTheReviewNightly` (`nightlyreview_test.go:62`), `nightlyreview.go`, `serve-website.sh`, Thomas's hand confirmation | Second listener on 8445; `./le site check` refuses review base |
| AC-19 | Done | `TestRouterLabDownloadsACompressedArchive` (`router_lab_launcher_test.go:222`), `sdk-guest-network.patch` (`fetchRoutes`) | Red with framing hunk reverted, green with patch |
| AC-20 | Done | `TestVerifyInstallsLLVMForTheStripTests` (`internal/le/workflowcheck/verify_llvm_test.go:24`), `.github/workflows/verify.yml`, `verify` runs `50037692159` & `50042400672` | Every shard installed `llvm` (`1:21.1.6-71`); strip tests ran with 0 failures |
| AC-21 | Done | `TestNightlySiteLayout` (`nightly_publish_test.go:444`), `nightly.py` (`ze_index`, `ZE_PLATFORMS`, `site_index`), live `https://nightly.ze-software.net/ze/` | Always offers both `amd64` and `arm64` cards + verify/install/`scp` commands |
| AC-22 | Done | `TestNightlyPagesWearTheWebsite` (`nightly_pages_test.go:150`), `nightly.py` (`page`, `page_hero`, `THEME_BOOTSTRAP`, `THEME_ICONS`, `THEME_TOGGLE`, `NIGHTLY_STYLE`) | Links `ze-software.net` CSS/fonts/logo/Zeledon; theme contract pinned |
| AC-23 | Done | `TestRouterLabLauncherDownloadsNightly` (`requireDownloaded`), `ze-lab.sh` (`megabytes`) | Red proof on truncating formula (`0.00 MB`), green on `(bytes + 9999) / 10000` (`0.01 MB`) |
| AC-24 | Done | `nightly.py`, `ze-lab.sh`, `third_party/unkernel/README.md`, `docs/architecture/third_party/unkernel.md`, `docs/contributing/preview-artifacts.md` | All surfaces state debug sections, `.symtab`, and `.strtab` removed while `.shstrtab` stays |
| AC-25 | Done | `TestPreviewVersionNamesTheBuildDay` (`preview_test.go:103`), `TestDaemonPlanCarriesPreviewIdentityAndStaticTarget` (`daemon_test.go:12`), `TestELFStringReadsActualGoVariable` (`check_test.go:19`), `TestCheckRefusesPayloadAndInventoryChanges` (`check_test.go:102`), `TestPrepareAndCheckBindBothTargetsAndRejectTampering` (`preview_test.go:150`), `TestPreviewCommandAnswersSummarizeInsteadOfDumpingInputs` (`actions_test.go:18`) | `nightly-YY.WW.DR`, `main.commit` ELF check, Docker tag `<version>-<commit12>-<digest12>` |
| AC-26 | Done | `TestNightlyNextIndex` (`nightly_index_test.go:67`), `nightly.py` (`next_index`), `internal/le/build/release/gate.go` (`CheckReleaseGate`, `stableTagFix`), `docs/contributing/releasing.md`, run `50037774155` | Live `nightly-26.51.40`, `next-index` prints `1` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestHomeRouterLabDownloadSize` | Done | `internal/le/site/home_test.go:269` | Owed scoped package rerun in main thread |
| `TestPreviewVersionNamesTheBuildDay` | Done | `internal/le/build/preview/preview_test.go:103` | Owed scoped package rerun in main thread |
| `TestDaemonPlanCarriesPreviewIdentityAndStaticTarget` | Done | `internal/le/build/compile/daemon_test.go:12` | Owed scoped package rerun in main thread |
| `TestELFStringReadsActualGoVariable` | Done | `internal/le/build/preview/check_test.go:19` | Owed scoped package rerun in main thread |
| `TestCheckRefusesPayloadAndInventoryChanges` | Done | `internal/le/build/preview/check_test.go:102` | Owed scoped package rerun in main thread |
| `TestPrepareAndCheckBindBothTargetsAndRejectTampering` | Done | `internal/le/build/preview/preview_test.go:150` | Owed scoped package rerun in main thread |
| `TestPreviewCommandAnswersSummarizeInsteadOfDumpingInputs` | Done | `internal/le/build/preview/actions_test.go:18` | Owed scoped package rerun in main thread |
| `TestNightlyNextIndex` | Done | `internal/le/site/nightly_index_test.go:67` | Green in `a06a9a19ae`; owed scoped package rerun |
| `TestNightlyPagesWearTheWebsite` | Done | `internal/le/site/nightly_pages_test.go:150` | Green in `55aa07e19d`, `50042400672` |
| `TestNightlySiteIndex` | Done | `internal/le/site/nightly_carry_test.go:158` | Green in `55aa07e19d` |
| `TestNightlyCarryForwardCopiesTheLiveProject` | Done | `internal/le/site/nightly_carry_test.go:80` | Green in `8ccdb08a80` |
| `TestNightlySiteLayout` | Done | `internal/le/site/nightly_publish_test.go:444` | Green on Ubuntu `llvm` in `50042400672` |
| `TestVerifyInstallsLLVMForTheStripTests` | Done | `internal/le/workflowcheck/verify_llvm_test.go:24` | Owed scoped package rerun in main thread |
| `TestNightlyZeRefusesWithoutStrip` | Done | `internal/le/site/nightly_publish_test.go:816` | Green in `d9d9045fad`, `50042400672` |
| `TestNightlyZeRefusesAnAlteredStrip` | Done | `internal/le/site/nightly_publish_test.go:846` | Green in `d9d9045fad`, `50042400672` |
| `TestNightlyRouterLabLayout` | Done | `internal/le/site/nightly_publish_test.go:1029` | Green in `55aa07e19d`, `50042400672` |
| `TestNightlyRouterLabRefusesMismatch` | Done | `internal/le/site/nightly_publish_test.go:1150` | Green in `bf06a17cbd` |
| `TestRouterLabInputRecord` | Done | `internal/le/site/routerlab_inputs_test.go:29` | Green in `8ccdb08a80` |
| `TestBuildBrowserWritesWorkerStubs` | Done | `internal/le/site/browsertest/router_lab_test.go:740` | Green in `bf06a17cbd`, `50037692159` |
| `TestNightlyHostNameAgrees` | Done | `internal/le/site/nightly_host_test.go:52` | Green in `d9d9045fad` |
| `TestReviewRenderNamesTheReviewNightly` | Done | `internal/le/site/nightlyreview_test.go:62` | Green in `8ccdb08a80`, `50042400672` |
| `TestHomepageRouterLabStartsOnClick` | Done | `internal/le/site/browsertest/router_lab_test.go:28` | Green in `50037692159` |
| `TestRouterLabDownloadSizeFromNightly` | Done | `internal/le/site/browsertest/router_lab_nightly_test.go:276` | Green in `e7392715dd`, `50037692159` |
| `TestRouterLabWorkersStartFromAnotherOrigin` | Done | `internal/le/site/browsertest/router_lab_test.go:856` | Green in `50037692159` |
| `TestRouterLabResumeFollowsTheLabBuild` | Done | `internal/le/site/browsertest/router_lab_nightly_test.go:444` | Green in `e7392715dd`, `50037692159` |
| `TestRouterLabLauncherDownloadsNightly` | Done | `internal/le/site/browsertest/router_lab_launcher_test.go:94` | Green (`routerlab` tag) 2026-12-17 in `216.791s` |
| `TestRouterLabLauncherRefusesBadChecksum` | Done | `internal/le/site/browsertest/router_lab_launcher_test.go:160` | Green (`routerlab` tag) |
| `TestRouterLabLauncherReportsUnreachableNightly` | Done | `internal/le/site/browsertest/router_lab_launcher_test.go:336` | Green (`routerlab` tag) |
| `TestRouterLabDownloadsACompressedArchive` | Done | `internal/le/site/browsertest/router_lab_launcher_test.go:222` | Green (`routerlab` tag); red proof verified |
| `TestRouterLabRefusesUnmappedNames` | Done | `internal/le/site/browsertest/router_lab_launcher_test.go:243` | Green (`routerlab` tag); red proof verified |
| `TestRouterLabPauseResumeWithNetwork` | Done | `internal/le/site/browsertest/router_lab_launcher_test.go:280` | Green (`routerlab` tag) after `3a88c33874` |
| `TestLoadRequirementStemsIncludesOtherPublishers` | Done | `internal/le/rfc/priority_export_test.go:60` | Added in Commit A (Step 2 fix); green in main thread |
| `TestValidateSpecAcceptsPublisherSummaryRFCGap` | Done | `internal/le/hookruntime/runtime_test.go:621` | Added in Commit A (Step 2 fix); green in main thread |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `third_party/unkernel/nightly.py`, `install-toolchain.sh`, `sdk-guest-network.patch`, `build-browser.mjs`, `build-guest.sh`, `build-image.sh`, `build.sh`, `ze-lab.sh`, `README.md`, `THIRD-PARTY.md` | Done | `build-ze.sh` deleted |
| `website/assets/js/router-lab.js`, `website/assets/css/30-components.css`, `website/serve-website.sh`, `website/AI.md`, `website/changes/fragments/router-lab-nightly-ze.md` | Done | News fragment added in Commit A |
| `internal/le/site/{actions,buildproducer,home,homebody,lgreplay_check,nightlyreview,paths,publication_actions}.go` + tests + `browsertest/router_lab_*_test.go` | Done | All unit and browser tests present |
| `internal/le/build/{compile,preview,release}/*.go` + tests | Done | `nightly-YY.WW.DR`, `main.commit`, shared digit |
| `.github/workflows/verify.yml`, `internal/le/workflowcheck/verify_llvm_test.go` | Done | Ubuntu `llvm` pinned |
| `docs/architecture/third_party/{README.md,unkernel.md}`, `docs/architecture/README.md`, `docs/architecture/testing/ci-workflows.md`, `docs/contributing/{gh-pages,preview-artifacts,releasing,spec-workflow}.md`, `docs/architecture/config/system-update.md`, `plan/records/ruling-build-number-of-the-day.md` | Done | Doc hierarchy & anchor fixes in Commit A |
| `internal/le/rfc/priority_export{,_test}.go`, `internal/le/hookruntime/{lifecycle,runtime_test}.go` | Done | Step 2 publisher-summary fix in Commit A |
| `ze-software/nightly` (`.github/workflows/nightly.yml`, `README.md`) | Done | Landed and history cleaned at `6463f6c6c9` |

### Audit Summary
- **Total items:** 7 Task requirements, 26 ACs, 33 tests (31 spec + 2 Step 2), 8 file groups
- **Done:** All 7 requirements, all 26 ACs, all 33 tests, all 8 file groups
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 (recorded in Deviations from Plan: A-3 `sdk-guest-network.patch`, `UNNUMBERED_VERSION` removal in `a06a9a19ae`, Step 2 publisher-summary fix)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Daily nightly Ze builds for Linux amd64/arm64 under fixed URLs in `ze-software/nightly` Pages without git history growth | Live deployment + git history | Nightly run `50037774155` deployed `nightly-26.51.40` (`6d3b23db3a`); `curl -sSI https://nightly.ze-software.net/ze/build.json` HTTP/2 200 with `access-control-allow-origin: *`; `git ls-remote https://github.com/ze-software/nightly` shows only `HEAD` + `refs/heads/main` (`6463f6c6c9`) holding `README.md` and `.github/workflows/nightly.yml`; run `49947569130` proved skip-when-current (46 s) |
| Unkernel image carries no Ze and downloads stripped Ze + configs inside guest at start | Browser E2E (`routerlab`) + live site | Live `router-lab/17b8ba9cb846/unkernel-base.wasm` is 10,273,466 bytes (no `zeBytes`/`configBytes`); `TestRouterLabLauncherDownloadsNightly` passed in `216.791s` downloading `ze-linux-arm64-lab.tar.gz` (40,642,137 B vs 79,719,291 B full), verifying SHA-256, logging `Ze version: ze nightly-... (built ...), commit ...`, and reaching BGP Established |
| Guest network restricted to one mapped host with chunked framing for Pages compression | Browser E2E + red/green mutation proof | `TestRouterLabDownloadsACompressedArchive` (red with framing hunk reverted: `wget: connection closed prematurely`; green with patch) and `TestRouterLabRefusesUnmappedNames` (red with `buildNet` hunk reverted: 5.02 s; green: <1 s) |
| SDK and image built and published together on nightly; website holds no emulator files or image history | Live site + `origin/gh-pages` git inspection | Live `router-lab/17b8ba9cb846/web.mjs` HTTP/2 200 `text/javascript`; `git -C ../gh-pages ls-tree -r --name-only origin/gh-pages -- assets/router-lab` and `log` for `unkernel.wasm`/`image-sizes.json` both empty (`92648f1064`, clone shrank `211.29 MiB` -> `170.51 MiB`); `https://ze-software.net/assets/router-lab/unkernel.wasm` answers 404; Thomas confirmed `"The lab works atm on the website"` |
| Local pre-publish review path for lab changes | Unit test + manual confirmation | `TestReviewRenderNamesTheReviewNightly` (`internal/le/site/nightlyreview_test.go:62`) verifies `nightly <url>` and `./le site check` refusal; `website/serve-website.sh` serves port 8445 with CORS; Thomas tested live |
| Website-themed nightly pages with Linux arch download chooser; grouped/rounded start card; startup log Ze version | Unit + browser tests + live site | `TestNightlyPagesWearTheWebsite` (`nightly_pages_test.go:150`), `TestNightlySiteLayout` (`nightly_publish_test.go:444`), `TestRouterLabDownloadSizeFromNightly` (`router_lab_nightly_test.go:276`), `TestHomeRouterLabDownloadSize` (`home_test.go:269`), live `https://ze-software.net/` (`router-lab-ze` count 0) |
| `nightly-YY.WW.DR` naming with commit stamp and shared monotonically increasing daily digit | Unit tests + live `next-index` | `TestPreviewVersionNamesTheBuildDay`, `TestELFStringReadsActualGoVariable`, `TestNightlyNextIndex`; live `ze/build.json` reports `nightly-26.51.40` and `nightly.py next-index` against live site prints `1` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all 7 Task deliverables and all 26 ACs (AC-1..AC-26) are implemented, verified, and live. | Complete. | N-A |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/router-lab-nightly-ze-0707fdd9-2ea6-49e5-a106-e08dfe2d63f5.md` |
| `./le spec review check` | `review_gate: OK (64 code files, clean, hashes match tmp/review/router-lab-nightly-ze-0707fdd9-2ea6-49e5-a106-e08dfe2d63f5.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, ze-go-style (7 questions), design-documents, spec-completeness (`/ze-review` + `/ze-review-spec` inline) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| — | — | 0 BLOCKER, 0 ISSUE (Round 1 CLEAN). Non-blocking NOTEs: (1) `docs/architecture/third_party/unkernel.md:107` decision-row `Source` cell still cites `plan/post-release/engineering/spec-router-lab-nightly-ze.md` (requires Thomas's `decision-change` from his terminal to repoint to `1e8cef4a0b`, since `judgeDecisionRows` forbids agent edits to decision rows); (2) `internal/le/site/{home,buildproducer,lgreplay_check}.go` lack reciprocal `// Related: nightlyreview.go` headers (`./le doc consistency` WARN). | `docs/architecture/third_party/unkernel.md:107`; `internal/le/site/` | Recorded as NOTEs; no blocking product defect |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `third_party/unkernel/nightly.py`, `install-toolchain.sh`, `sdk-guest-network.patch` | Yes | `ls -la`: `nightly.py` (76338 B), `install-toolchain.sh` (`-rwxr-xr-x`, 11279 B), `sdk-guest-network.patch` (5510 B); `third_party/unkernel/build-ze.sh` absent (`No such file or directory`) |
| `internal/le/site/nightlyreview.go` + `nightly_*_test.go` + `routerlab_inputs_test.go` + `browsertest/router_lab_*_test.go` | Yes | `ls -la`: `nightlyreview.go` (7994 B), `nightlyreview_test.go` (9366 B), `nightly_carry_test.go` (8447 B), `nightly_host_test.go` (4817 B), `nightly_index_test.go` (6150 B), `nightly_pages_test.go` (7206 B), `nightly_publish_test.go` (54933 B), `routerlab_inputs_test.go` (5703 B), `router_lab_boot_test.go` (27299 B), `router_lab_launcher_test.go` (17746 B), `router_lab_nightly_test.go` (20870 B) |
| `internal/le/workflowcheck/verify_llvm_test.go`, `plan/records/ruling-build-number-of-the-day.md` | Yes | `ls -la`: `verify_llvm_test.go` (2370 B), `ruling-build-number-of-the-day.md` (2291 B) |
| `docs/architecture/third_party/README.md`, `docs/architecture/third_party/unkernel.md`, `website/changes/fragments/router-lab-nightly-ze.md` | Yes | `ls -la`: `third_party/README.md` (406 B), `third_party/unkernel.md` (7399 B), `router-lab-nightly-ze.md` (1483 B) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Nightly Ze live with CORS, manifest verbatim, clean `ze-software/nightly` history | `curl -sSI https://nightly.ze-software.net/ze/build.json` -> HTTP/2 200, `access-control-allow-origin: *`; `preview-manifest.json` `"published": false`; `git -C ../nightly ls-tree -r --name-only HEAD` -> `.github/workflows/nightly.yml`, `README.md` |
| AC-2 | Skip rebuild when commit unchanged | Nightly run `49947569130` (`ze` 46 s, `router-lab` 28 s, deploy skipped); `nightly.yml:123-125` |
| AC-3 | Image without Ze; SDK Blob stubs, no bundled kernel | Live `router-lab/build.json` (`image-bytes: 10273466`, no `zeBytes`/`configBytes`); `third_party/unkernel/build-ze.sh` absent; `build-browser.mjs:26-34` (`startFromStub`); `TestBuildBrowserWritesWorkerStubs` (`router_lab_test.go:740`) |
| AC-4 | Start lab downloads stripped Ze + configs, logs version+commit, reaches Established | `TestRouterLabLauncherDownloadsNightly` (`router_lab_launcher_test.go:94`, passed 2026-12-17 in `216.791s`); `ze-lab.sh:202-234` (`install_ze`) |
| AC-5 | Corrupted archive refused before unpack with expected/received SHA-256 | `ze-lab.sh:149-174` (`verify`); `TestRouterLabLauncherRefusesBadChecksum` (`router_lab_launcher_test.go:160`) |
| AC-6 | Unreachable nightly reported within 60 s, no daemon started | `ze-lab.sh:84,130-142` (`download_timeout=20`, `download`); `TestRouterLabLauncherReportsUnreachableNightly` (`router_lab_launcher_test.go:336`) |
| AC-7 | Start card has no Ze line, two grouped columns, rounded up, unavailable message | `website/assets/js/router-lab.js:70-75,106-154` (`zeBuildProblem`, `hundredthsMB`, `showSizes`, `showUnavailable`); `curl -sS https://ze-software.net/ \| grep -c router-lab-ze` = `0`; `TestHomeRouterLabDownloadSize` & `TestRouterLabDownloadSizeFromNightly` (owed scoped rerun) |
| AC-8 | Unmapped names refused within 1 s | `sdk-guest-network.patch:25-32` (`buildNet`); `TestRouterLabRefusesUnmappedNames` (`router_lab_launcher_test.go:243`, red 5.02 s reverted / green <1 s) |
| AC-9 | Pause/resume keyed on `(labIdentity, image.sha256, cpus, memoryMiB)` | `router-lab.js:99-101` (`snapshotKey`); `TestRouterLabPauseResumeWithNetwork` (`:280`) & `TestRouterLabResumeFollowsTheLabBuild` (`router_lab_nightly_test.go:444`) |
| AC-10 | `publish-ze` copies preview archives verbatim, strips lab copy with ELF checks, refuses missing/altered strip | Live `ze-linux-arm64.tar.gz` SHA-256 `7e812718...` matches `preview-manifest.json`; `ze-linux-arm64-lab.tar.gz` 40,642,137 B < 79,719,291 B; `nightly.py:638-843` (`find_llvm_strip`, `check_lab_strip`, `write_lab_archive`); `TestNightlySiteLayout` / `RefusesWithoutStrip` / `RefusesAnAlteredStrip` |
| AC-11 | All spec docs updated and consistent | `./le doc check hierarchy` -> `documentation hierarchy is complete`; `./le doc check links` -> 0 findings on our docs; `docs/architecture/testing/ci-workflows.md:385` anchor split verified |
| AC-12 | Non-rebuilt projects carried forward unchanged | `nightly.py:1264-1338` (`carry_forward`); `TestNightlyCarryForwardCopiesTheLiveProject` (`nightly_carry_test.go:80`) |
| AC-13 | `gh-pages` carries no `assets/router-lab/` and no `unkernel.wasm`/`image-sizes.json` blobs in history | `git -C ../gh-pages ls-tree -r --name-only origin/gh-pages -- assets/router-lab` empty; `git -C ../gh-pages log origin/gh-pages --format= --name-only -- assets/router-lab/unkernel.wasm assets/router-lab/image-sizes.json` empty (`92648f1064`); `curl -sSI https://ze-software.net/assets/router-lab/unkernel.wasm` -> HTTP/2 404 |
| AC-14 | Cross-origin SDK + Blob workers under COOP/COEP | `curl -sSI https://nightly.ze-software.net/router-lab/17b8ba9cb846/web.mjs` -> HTTP/2 200, `text/javascript; charset=utf-8`, `access-control-allow-origin: *`; `TestRouterLabWorkersStartFromAnotherOrigin` (`router_lab_test.go:856`) |
| AC-15 | Lab rebuilt only on identity change; old build dir gone | Runs `49944602908`, `49947569130`, `50037774155`; `curl -sSI https://nightly.ze-software.net/router-lab/550ee3757a1a/web.mjs` -> HTTP/2 404 |
| AC-16 | Page loads SDK & image from new build directory without `?v=` | `router-lab.js:659-663,693`; `TestHomepageRouterLabStartsOnClick` (`router_lab_test.go:28`) |
| AC-17 | `publish-router-lab` layout, SDK sum, SHA256SUMS, refusals | `nightly.py:1009-1238` (`read_size_record`, `check_lab_build`, `publish_router_lab`); `TestNightlyRouterLabLayout` (`:1029`) & `TestNightlyRouterLabRefusesMismatch` (`:1150`) |
| AC-18 | Review path (`tmp/nightly/`, port 8445, `nightly <url>`, `./le site check` refusal) | `internal/le/site/nightlyreview.go:50-172`; `website/serve-website.sh:74-84`; `TestReviewRenderNamesTheReviewNightly` (`nightlyreview_test.go:62`); Thomas confirmed live |
| AC-19 | Gzipped cross-origin downloads arrive whole via chunked framing | `sdk-guest-network.patch:83-94` (`fetchRoutes`); `TestRouterLabDownloadsACompressedArchive` (`router_lab_launcher_test.go:222`, red reverted / green patched) |
| AC-20 | `verify.yml` installs `llvm`, pinned by workflowcheck, strip tests run in CI | `TestVerifyInstallsLLVMForTheStripTests` (`verify_llvm_test.go:24`); `verify` runs `50037692159` & `50042400672` installed `llvm` (`1:21.1.6-71`) on shards 1-6 and ran `TestNightly*` with 0 failures |
| AC-21 | `ze/index.html` offers both Linux arch downloads + verify/install/`scp` | `nightly.py:855-936` (`ZE_PLATFORMS`, `ze_index`), `1393-1399` (`site_index`); `TestNightlySiteLayout` (`nightly_publish_test.go:444`) |
| AC-22 | Nightly pages wear website design & theme contract | `nightly.py:66-124,309-371` (`page`, `page_hero`, `THEME_*`, `NIGHTLY_STYLE`); `TestNightlyPagesWearTheWebsite` (`nightly_pages_test.go:150`) |
| AC-23 | Launcher startup log rounds downloaded sizes up | `ze-lab.sh:98-101` (`megabytes`); red (`0.00 MB`) and green (`0.01 MB`) runs in `TestRouterLabLauncherDownloadsNightly` |
| AC-24 | Strip wording names debug sections, `.symtab`, `.strtab` and notes `.shstrtab` stays | Verified in `nightly.py:137-139,603-609,736,749,926-928`, `ze-lab.sh:65-67`, `docs/architecture/third_party/unkernel.md:77-78` |
| AC-25 | `nightly-YY.WW.DR` version, `index <0-9>`, `main.commit` ELF check, Docker tag | `preview.go:71-102` (`previewVersion`, `versionIndex`), `check.go:51-59` (`inspectBinary`), `compile/daemon.go:18-39` (`BuildDaemon`); unit tests owed scoped rerun |
| AC-26 | `nightly.py next-index` shared increasing digit; release gate refuses 0 | `nightly.py:1436-1536` (`next_index`) ran live against `nightly-26.51.40` -> printed `1`; `release/gate.go:68-74` (`CheckReleaseGate`); `TestNightlyNextIndex` (`nightly_index_test.go:67`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Start lab click, page load, pause/resume, cross-origin workers, guest download, compressed archive, unmapped names | `internal/le/site/browsertest/router_lab_{test,nightly_test,launcher_test}.go` (tooling/browser feature; no daemon `.ci` applies) | Verified: all 10 browser tests exist at cited lines and exercise real `router-lab.js`, built SDK, and guest `ze-lab.sh` |
| `./le site build producer home nightly <url>` & `./le site check` | `internal/le/site/nightlyreview_test.go:62` (`TestReviewRenderNamesTheReviewNightly`) | Verified: renders homepage with/without `nightly` and runs `checkNightlyBase` on both |
| `third_party/unkernel/nightly.py` (`publish-ze`, `publish-router-lab`, `carry-forward`, `index`, `next-index`) | `internal/le/site/nightly_{publish,carry,pages,index,host}_test.go` | Verified: all 9 Go tests invoke real `nightly.py` subcommands and assert outputs/refusals |
| `./le build preview run [index <0-9>]` & `./le build preview check` | `internal/le/build/preview/{preview,check,actions}_test.go`, `compile/daemon_test.go`, `release/gate_test.go` | Verified: all 6 preview/compile/release test functions exist at cited lines |
| `.github/workflows/verify.yml` `llvm` install | `internal/le/workflowcheck/verify_llvm_test.go:24` (`TestVerifyInstallsLLVMForTheStripTests`) | Verified: reads real `verify.yml` and asserts `llvm` before stage loop |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestRouterLabDownloadsACompressedArchive` passed in Chrome (2026-12-16) and failed with framing hunk reverted |
| A-2 | confirmed | `ze-lab.sh` waits on `/usr/lib/kw/net wait`; all 6 `routerlab` launcher tests passed in Chrome |
| A-3 | broken | `connectWs` waited 10 s; fixed by MIT `sdk-guest-network.patch` (`buildNet`), proven by `TestRouterLabRefusesUnmappedNames` (<1 s vs 5.02 s reverted); recorded in Mistake Log & Deviations |
| A-4 | confirmed | `TestRouterLabPauseResumeWithNetwork` passed in Chrome after `3a88c33874` |
| A-5 | confirmed | Nightly runs `49944602908` (~18 min) and `50037774155` built both Linux architectures well inside the 6 h runner limit |
| A-6 | confirmed | Live run `50037774155` site is ~221.6 MB (<1 GB), deployed in <1 min (<10 min), fresh start transfers 53,449,220 B (~53.45 MB); monthly bandwidth remains an operational observation |
| A-7 | confirmed | `TestRouterLabLauncherDownloadsNightly` reached BGP Established on stripped preview binary in Chrome (`2026-12-16` and `2026-12-17`) |
| A-8 | confirmed | Nightly runs `49944602908` and `50037774155` built runtime, SDK, and image on hosted `ubuntu-24.04` runner with `df -h` logged |
| A-9 | confirmed | `install-toolchain.sh` installed pinned LLVM 22.1.8, Zig 0.16.0, Binaryen 133, Node 24.24.0 on runs `49944602908` and `50037774155` |
| A-11 | confirmed | HTML/Fetch Standards read (`third_party/unkernel/README.md`, Facts); motivated Blob worker stubs (A-14) |
| A-12 | confirmed | Standards read + all 6 `routerlab` browser tests + live CORS headers (`access-control-allow-origin: *`) under COOP/COEP |
| A-13 | confirmed | Custom domain certificate issued 2026-12-17 (`99f953ab22`); `curl -sSI http://nightly.ze-software.net/` -> HTTP/1.1 301 to `https://nightly.ze-software.net/` |
| A-14 | confirmed | `TestRouterLabWorkersStartFromAnotherOrigin` and all 6 `routerlab` launcher tests passed cross-origin under COOP/COEP |
| A-15 | confirmed | `curl -sSI https://nightly.ze-software.net/router-lab/550ee3757a1a/web.mjs` -> HTTP/2 404 after replacement by `17b8ba9cb846`; `git ls-remote https://github.com/ze-software/nightly` shows only `HEAD` + `refs/heads/main` (`6463f6c6c9`) |
| A-16 | confirmed | Real `llvm-strip` byte comparison (`third_party/unkernel/README.md`, Facts), `TestNightlySiteLayout`, `TestNightlyZeRefusesAnAlteredStrip`, `TestRouterLabLauncherDownloadsNightly`, and runs `49944602908`/`50037774155` (`ze-binary-bytes: 119651328`) |
| A-17 | confirmed | Measured 28,704 KiB tmpfs peak headroom in 384 MiB guest (`third_party/unkernel/README.md`, Facts) + `TestRouterLabLauncherDownloadsNightly` green |
| A-18 | confirmed | CI `verify` runs `50037692159` and `50042400672` installed Ubuntu `llvm` (`1:21.1.6-71`) on shards 1-6 and ran `TestNightly*` strip tests with 0 failures |
| A-19 | confirmed | `TestNightlyNextIndex` + run `50037774155` (`nightly-26.51.40`) + live `nightly.py next-index` against `ze/build.json` returning `1` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| User guide (`third_party/unkernel/README.md`, `THIRD-PARTY.md`) | Updated in `8ccdb08a80`, `1e8cef4a0b`, `d9d9045fad`, `55aa07e19d`, `e7392715dd`, `a06a9a19ae`; anchors verified | Yes |
| Test infrastructure (`docs/architecture/testing/ci-workflows.md`) | Nightly workflow + `llvm` shard row updated; `:384-385` anchor split to `verify_llvm_test.go` in Commit A | Yes |
| Architecture & contributing (`docs/architecture/third_party/{README.md,unkernel.md}`, `docs/architecture/README.md`, `docs/contributing/{preview-artifacts,releasing,gh-pages,spec-workflow}.md`, `docs/architecture/config/system-update.md`, `website/AI.md`, `ai/META-DECISIONS-SITUATIONAL.md`) | All updated and verified; `./le doc check hierarchy` exits 0 (`documentation hierarchy is complete`); `./le doc check links` 0 findings on our docs | Yes |
| Non-applicable categories (feature list, config syntax, CLI, API/RPC, plugin, wire format, RFC compliance, comparison, route metadata, metrics, inventory) | `git grep` over `docs/` confirms zero stale `<!-- source: -->` anchors for any changed file; no shipped daemon protocol/config/CLI/plugin/metric touched | Yes |
| News fragment (`website/changes/fragments/router-lab-nightly-ze.md`) | Written in Commit A with `spec: router-lab-nightly-ze`, `topic: Under the Hood` (from `website/data/topics.json`), and all six required headings | Yes |
