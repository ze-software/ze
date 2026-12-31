#!/usr/bin/env python3
"""Write the nightly site of ze-software/nightly, one directory at a time.

Every path, file name and key of the nightly site is declared here once. The
layout and the commands are documented in third_party/unkernel/README.md,
"Publish the nightly site". Run with Python 3 and its standard library, and
Git; publish-ze also runs LLVM's llvm-strip, found in the --bindir of the
llvm-config that LLVM_CONFIG names, or of the llvm-config on PATH:

  python3 third_party/unkernel/nightly.py publish-ze PREVIEW_BUNDLE SITE
  python3 third_party/unkernel/nightly.py publish-router-lab LAB_BUILD SITE
  python3 third_party/unkernel/nightly.py carry-forward PROJECT SITE [BASE_URL]
  python3 third_party/unkernel/nightly.py index SITE
  python3 third_party/unkernel/nightly.py next-index LIVE_BUILD_JSON ZE_CHECKOUT [YYYY-MM-DD]

Each publication writes its project directory under a hidden name in SITE and
renames it into place once every file is written, so a failed run leaves no
project directory behind.

Every index.html it writes wears the Ze website's design by linking the
website's own stylesheet, fonts, logo and mascot (WEBSITE_URL); it copies none
of them into the site.
"""

import collections
import contextlib
import copy
import datetime
import gzip
import hashlib
import html
import http.client
import io
import json
import os
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

SOURCE_DIR = os.path.dirname(os.path.abspath(__file__))
REPOSITORY = os.path.dirname(os.path.dirname(SOURCE_DIR))
REPOSITORY_URL = "https://github.com/ze-software/ze"
SCRIPT = "third_party/unkernel/nightly.py"

# The nightly site's address, which carry-forward reads by default. It copies
# the base the homepage renders from its Go declaration; keep the two equal.
DEFAULT_BASE_URL = "https://nightly.ze-software.net/"

# The nightly pages wear the Ze website's design: they link the website's own
# stylesheet (its tokens hold both themes), fonts, logo and mascot where the
# website publishes them, never a copy, so a change to the website's design
# reaches these pages with no edit here. The addresses copy siteBase and
# fontStylesheet (internal/le/site/shell.go), the header brand (nav.go) and
# the mascot (homebody.go); THEME_BOOTSTRAP copies shell.go's themeBootstrap
# and THEME_ICONS the icons of nav.go's navThemeToggle, so a page keeps the
# website's theme contract: dark unless the reader saved a choice under
# "ze-theme". TestNightlyPagesWearTheWebsite compares every copy with its Go
# or site.js declaration and every class the pages use with the website's
# stylesheet.
WEBSITE_URL = "https://ze-software.net/"
WEBSITE_STYLESHEET = WEBSITE_URL + "assets/site.css"
WEBSITE_FONTS = WEBSITE_URL + "assets/vendor/fonts/fonts.css"
WEBSITE_LOGO = WEBSITE_URL + "assets/ze.svg"
WEBSITE_MASCOT = WEBSITE_URL + "assets/zeledon.svg"
THEME_BOOTSTRAP = (
    '<script id="theme-bootstrap">(function(){var t="dark";try{var s=localStorage.getItem("ze-theme");'
    't=s==="dark"||s==="light"?s:t}catch(e){}document.documentElement.setAttribute("data-theme",t)})();</script>'
)
THEME_ICONS = (
    '<svg class="theme-icon-moon" viewBox="0 0 24 24" fill="none"><path d="M20.2 15.1A8.5 8.5 0 0 1 8.9 3.8 8.5 8.5 0 1 0 20.2 15.1Z" fill="currentColor"/></svg>',
    '<svg class="theme-icon-sun" viewBox="0 0 24 24" fill="none"><circle cx="12" cy="12" r="4" fill="currentColor"/><path d="M12 2V5M12 19V22M2 12H5M19 12H22M4.9 4.9L7 7M17 17L19.1 19.1M19.1 4.9L17 7M7 17L4.9 19.1" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>',
)
# THEME_TOGGLE copies site.js's applyTheme and initThemeToggle: it marks the
# page as scripted, which the website's stylesheet needs before it shows the
# toggle, labels the button with the theme it switches to, sets the
# theme-color of each theme and saves the reader's choice under "ze-theme".
# TestNightlyPagesWearTheWebsite reads the class, the key, the labels and the
# colors from site.js and refuses a page whose script lacks any of them, or
# whose head's theme-color (page, below) is not site.js's dark theme color.
# Without script the page opens dark and stays readable; only the toggle is
# hidden.
THEME_TOGGLE = (
    "<script>(function(){var root=document.documentElement;root.classList.add(\"js\");"
    "var buttons=Array.prototype.slice.call(document.querySelectorAll(\"[data-theme-toggle]\"));"
    "function apply(theme,persist){root.setAttribute(\"data-theme\",theme);var dark=theme===\"dark\";"
    "var label=dark?\"Use light theme\":\"Use dark theme\";buttons.forEach(function(button){"
    "button.setAttribute(\"aria-pressed\",dark?\"true\":\"false\");button.setAttribute(\"aria-label\",label);"
    "button.setAttribute(\"title\",label)});var color=document.querySelector('meta[name=\"theme-color\"]');"
    "if(color)color.setAttribute(\"content\",dark?\"#070d17\":\"#f5f8fd\");"
    "if(persist){try{localStorage.setItem(\"ze-theme\",theme)}catch(e){}}}"
    "apply(root.getAttribute(\"data-theme\")===\"light\"?\"light\":\"dark\",false);"
    "buttons.forEach(function(button){button.addEventListener(\"click\",function(){"
    "apply(root.getAttribute(\"data-theme\")===\"dark\"?\"light\":\"dark\",true)});"
    "button.setAttribute(\"data-theme-toggle-ready\",\"true\")})})();</script>"
)
# What the nightly pages add to the website's stylesheet: their own layout,
# drawn only from the website's tokens, so both themes follow it.
NIGHTLY_STYLE = """
.nightly-hero { display: flex; align-items: center; gap: clamp(1rem, 3vw, 2rem); }
.nightly-hero > div { min-width: 0; }
.nightly-hero h1 { overflow-wrap: anywhere; }
.nightly-hero p { margin: 0.6rem 0 0; color: var(--muted); }
.nightly-mascot { flex: 0 0 auto; width: clamp(4rem, 10vw, 6.5rem); height: auto; filter: drop-shadow(0 0.4rem 0.6rem var(--shadow)); }
.nightly-crumbs { font-size: var(--type-small); }
.nightly-page a.button { text-decoration: none; }
.nightly-page code { overflow-wrap: anywhere; }
.nightly-page > .nightly-downloads { max-width: none !important; }
.nightly-page > .nightly-table { max-width: none !important; }
.nightly-downloads { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr)); gap: var(--space-4); margin: 1.2rem 0 2rem; }
.nightly-download { padding: 1.2rem 1.3rem; border: 1px solid var(--line); border-radius: var(--radius-lg); background: var(--card-surface); box-shadow: var(--shadow-lifted); }
.nightly-download h3 { margin: 0 0 0.3rem; }
.nightly-download p { margin: 0; color: var(--muted); }
.nightly-download .button { max-width: 100%; margin: 0.9rem 0 0.7rem; white-space: normal; text-align: center; }
.nightly-facts { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 0.25rem 1rem; margin: 0.6rem 0 1.2rem; }
.nightly-facts dt { font-weight: 700; }
.nightly-facts dd { margin: 0; overflow-wrap: anywhere; }
.nightly-download .nightly-facts { margin: 0; font-size: var(--type-small); }
.nightly-table { overflow-x: auto; }
.nightly-page .nightly-table th:first-child { position: static; background: var(--bg-soft); color: var(--text); }
.nightly-page .nightly-table td:first-child { position: static; background: var(--panel); }
.nightly-nowrap { white-space: nowrap; }
.nightly-page code.nightly-hash { display: inline-block; max-width: 100%; padding: 0; background: transparent; word-break: break-all; }
.nightly-note { padding: 0.9rem 1.1rem; border: 1px solid var(--line); border-radius: var(--radius-md); background: var(--brand-surface); }
@media (max-width: 600px) { .nightly-hero { flex-direction: column; align-items: flex-start; } }
"""

# Files every project directory holds.
BUILD_JSON = "build.json"
CHECKSUMS = "SHA256SUMS"
INDEX_HTML = "index.html"
INDEX_JSON = "index.json"

# The preview's downloads under fixed names, in the order shown on each card.
ZE_PROJECT = "ze"
ZE_ARCHIVES = (("amd64", "ze-linux-amd64.tar.gz"), ("arm64", "ze-linux-arm64.tar.gz"))
ZE_DOWNLOADS = {
    arch: {"archive": name, "deb": name.removesuffix(".tar.gz") + ".deb"}
    for arch, name in ZE_ARCHIVES
}
# The router lab's Ze: the arm64 archive with its ze replaced by the preview's
# arm64 binary without VPP, which the lab cannot use, stripped of the debug
# sections, .symtab and .strtab, which no segment maps (it keeps .shstrtab).
# Only the guest launcher downloads it.
ZE_LAB_ARCHIVE = "ze-linux-arm64-lab.tar.gz"
ZE_LAB_ARCH = "arm64"
ZE_MEMBER = "ze"
# The kinds of artifact, and the pin's file name, that the preview producer
# declares for VPP (internal/le/build/preview/vpp.go): the lab's binary, the VPP
# pin, and the source archives of the LGPL libraries in the VPP Ze carries.
ZE_BINARY_KIND = "binary"
ZE_LAB_BINARY_KIND = "lab-binary"
VPP_PIN_KIND = "vpp-pin"
VPP_PIN_FILE = "vpp-bundle.json"
VPP_SOURCE_KIND = "vpp-source"
# The installed paths a preview archive stores its files at. The lab archive
# holds the version's own files at its root, where the launcher of every
# published lab image unpacks ze from, and leaves the host launcher out.
ZE_LAUNCHER_PATH = "usr/local/bin/ze"
ZE_VERSION_FILE = re.compile(r"^usr/local/lib/ze/\d{2}\.\d{2}\.\d{2}/([^/]+)$")
ZE_LAB_CONFIGS = "ze-lab-configs.tar.gz"
# Where publish-ze finds llvm-strip: the --bindir of this llvm-config, the way
# publish-router-lab reads LLVM's version (LAB_TOOLCHAIN).
LLVM_CONFIG_VARIABLE = "LLVM_CONFIG"
LLVM_CONFIG_PROGRAM = "llvm-config"
LLVM_STRIP = "llvm-strip"
TOOLCHAIN_INSTALL = 'eval "$(sudo bash third_party/unkernel/install-toolchain.sh)"'
PREVIEW_MANIFEST = "preview-manifest.json"
PREVIEW_MANIFEST_NOTE = (
    'preview-manifest.json is the preview producer\'s own record of this build, kept '
    'byte for byte, and its "published": false is a flag that producer sets on every '
    "bundle it prepares to say the bundle is not a signed release; neither are these "
    "files, which are published here as an unsigned development build."
)
# The guest launcher unpacks the lab configs at the root of the guest, where
# the image used to carry them: /etc/ze-lab/<router>/ze.conf.
LAB_CONFIG_DIRECTORY = "etc/ze-lab"
LAB_CONFIG_FILE = "ze.conf"
# Which quickstart config each lab router starts from.
LAB_QUICKSTART = {"Ze1": "examples/quickstart/r1.conf", "Ze2": "examples/quickstart/r2.conf"}

# The router lab project: one build directory, named by the lab build
# identity, holding the emulator SDK and the image built with it.
ROUTER_LAB_PROJECT = "router-lab"
BUILD_DIRECTORY_DIGITS = 12
SHORT_COMMIT_DIGITS = 10
IMAGE_BYTES_MAX = 100 * 1024 * 1024

# What a lab build directory holds, as build.sh and build-image.sh write it,
# and the keys of the image's record. These are the names those recipes own;
# they are spelled here once.
LAB_DIST = "dist"
LAB_IMAGE = "unkernel-base.wasm"
LAB_RECORD = "unkernel-base.json"
LAB_RECORD_IDENTITY = "labIdentity"
LAB_RECORD_SHA256 = "sha256"
LAB_RECORD_SIZES = ("imageBytes", "kernelBytes", "filesystemBytes", "baseArchiveBytes")
LAB_RECORD_KEYS = (LAB_RECORD_IDENTITY, LAB_RECORD_SHA256, *LAB_RECORD_SIZES)
LAB_BUILD_COMMAND = "bash third_party/unkernel/build-image.sh"
SDK_ENTRY = "web.mjs"
SDK_DIRECTORIES = ("web", "core")
SDK_WORKER_STARTERS = ("web/worker.mjs", "web/cpu.mjs", "web/wasi.mjs")
# A starter still names its worker as a file beside it: a Worker cannot start
# from a file of another origin, so such an SDK fails on the nightly site.
SDK_WORKER_FILE = re.compile(r"""new\s+URL\(\s*(["'])\./[\w./-]*-entry""")
LAB_NOTICES = (
    "LICENSE",
    "LICENSE-MIT",
    "THIRD-PARTY.md",
    "LICENSE-BusyBox",
    "LICENSE-strace",
    "NOTICE-strace",
    "SOURCE.md",
)
# The toolchain the image build reads, through the variables build-kernel.sh
# and build-guest.sh honour.
LAB_TOOLCHAIN = (
    ("llvm", LLVM_CONFIG_VARIABLE, LLVM_CONFIG_PROGRAM, "--version"),
    ("zig", "ZIG", "zig", "version"),
    ("binaryen", "WASM_OPT", "wasm-opt", "--version"),
    ("node", None, "node", "--version"),
)

# Bounds on what carry-forward reads from the live site.
CARRY_CHECKSUMS_BYTES_MAX = 1024 * 1024
CARRY_FILE_BYTES_MAX = 1024 * 1024 * 1024
CARRY_TIMEOUT_SECONDS = 60
# Match the Pages probes in internal/le/site/publication_deployment.go.
CARRY_RETRY_STATUS = (429, 502, 503, 504)
CARRY_RETRY_SECONDS = (1, 2, 4)
PROJECT_NAME = re.compile(r"^[a-z0-9][a-z0-9-]*$")
CHECKSUM_LINE = re.compile(r"^([0-9a-f]{64})  ([A-Za-z0-9._/-]+)$")
HEX40 = re.compile(r"^[0-9a-f]{40}$")
HEX64 = re.compile(r"^[0-9a-f]{64}$")


class Refusal(Exception):
    """A refusal the operator reads: the problem, why it matters, then the fix."""


def refuse(problem, why, fix):
    raise Refusal(f"{problem}\n{why}\n  {fix}")


def sha256_file(path):
    digest = hashlib.sha256()
    with open(path, "rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def make_directory(path):
    os.makedirs(path, exist_ok=True)
    os.chmod(path, 0o755)


def write_bytes(path, data):
    with open(path, "wb") as stream:
        stream.write(data)
    os.chmod(path, 0o644)


def write_text(path, text):
    write_bytes(path, text.encode("utf-8"))


def write_json(path, value):
    write_text(path, json.dumps(value, indent=2) + "\n")


def copy_file(source, target):
    shutil.copyfile(source, target)
    os.chmod(target, 0o644)


def regular_files(root):
    """Every file under root, as sorted slash-separated relative paths."""
    found = []
    for directory, subdirectories, files in os.walk(root):
        subdirectories.sort()
        for name in files:
            found.append(os.path.relpath(os.path.join(directory, name), root).replace(os.sep, "/"))
    return sorted(found)


def file_entry(root, name):
    path = os.path.join(root, name)
    return {"name": name, "bytes": os.path.getsize(path), "sha256": sha256_file(path)}


def write_checksums(root):
    """Write SHA256SUMS over every other file of root, in sha256sum's format."""
    lines = []
    for name in regular_files(root):
        if name == CHECKSUMS:
            continue
        lines.append(f"{sha256_file(os.path.join(root, name))}  {name}\n")
    write_text(os.path.join(root, CHECKSUMS), "".join(lines))


@contextlib.contextmanager
def project_directory(site, project, existing_why, existing_fix):
    """Yield a private directory that becomes site/project when the block ends."""
    final = os.path.join(site, project)
    if os.path.lexists(final):
        refuse(f"{final} already exists.", existing_why, existing_fix)
    make_directory(site)
    stage = tempfile.mkdtemp(prefix=f".{project}.", dir=site)
    os.chmod(stage, 0o755)
    try:
        yield stage
    except BaseException:
        shutil.rmtree(stage, ignore_errors=True)
        raise
    os.rename(stage, final)


def git(*arguments, checkout=REPOSITORY):
    try:
        result = subprocess.run(["git", "-C", checkout, *arguments], capture_output=True, check=False)
    except OSError as error:
        refuse(
            f"Could not run git in {checkout}: {error}.",
            "nightly.py reads the commit, the quickstart configs and the release tags from the Ze checkout.",
            "Install git and run the command again.",
        )
    return result


def page(title, hero, body):
    """A nightly page in the website's design: its header, content and footer."""
    theme = "\n".join(THEME_ICONS)
    return (
        "<!DOCTYPE html>\n"
        '<html lang="en">\n'
        "<head>\n"
        '<meta charset="utf-8">\n'
        '<meta name="viewport" content="width=device-width, initial-scale=1">\n'
        f"{THEME_BOOTSTRAP}\n"
        '<meta name="theme-color" content="#070d17">\n'
        f"<title>{html.escape(title)}</title>\n"
        f'<link rel="icon" href="{WEBSITE_LOGO}" type="image/svg+xml">\n'
        f'<link rel="stylesheet" href="{WEBSITE_FONTS}">\n'
        f'<link rel="stylesheet" href="{WEBSITE_STYLESHEET}">\n'
        f"<style>{NIGHTLY_STYLE}</style>\n"
        "</head>\n"
        "<body>\n"
        '<header class="site-header">\n'
        '<nav class="nav" aria-label="Main navigation">\n'
        f'<a class="brand" href="{WEBSITE_URL}" aria-label="Ze website"><img src="{WEBSITE_LOGO}" alt="" width="32" height="32"><span>Ze</span></a>\n'
        '<button class="theme-toggle" type="button" data-theme-toggle aria-label="Use light theme" aria-pressed="true" title="Use light theme">'
        f'<span class="theme-toggle-icon" aria-hidden="true">\n{theme}\n</span></button>\n'
        "</nav>\n"
        "</header>\n"
        '<main id="top" tabindex="-1">\n'
        '<section class="md-content nightly-page">\n'
        f"{hero}{body}"
        "</section>\n"
        "</main>\n"
        "<footer>\n"
        '<div class="footer-inner">\n'
        '<div class="footer-bottom">\n'
        f'<a href="{WEBSITE_URL}">The Ze website</a>\n'
        f'<a href="{REPOSITORY_URL}">Ze on GitHub</a>\n'
        f'<a href="{WEBSITE_URL}license/">Ze is AGPLv3 open source.</a>\n'
        f'<a href="{WEBSITE_URL}legal/">Legal notice</a>\n'
        "</div>\n"
        "</div>\n"
        "</footer>\n"
        f"{THEME_TOGGLE}\n"
        "</body>\n"
        "</html>\n"
    )


def page_hero(eyebrow, title, lede, up=""):
    """The page title in the website's journey hero, beside Zeledon.

    up is the address of the site index from a project page, empty on the index
    itself; lede is HTML the caller has escaped."""
    crumbs = f'<p class="nightly-crumbs"><a href="{up}">Ze nightly builds</a></p>\n' if up else ""
    return (
        '<div class="journey-hero nightly-hero">\n'
        f'<img class="nightly-mascot" src="{WEBSITE_MASCOT}" alt="Zeledon, the Ze bird mascot" width="104" height="104">\n'
        "<div>\n"
        f"{crumbs}"
        f'<span class="journey-eyebrow">{html.escape(eyebrow)}</span>\n'
        f"<h1>{html.escape(title)}</h1>\n"
        f"<p>{lede}</p>\n"
        "</div>\n"
        "</div>\n"
    )


def megabytes(size):
    """A size in megabytes to two decimals, rounded up, as the homepage's start
    card shows it (website/assets/js/router-lab.js, hundredthsMB): a file that
    holds a byte never reads 0.00 MB."""
    hundredths = (size + 9999) // 10000
    return f"{hundredths // 100}.{hundredths % 100:02d} MB"


def files_table(files, purposes=None):
    """Every file with its size, its exact byte count and its SHA-256; purposes
    names what a file is for, by file name, where the caller says."""
    purposes = purposes or {}
    head = "<th>What it is</th>" if purposes else ""
    rows = []
    for entry in files:
        name = html.escape(entry["name"])
        purpose = f"<td>{html.escape(purposes.get(entry['name'], ''))}</td>" if purposes else ""
        rows.append(
            f'<tr><td class="nightly-nowrap"><a href="{name}">{name}</a></td>{purpose}'
            f'<td class="nightly-nowrap">{megabytes(entry["bytes"])}</td>'
            f'<td class="nightly-nowrap">{entry["bytes"]}</td>'
            f'<td><code class="nightly-hash">{html.escape(entry["sha256"])}</code></td></tr>\n'
        )
    return (
        f'<div class="nightly-table">\n<table>\n<thead><tr><th>File</th>{head}<th>Size</th><th>Bytes</th><th>SHA-256</th></tr></thead>\n<tbody>\n'
        + "".join(rows)
        + "</tbody>\n</table>\n</div>\n"
    )


def commit_link(commit):
    escaped = html.escape(commit)
    short = html.escape(commit[:SHORT_COMMIT_DIGITS])
    return f'<a href="{REPOSITORY_URL}/commit/{escaped}" title="{escaped}"><code>{short}</code></a>'


def day_version(build_date):
    """Derive a nightly-YY.WW.D display version from an RFC 3339 UTC build date."""
    try:
        day = datetime.datetime.strptime(build_date[:10], "%Y-%m-%d").date()
    except ValueError:
        refuse(
            f"Build date {build_date!r} does not start with a YYYY-MM-DD date.",
            "The router lab's display version is nightly-YY.WW.D from its UTC build date.",
            f"Publish the router lab again: python3 {SCRIPT} publish-router-lab <lab build> <site>",
        )
    return f"nightly-{build_day(day)}"


def project_display_version(project, version, build_date):
    """Human-readable version for HTML pages; build.json and index.json keep the raw value."""
    if project == ROUTER_LAB_PROJECT and HEX64.match(version):
        return day_version(build_date)
    return version


# ---------------------------------------------------------------------------
# publish-ze


def derive_lab_config(router, peer, source_peer, source_port, guest_port, config):
    """Turn a quickstart config into the browser lab router's config.

    Both routers carry the same stored verifier from `printf 'lab\\n' | ze passwd`
    for the public lab account.
    """
    listener = f"""environment {{
    ssh {{
        enabled true
        server main {{
            ip 127.0.0.1
            port {source_port}
        }}
    }}
"""
    # Ze1 is ready first in the browser. Have Ze2 dial its waiting peer
    # on startup so the first route exchange needs no reconnect backoff.
    no_accept, no_connect = "                accept false\n", "                connect false\n"
    changes = (
        (listener, listener.replace(f"port {source_port}", f"port {guest_port}")),
        ("\nsystem {\n    dns {", f"\nsystem {{\n    host {router}\n    dns {{"),
        ("            plaintext-password lab\n",
         '            password "$2a$10$d3UTIlix5z62bXW6nMuDvOpMVCpSQI1oXx1KcHgHTOzh8CcBwFMsS"\n'),
        (f"\n    peer {source_peer} {{\n", f"\n    peer {peer} {{\n"),
    )
    if router == "Ze1":
        changes += ((no_accept, ""), ("                port 2179\n", "                port 2179\n" + no_connect))
    else:
        changes += ((no_connect, ""), ("                port 2179\n", "                port 2179\n" + no_accept))
    for before, after in changes:
        if config.count(before) != 1:
            refuse(
                f"{router}: expected one matching quickstart config block for {before.strip()!r}"
                f" in {LAB_QUICKSTART[router]}.",
                "The lab config is derived from the quickstart by replacing exact blocks, and the"
                " quickstart no longer holds this one exactly once.",
                f"Update derive_lab_config in {SCRIPT} to match {LAB_QUICKSTART[router]}.",
            )
        config = config.replace(before, after)
    return config


LAB_ROUTERS = (
    ("Ze1", "Ze2", "r2", 2221, 2200),
    ("Ze2", "Ze1", "r1", 2222, 2222),
)


def quickstart_config(router, commit, dirty):
    """Read the quickstart config a lab router starts from, at the bundle's commit."""
    path = LAB_QUICKSTART[router]
    shown = git("show", f"{commit}:{path}")
    if shown.returncode != 0:
        refuse(
            f"The checkout {REPOSITORY} has no {path} at commit {commit}: {shown.stderr.decode().strip()}",
            "The lab configs are derived from the quickstart of the commit the bundle was built from.",
            f"Fetch that commit into the checkout, then publish again: git -C {REPOSITORY} fetch origin",
        )
    if not dirty:
        return shown.stdout.decode("utf-8")
    # A dirty bundle was built from a working tree on this commit. Its
    # configs are the working tree's while the checkout is still at that
    # commit, or whatever HEAD is when the working-tree file is the commit's
    # own: other sessions commit in a shared checkout, so HEAD moves.
    with open(os.path.join(REPOSITORY, path), "rb") as stream:
        working = stream.read()
    if working == shown.stdout:
        return working.decode("utf-8")
    head = git("rev-parse", "HEAD")
    if head.returncode == 0 and head.stdout.decode().strip() == commit:
        return working.decode("utf-8")
    refuse(
        f"The preview bundle was prepared from uncommitted changes on commit {commit},"
        f" the checkout {REPOSITORY} is not at that commit, and its {path} differs from that commit's.",
        "The lab configs must come from the same tree as the binaries.",
        "Prepare the bundle again from this checkout: ./le build preview run output <new directory>",
    )


def write_lab_configs(path, configs):
    """Write the lab configs archive with the paths and modes the guest uses."""
    def entry(name, mode, kind, size=0):
        info = tarfile.TarInfo(name)
        info.type = kind
        info.mode = mode
        info.size = size
        info.mtime = 0
        info.uid = info.gid = 0
        info.uname = info.gname = "root"
        return info

    with open(path, "wb") as raw:
        with gzip.GzipFile(filename="", mode="wb", fileobj=raw, compresslevel=9, mtime=0) as packed:
            with tarfile.open(fileobj=packed, mode="w", format=tarfile.USTAR_FORMAT) as archive:
                archive.addfile(entry(LAB_CONFIG_DIRECTORY, 0o755, tarfile.DIRTYPE))
                for router, data in configs:
                    archive.addfile(entry(f"{LAB_CONFIG_DIRECTORY}/{router}", 0o755, tarfile.DIRTYPE))
                    archive.addfile(
                        entry(f"{LAB_CONFIG_DIRECTORY}/{router}/{LAB_CONFIG_FILE}", 0o600, tarfile.REGTYPE, len(data)),
                        io.BytesIO(data),
                    )
    os.chmod(path, 0o644)


def unchecked_bundle(bundle, detail):
    refuse(
        f"The preview bundle in {bundle} is not a checked bundle: {detail}.",
        "The nightly publishes only a bundle the preview checker accepts.",
        f"./le build preview check path {bundle}",
    )


def checked_artifact(bundle, sums, artifact, label):
    """Refuse an artifact the manifest and SHA256SUMS do not both describe, and answer its file name."""
    name = artifact.get("file")
    if not isinstance(name, str) or "/" in name or name in ("", ".", ".."):
        unchecked_bundle(bundle, f"manifest.json names the {label} {name!r}")
    if sums.get(name) != artifact.get("sha256"):
        unchecked_bundle(bundle, f"SHA256SUMS does not match the manifest for {name}")
    if not os.path.isfile(os.path.join(bundle, name)):
        unchecked_bundle(bundle, f"{name} is missing")
    if sha256_file(os.path.join(bundle, name)) != artifact.get("sha256"):
        unchecked_bundle(bundle, f"{name} does not match its SHA-256")
    return name


def read_vpp_sources(bundle, sums, artifacts):
    """Answer (artifact, component, licence) for each checked source archive of
    the VPP the downloads carry. Refuse a bundle without the VPP pin, or whose
    source archives are not exactly the ones the pin names."""
    pins = [artifact for artifact in artifacts if artifact.get("kind") == VPP_PIN_KIND]
    if len(pins) != 1 or pins[0].get("file") != VPP_PIN_FILE:
        unchecked_bundle(bundle, f"manifest.json does not list one VPP pin {VPP_PIN_FILE}, and every Linux download of Ze carries VPP")
    checked_artifact(bundle, sums, pins[0], "VPP pin")
    pinned = {}
    try:
        with open(os.path.join(bundle, VPP_PIN_FILE), encoding="utf-8") as stream:
            for entry in json.load(stream)["sources"]:
                pinned[entry["name"]] = (entry["sha256"], entry["component"], entry["license"])
    except (OSError, ValueError, KeyError, TypeError) as error:
        unchecked_bundle(bundle, f"the source archives in {VPP_PIN_FILE} cannot be read ({error!r})")
    if not pinned:
        unchecked_bundle(bundle, f"{VPP_PIN_FILE} names no source archives, which the LGPL libraries in VPP require")
    sources = []
    for artifact in artifacts:
        if artifact.get("kind") != VPP_SOURCE_KIND:
            continue
        name = checked_artifact(bundle, sums, artifact, "VPP source archive")
        digest, component, licence = pinned.pop(name, (None, "", ""))
        if digest != artifact["sha256"]:
            unchecked_bundle(bundle, f"{name} is not a source archive that {VPP_PIN_FILE} names, or is listed twice")
        sources.append((artifact, component, licence))
    if pinned:
        unchecked_bundle(bundle, f"manifest.json lacks the VPP source archive {min(pinned)}")
    return sources


def read_bundle(bundle):
    """Answer the manifest's bytes, its parsed value, the checked downloads by
    published name, the arm64 binaries by kind (the one people install, and the
    one without VPP the lab's copy is stripped from), and the VPP sources."""
    manifest_path = os.path.join(bundle, "manifest.json")
    try:
        with open(manifest_path, "rb") as stream:
            body = stream.read()
    except OSError as error:
        unchecked_bundle(bundle, f"manifest.json cannot be read ({error.strerror})")
    try:
        manifest = json.loads(body)
    except ValueError as error:
        unchecked_bundle(bundle, f"manifest.json is not JSON ({error})")
    if not isinstance(manifest, dict) or not isinstance(manifest.get("source"), dict):
        unchecked_bundle(bundle, "manifest.json has no source identity")
    source = manifest["source"]
    if manifest.get("schema") != 1 or manifest.get("channel") != "preview" or manifest.get("published") is not False:
        unchecked_bundle(bundle, "manifest.json is not an unpublished preview manifest of schema 1")
    if not isinstance(manifest.get("version"), str) or not manifest["version"]:
        unchecked_bundle(bundle, "manifest.json has no version")
    if not isinstance(source.get("commit"), str) or not HEX40.match(source["commit"]):
        unchecked_bundle(bundle, "manifest.json has no 40-digit source commit")
    if not isinstance(source.get("dirty"), bool):
        unchecked_bundle(bundle, "manifest.json does not say whether the source was dirty")
    if not isinstance(source.get("build-date"), str) or not source["build-date"]:
        unchecked_bundle(bundle, "manifest.json has no build date")
    sums = {}
    try:
        with open(os.path.join(bundle, CHECKSUMS), encoding="utf-8") as stream:
            for line in stream:
                matched = CHECKSUM_LINE.match(line.rstrip("\n"))
                if matched is None or matched.group(2) in sums:
                    unchecked_bundle(bundle, f"SHA256SUMS holds the line {line.rstrip()!r}")
                sums[matched.group(2)] = matched.group(1)
    except OSError as error:
        unchecked_bundle(bundle, f"SHA256SUMS cannot be read ({error.strerror})")
    if sums.get("manifest.json") != hashlib.sha256(body).hexdigest():
        unchecked_bundle(bundle, "SHA256SUMS does not match manifest.json")
    vpp = source.get("vpp")
    if not isinstance(vpp, dict) or not isinstance(vpp.get("version"), str) or not vpp["version"]:
        unchecked_bundle(bundle, "manifest.json records no VPP version, and every Linux download of Ze carries VPP")
    artifacts = [artifact for artifact in manifest.get("artifacts") or () if isinstance(artifact, dict)]
    vpp_sources = read_vpp_sources(bundle, sums, artifacts)
    downloads = {}
    arm64_binaries = {}
    for artifact in artifacts:
        if artifact.get("os") != "linux":
            continue
        arch = artifact.get("arch")
        kind = artifact.get("kind")
        if kind == ZE_LAB_BINARY_KIND and arch != ZE_LAB_ARCH:
            unchecked_bundle(bundle, f"manifest.json lists a {kind} for the architecture {arch!r}")
        if kind in (ZE_BINARY_KIND, ZE_LAB_BINARY_KIND) and arch == ZE_LAB_ARCH:
            if kind in arm64_binaries:
                unchecked_bundle(bundle, f"manifest.json lists two {arch} files of the kind {kind}")
            arm64_binaries[kind] = artifact
            checked_artifact(bundle, sums, artifact, f"{arch} {kind}")
            continue
        if kind not in ("archive", "deb"):
            continue
        if not isinstance(arch, str) or arch not in ZE_DOWNLOADS:
            unchecked_bundle(bundle, f"manifest.json lists a {kind} for the architecture {arch!r}")
        name = ZE_DOWNLOADS[arch][kind]
        if name in downloads:
            unchecked_bundle(bundle, f"manifest.json lists two {arch} {kind} files")
        source_name = checked_artifact(bundle, sums, artifact, f"{arch} {kind}")
        if kind == "deb" and source_name != f"ze-{manifest['version']}-linux-{arch}.deb":
            unchecked_bundle(bundle, f"manifest.json names {source_name} for the Linux {arch} package")
        downloads[name] = artifact
    # Previews built before Debian support have only the two archives.
    # A preview with packages must carry a checked pair.
    has_debs = any(names["deb"] in downloads for names in ZE_DOWNLOADS.values())
    ordered = {}
    for arch, names in ZE_DOWNLOADS.items():
        for kind, name in names.items():
            if kind == "deb" and not has_debs:
                continue
            if name not in downloads:
                unchecked_bundle(bundle, f"manifest.json lists no Linux {arch} {kind}")
            ordered[name] = downloads[name]
    for kind in (ZE_BINARY_KIND, ZE_LAB_BINARY_KIND):
        if kind not in arm64_binaries:
            unchecked_bundle(bundle, f"manifest.json lists no Linux {ZE_LAB_ARCH} file of the kind {kind}")
    return body, manifest, ordered, arm64_binaries, vpp_sources


# The lab's stripped Ze. llvm-strip --strip-all removes the sections no
# segment maps (the debug sections, .symtab and .strtab) and writes a shorter
# section header table after the last loaded byte. The copy is refused unless
# it holds no symbol table and no debug section, keeps the program header
# table, changes no loaded byte but the ELF header's e_shoff, e_shnum and
# e_shstrndx, and keeps every section carrying the alloc flag that has bytes
# in the file (third_party/unkernel/README.md, Facts, the strip comparison row).

ELF_MAGIC = b"\x7fELF"
ELF_CLASS_64 = 2
ELF_DATA_LSB = 1
ELF_MACHINE_AARCH64 = 183
ELF_HEADER = struct.Struct("<16sHHIQQQIHHHHHH")
PROGRAM_HEADER = struct.Struct("<IIQQQQQQ")
SECTION_HEADER = struct.Struct("<IIQQQQIIQQ")
ElfHeader = collections.namedtuple(
    "ElfHeader",
    "ident type machine version entry phoff shoff flags ehsize phentsize phnum shentsize shnum shstrndx",
)
ProgramHeader = collections.namedtuple("ProgramHeader", "type flags offset vaddr paddr filesz memsz align")
SectionHeader = collections.namedtuple("SectionHeader", "name type flags addr offset size link info addralign entsize")
Elf = collections.namedtuple("Elf", "header programs sections")
PT_LOAD = 1
SHT_SYMTAB = 2
SHT_NOBITS = 8
SHF_ALLOC = 0x2
SHN_XINDEX = 0xFFFF
# The byte ranges of e_shoff (8 bytes at 40), and of e_shnum and e_shstrndx
# (2 bytes each at 60 and 62): the only loaded bytes the strip may change.
STRIP_HEADER_FIELDS = ((40, 48), (60, 64))
SYMBOL_TABLE = ".symtab"
DEBUG_SECTION_PREFIXES = (".debug_", ".zdebug_")
COMPARE_CHUNK_BYTES = 64 * 1024


def find_llvm_strip():
    """Answer the llvm-strip in the --bindir of LLVM_CONFIG, or of the llvm-config on PATH."""
    named = os.environ.get(LLVM_CONFIG_VARIABLE)
    config = named if named is not None else LLVM_CONFIG_PROGRAM
    source = f"{LLVM_CONFIG_VARIABLE}={named}" if named is not None else f"{LLVM_CONFIG_VARIABLE} unset, so {LLVM_CONFIG_PROGRAM} on PATH"
    why = (
        f"publish-ze strips the router lab's copy of the {ZE_LAB_ARCH} binary with LLVM's {LLVM_STRIP}, found in"
        f" the --bindir of the {LLVM_CONFIG_PROGRAM} that {LLVM_CONFIG_VARIABLE} names, or of the"
        f" {LLVM_CONFIG_PROGRAM} on PATH when {LLVM_CONFIG_VARIABLE} is unset."
    )
    fix = (
        f"Install the LLVM the lab build pins, which sets {LLVM_CONFIG_VARIABLE}: {TOOLCHAIN_INSTALL}"
        " (or, for the tests, Ubuntu's llvm package: sudo apt-get install llvm), then publish again."
    )
    try:
        result = subprocess.run([config, "--bindir"], capture_output=True, text=True, check=False)
    except OSError as error:
        refuse(f"Could not run {config} --bindir ({source}): {error.strerror}.", why, fix)
    bindir = result.stdout.strip()
    if result.returncode != 0 or not os.path.isabs(bindir):
        detail = (result.stderr or result.stdout).strip()
        refuse(f"{config} --bindir ({source}) named no directory: {detail!r}.", why, fix)
    strip = os.path.join(bindir, LLVM_STRIP)
    if not os.path.isfile(strip) or not os.access(strip, os.X_OK):
        refuse(f"{bindir}, the --bindir of {config} ({source}), holds no {LLVM_STRIP}.", why, fix)
    return strip


def read_elf(data, fail):
    """Answer the headers of the 64-bit little-endian ARM ELF file data, calling fail with what is wrong."""
    if len(data) < ELF_HEADER.size or data[: len(ELF_MAGIC)] != ELF_MAGIC:
        fail("it does not start with an ELF header")
    header = ElfHeader(*ELF_HEADER.unpack_from(data, 0))
    if header.ident[4] != ELF_CLASS_64 or header.ident[5] != ELF_DATA_LSB:
        fail("it is not a 64-bit little-endian ELF file")
    if header.machine != ELF_MACHINE_AARCH64:
        fail(f"its machine is {header.machine}, not 64-bit ARM ({ELF_MACHINE_AARCH64})")
    if header.phentsize != PROGRAM_HEADER.size or header.phoff + header.phnum * header.phentsize > len(data):
        fail("its program header table does not fit the file")
    programs = [
        ProgramHeader(*PROGRAM_HEADER.unpack_from(data, header.phoff + index * header.phentsize))
        for index in range(header.phnum)
    ]
    for program in programs:
        if program.type == PT_LOAD and program.offset + program.filesz > len(data):
            fail("a loaded segment ends past the end of the file")
    sections = []
    if header.shoff == 0:
        return Elf(header, programs, sections)
    if header.shentsize != SECTION_HEADER.size or header.shoff + SECTION_HEADER.size > len(data):
        fail("its section header table does not fit the file")
    first = SectionHeader(*SECTION_HEADER.unpack_from(data, header.shoff))
    # Past SHN_LORESERVE sections, the count and the name table's index live
    # in the first section header.
    count = header.shnum or first.size
    names_index = first.link if header.shstrndx == SHN_XINDEX else header.shstrndx
    if header.shoff + count * header.shentsize > len(data) or names_index >= count:
        fail("its section header table does not fit the file")
    headers = [SectionHeader(*SECTION_HEADER.unpack_from(data, header.shoff + index * header.shentsize)) for index in range(count)]
    names = headers[names_index]
    names_end = names.offset + names.size
    if names_end > len(data):
        fail("its section name table ends past the end of the file")
    for section in headers:
        if section.type != SHT_NOBITS and section.offset + section.size > len(data):
            fail("a section ends past the end of the file")
        start = names.offset + section.name
        end = data.find(b"\0", start, names_end)
        if start >= names_end or end < 0:
            fail("a section name lies outside the section name table")
        sections.append((data[start:end].decode("utf-8", errors="replace"), section))
    return Elf(header, programs, sections)


def first_difference(checked, stripped, start, end):
    """Answer the first offset in [start, end) where the two views differ, or None."""
    for chunk in range(start, end, COMPARE_CHUNK_BYTES):
        stop = min(chunk + COMPARE_CHUNK_BYTES, end)
        if checked[chunk:stop] != stripped[chunk:stop]:
            return next(offset for offset in range(chunk, stop) if checked[offset] != stripped[offset])
    return None


def outside_strip_fields(start, end):
    """Split [start, end) around the ELF header fields llvm-strip rewrites."""
    ranges, cursor = [], start
    for field_start, field_end in STRIP_HEADER_FIELDS:
        if field_end <= cursor or field_start >= end:
            continue
        if field_start > cursor:
            ranges.append((cursor, field_start))
        cursor = max(cursor, field_end)
    if cursor < end:
        ranges.append((cursor, end))
    return ranges


def strip_lab_binary(strip, binary, target):
    """Write the lab's copy of binary, stripped of the debug sections, .symtab and .strtab, to target."""
    command = [strip, "--strip-all", "-o", target, binary]
    why = f"The router lab downloads the {ZE_LAB_ARCH} binary stripped, in {ZE_LAB_ARCHIVE}."
    fix = f"Run the strip by hand to see why: {' '.join(command)}"
    try:
        result = subprocess.run(command, capture_output=True, text=True, check=False)
    except OSError as error:
        refuse(f"Could not run {strip}: {error.strerror}.", why, fix)
    if result.returncode != 0:
        refuse(f"{strip} --strip-all of {binary} failed: {result.stderr.strip()}", why, fix)


def check_lab_strip(bundle, binary, stripped):
    """Refuse a stripped copy that is not the checked binary less its debug sections, .symtab and .strtab."""
    with open(binary, "rb") as stream:
        checked_data = stream.read()
    with open(stripped, "rb") as stream:
        copy_data = stream.read()

    def broken(condition):
        refuse(
            f"The lab's stripped copy of {binary} {condition}.",
            "The router lab runs the binary the preview checker accepted, less only sections no segment maps:"
            " the copy holds no symbol table and no debug section, and keeps the program header table, every"
            " loaded byte but the ELF header's e_shoff, e_shnum and e_shstrndx, and every section carrying the"
            " alloc flag that has bytes in the file.",
            f"Strip with the LLVM the lab build pins, then publish again: {TOOLCHAIN_INSTALL};"
            f" python3 {SCRIPT} publish-ze {bundle} <new site directory>",
        )

    def not_arm(detail):
        unchecked_bundle(bundle, f"{os.path.basename(binary)} is not a 64-bit little-endian ARM ELF executable: {detail}")

    checked = read_elf(checked_data, not_arm)
    lab = read_elf(copy_data, lambda detail: broken(f"is not a 64-bit little-endian ARM ELF executable: {detail}"))
    for name, section in lab.sections:
        if section.type == SHT_SYMTAB or name == SYMBOL_TABLE:
            broken(f"still holds a symbol table ({name})")
        if name.startswith(DEBUG_SECTION_PREFIXES):
            broken(f"still holds the debug section {name}")
    if len(copy_data) >= len(checked_data):
        broken(f"is not smaller than the checked binary ({len(copy_data)} bytes, the checked binary {len(checked_data)})")
    checked_view, copy_view = memoryview(checked_data), memoryview(copy_data)
    table = (checked.header.phoff, checked.header.phoff + checked.header.phnum * checked.header.phentsize)
    if (lab.header.phoff, lab.header.phentsize, lab.header.phnum) != (
        checked.header.phoff,
        checked.header.phentsize,
        checked.header.phnum,
    ) or first_difference(checked_view, copy_view, *table) is not None:
        broken("changes the program header table")
    for program in checked.programs:
        if program.type != PT_LOAD:
            continue
        if program.offset + program.filesz > len(copy_data):
            broken(f"ends at byte {len(copy_data)}, inside the loaded segment that ends at {program.offset + program.filesz}")
        for start, end in outside_strip_fields(program.offset, program.offset + program.filesz):
            offset = first_difference(checked_view, copy_view, start, end)
            if offset is not None:
                broken(f"changes the loaded byte at offset {offset}, which is not in the ELF header's e_shoff, e_shnum or e_shstrndx")
    kept = dict(lab.sections)
    for name, section in checked.sections:
        if not section.flags & SHF_ALLOC or section.type == SHT_NOBITS:
            continue
        mate = kept.get(name)
        if mate is None:
            broken(f"drops the section {name}, which carries the alloc flag")
        if (mate.offset, mate.size) != (section.offset, section.size) or checked_view[
            section.offset : section.offset + section.size
        ] != copy_view[mate.offset : mate.offset + mate.size]:
            broken(f"changes the section {name}, which carries the alloc flag")


def write_lab_archive(source, checked_sha256, stripped, target):
    """Write the lab archive: the version's files of the arm64 archive in their
    order, at the archive's root, every one unchanged but ze, which is the
    stripped copy of the lab's binary. checked_sha256 is the digest of the arm64
    binary people install, which source must hold."""

    def unfit(detail):
        refuse(
            f"{source} cannot carry the lab's Ze: {detail}.",
            f"{ZE_LAB_ARCHIVE} holds the version's files of the {ZE_LAB_ARCH} archive with only its {ZE_MEMBER} replaced by the stripped copy of the checked binary without VPP.",
            f"./le build preview check path {os.path.dirname(source)}",
        )

    with tarfile.open(source, "r:gz") as archive:
        members = []
        for stored in archive.getmembers():
            if stored.name == ZE_LAUNCHER_PATH:
                continue
            version_file = ZE_VERSION_FILE.match(stored.name)
            if version_file is None:
                unfit(f"its member {stored.name} is neither the launcher nor a file of the version")
            placed = copy.copy(stored)
            placed.name = version_file.group(1)
            members.append(placed)
        found = [member.name for member in members].count(ZE_MEMBER)
        if found != 1:
            unfit(f"it holds {found} programs named {ZE_MEMBER}, want one")
        with open(target, "wb") as raw:
            with gzip.GzipFile(filename="", mode="wb", fileobj=raw, compresslevel=9, mtime=0) as packed:
                with tarfile.open(fileobj=packed, mode="w", format=tarfile.USTAR_FORMAT) as lab:
                    for member in members:
                        if member.name != ZE_MEMBER:
                            add_member(lab, member, archive.extractfile(member) if member.isfile() else None, unfit)
                            continue
                        if not member.isfile():
                            unfit(f"its {ZE_MEMBER} is not a regular file")
                        digest = hashlib.sha256()
                        with archive.extractfile(member) as stream:
                            for chunk in iter(lambda stream=stream: stream.read(1024 * 1024), b""):
                                digest.update(chunk)
                        if digest.hexdigest() != checked_sha256:
                            unfit(f"its {ZE_MEMBER} is not the checked {ZE_LAB_ARCH} binary the manifest lists")
                        replaced = copy.copy(member)
                        replaced.size = os.path.getsize(stripped)
                        with open(stripped, "rb") as stream:
                            add_member(lab, replaced, stream, unfit)
    os.chmod(target, 0o644)


def add_member(archive, member, stream, unfit):
    try:
        archive.addfile(member, stream)
    except ValueError as error:
        unfit(f"its member {member.name} does not fit a USTAR header ({error})")


# The platform of each Ze download, in words, by its architecture in
# ZE_ARCHIVES. Ze runs on Linux only, so these are every build there is.
ZE_PLATFORMS = {
    "amd64": ("Linux x86-64 (amd64)", "For 64-bit x86 processors, Intel and AMD."),
    "arm64": ("Linux 64-bit ARM (arm64)", "For 64-bit ARM processors (AArch64)."),
}


def ze_download_link(prefix, name, entry):
    link = f'<a class="button primary" href="{prefix}{name}" download>Download {name}</a>\n'
    if entry is None:
        return link
    return (
        link
        + '<dl class="nightly-facts">\n'
        f"<dt>Size</dt><dd>{megabytes(entry['bytes'])} ({entry['bytes']:,} bytes)</dd>\n"
        f'<dt>SHA-256</dt><dd><code class="nightly-hash">{html.escape(entry["sha256"])}</code></dd>\n'
        "</dl>\n"
    )


def ze_download_cards(files, prefix=""):
    """Both archives are always published. Only link packages the build lists."""
    entries = {entry["name"]: entry for entry in files if isinstance(entry, dict) and isinstance(entry.get("name"), str)}
    cards = []
    for arch, names in ZE_DOWNLOADS.items():
        platform, processors = ZE_PLATFORMS[arch]
        archive, deb = names["archive"], names["deb"]
        links = ze_download_link(prefix, archive, entries.get(archive))
        if deb in entries:
            links += "<h4>Debian and Ubuntu</h4>\n" + ze_download_link(prefix, deb, entries[deb])
        cards.append(
            f'<article class="nightly-download" id="download-{arch}">\n'
            f"<h3>{html.escape(platform)}</h3>\n"
            f"<p>{html.escape(processors)}</p>\n"
            f"{links}"
            "</article>\n"
        )
    return '<div class="nightly-downloads">\n' + "".join(cards) + "</div>\n"


def ze_index(build):
    files = build["files"]
    published = {entry["name"] for entry in files}
    installs = []
    purposes = {
        ZE_LAB_ARCHIVE: "The router lab's stripped arm64 Ze, without VPP, not for installing",
        ZE_LAB_CONFIGS: "The router lab's two configs",
        PREVIEW_MANIFEST: "The preview producer's record of this build",
    }
    offer = []
    for source in build["vpp-sources"]:
        name = html.escape(source["name"])
        purposes[source["name"]] = f"Source of {source['component']}, a library in VPP ({source['license']})"
        offer.append(f'<li><a href="{name}">{name}</a>: {html.escape(source["component"])}, {html.escape(source["license"])}</li>\n')
    if any(names["deb"] in published for names in ZE_DOWNLOADS.values()):
        choice = "For Debian and Ubuntu, choose the <code>.deb</code> package. For other Linux systems, choose the archive."
    else:
        choice = f"Ze runs on Linux, and these {len(ZE_ARCHIVES)} archives are its only builds."
    for arch, names in ZE_DOWNLOADS.items():
        platform, _ = ZE_PLATFORMS[arch]
        name, deb = names["archive"], names["deb"]
        purposes[name] = f"Ze for {platform}"
        installs.append(f"<h3>{html.escape(platform)}</h3>\n")
        if deb in published:
            purposes[deb] = f"Debian and Ubuntu package for {platform}"
            installs.append(
                "<h4>Debian and Ubuntu</h4>\n"
                "<pre><code>"
                f"curl -fLO {DEFAULT_BASE_URL}{ZE_PROJECT}/{CHECKSUMS} &amp;&amp;\n"
                f"curl -fLO {DEFAULT_BASE_URL}{ZE_PROJECT}/{deb} &amp;&amp;\n"
                f"awk -v file=\"{deb}\" '$2 == file' {CHECKSUMS} | sha256sum --check - &amp;&amp;\n"
                f"sudo apt install ./{deb}"
                "</code></pre>\n"
                "<h4>Linux archive</h4>\n"
            )
        installs.append(
            "<pre><code>"
            f"curl -fLO {DEFAULT_BASE_URL}{ZE_PROJECT}/{CHECKSUMS} &amp;&amp;\n"
            f"curl -fLO {DEFAULT_BASE_URL}{ZE_PROJECT}/{name} &amp;&amp;\n"
            f"sha256sum --check --ignore-missing {CHECKSUMS} &amp;&amp;\n"
            f"sudo tar -C / -xzf {name} &amp;&amp;\n"
            f"/{ZE_LAUNCHER_PATH} version &amp;&amp;\n"
            f"sudo /{ZE_LAUNCHER_PATH} install"
            "</code></pre>\n"
            f"<p>Downloaded on another computer? Copy both files to the Linux machine first, for example"
            f" <code>scp {CHECKSUMS} {name} server:</code>, then run the last four commands there.</p>\n"
        )
    hero = page_hero(
        "Nightly development build",
        f"Ze {build['version']}",
        f"Built {html.escape(build['build-date'])} from commit {commit_link(build['commit'])}"
        " of the <code>main</code> branch.",
        up="../",
    )
    return page(
        f"Ze {build['version']}, nightly development build",
        hero,
        '<p class="nightly-note">An unsigned development build of the <code>main</code> branch of Ze, rebuilt each night.'
        " It is not a release: nothing here is signed, and the next night's build replaces it.</p>\n"
        '<h2 id="download">Download Ze</h2>\n'
        f"<p>{choice} Match the architecture to the machine Ze will run on.</p>\n"
        + ze_download_cards(files)
        + '<h2 id="verify-and-install">Verify and install</h2>\n'
        f'<p>Choose one set of commands below. Check your download against <a href="{CHECKSUMS}">{CHECKSUMS}</a>'
        f" before installing. Each archive unpacks at <code>/</code>: it places the launcher <code>/{ZE_LAUNCHER_PATH}</code>"
        " and a directory for this version under <code>/usr/local/lib/ze/</code>, which also holds the licence and a README"
        " with the installation, update and removal steps. The installer sets up the service and copies no program,"
        " so extract the archive first. A nightly has no signature, so <code>ze install release</code> refuses it:"
        " to update, run the same commands with the newer archive. A version with another number stays installed"
        " beside the new one, a build with the same number replaces the one you have, and the launcher starts the newest."
        " Review the initial configuration and set up authentication before you open"
        " management access.</p>\n"
        + "".join(installs)
        + '<h2 id="vpp">VPP inside Ze</h2>\n'
        f"<p>Each archive and package carries Ze's own VPP {html.escape(build['vpp-version'])} inside the"
        f" <code>{ZE_MEMBER}</code> program, so you install no other VPP."
        " These files are the source of the LGPL libraries in it:</p>\n"
        "<ul>\n" + "".join(offer) + "</ul>\n"
        '<h2 id="router-lab-files">The router lab\'s files</h2>\n'
        f"<p><code>{ZE_LAB_ARCHIVE}</code> is the homepage router lab's copy of <code>{ZE_ARCHIVES[1][1]}</code>:"
        f" the version's files without the launcher, its <code>{ZE_MEMBER}</code> built without VPP, which the lab cannot use, and"
        " stripped of its symbol table, the symbol names and the debug sections, which the program never loads. Only the router lab downloads it; it is not the download to install.</p>\n"
        f"<p><code>{ZE_LAB_CONFIGS}</code> holds the two configs the homepage router lab runs.</p>\n"
        '<h2 id="files">Every file</h2>\n'
        + files_table(files, purposes)
        + f'<p>The same list is in <a href="{BUILD_JSON}">{BUILD_JSON}</a>, and the checksums of every file'
        f' of this directory are in <a href="{CHECKSUMS}">{CHECKSUMS}</a>.</p>\n'
        '<h2 id="preview-manifest">Preview manifest</h2>\n'
        f'<p><a href="{PREVIEW_MANIFEST}">{PREVIEW_MANIFEST}</a>: {html.escape(build["preview-manifest-note"])}</p>\n',
    )


def publish_ze(bundle, site):
    bundle = os.path.abspath(bundle)
    site = os.path.abspath(site)
    body, manifest, downloads, arm64_binaries, vpp_sources = read_bundle(bundle)
    lab_binary = arm64_binaries[ZE_LAB_BINARY_KIND]
    strip = find_llvm_strip()
    source = manifest["source"]
    commit = source["commit"]
    configs = []
    for router, peer, source_peer, source_port, guest_port in LAB_ROUTERS:
        text = quickstart_config(router, commit, source["dirty"])
        configs.append((router, derive_lab_config(router, peer, source_peer, source_port, guest_port, text).encode("utf-8")))
    with project_directory(
        site,
        ZE_PROJECT,
        "The Ze publication writes a new project directory and never replaces files already in it.",
        f"Publish into a new site directory: python3 {SCRIPT} publish-ze {bundle} <new site directory>",
    ) as stage:
        # A source archive keeps its own name, as a release publishes it.
        source_files = [(artifact["file"], artifact) for artifact, _, _ in vpp_sources]
        for name, artifact in (*downloads.items(), *source_files):
            target = os.path.join(stage, name)
            copy_file(os.path.join(bundle, artifact["file"]), target)
            if sha256_file(target) != artifact["sha256"]:
                refuse(
                    f"{artifact['file']} changed while it was copied to {name}.",
                    "The fixed-name download must be byte for byte the file the preview manifest lists.",
                    f"./le build preview check path {bundle}",
                )
        binary = os.path.join(bundle, lab_binary["file"])
        # The stripped copy is not published on its own, so it is written
        # beside the stage, not in it, and removed with its directory.
        with tempfile.TemporaryDirectory(prefix=f".{ZE_PROJECT}-strip.", dir=site) as scratch:
            stripped = os.path.join(scratch, ZE_MEMBER)
            strip_lab_binary(strip, binary, stripped)
            check_lab_strip(bundle, binary, stripped)
            lab_archive = ZE_DOWNLOADS[ZE_LAB_ARCH]["archive"]
            write_lab_archive(
                os.path.join(bundle, downloads[lab_archive]["file"]),
                arm64_binaries[ZE_BINARY_KIND]["sha256"],
                stripped,
                os.path.join(stage, ZE_LAB_ARCHIVE),
            )
            lab_binary_bytes = os.path.getsize(stripped)
        write_lab_configs(os.path.join(stage, ZE_LAB_CONFIGS), configs)
        write_bytes(os.path.join(stage, PREVIEW_MANIFEST), body)
        published = (*downloads, ZE_LAB_ARCHIVE, ZE_LAB_CONFIGS, PREVIEW_MANIFEST, *(name for name, _ in source_files))
        build = {
            "project": ZE_PROJECT,
            "version": manifest["version"],
            "commit": commit,
            "build-date": source["build-date"],
            "files": [file_entry(stage, name) for name in published],
            # The lab guest unpacks the stripped ze of the lab archive; the
            # start card shows its size.
            "ze-binary-bytes": lab_binary_bytes,
            "lab-config-bytes": sum(len(data) for _, data in configs),
            "vpp-version": source["vpp"]["version"],
            "vpp-sources": [
                {"name": artifact["file"], "component": component, "license": licence}
                for artifact, component, licence in vpp_sources
            ],
            "preview-manifest-note": PREVIEW_MANIFEST_NOTE,
        }
        write_json(os.path.join(stage, BUILD_JSON), build)
        write_text(os.path.join(stage, INDEX_HTML), ze_index(build))
        write_checksums(stage)
    print(f"Wrote {os.path.join(site, ZE_PROJECT)} for commit {commit} ({manifest['version']}).")


# ---------------------------------------------------------------------------
# publish-router-lab


def lab_refusal(problem, why, build):
    refuse(problem, why, f"Build the lab in a new directory and publish that one: {LAB_BUILD_COMMAND} {build}-new")


def read_size_record(build, image, image_bytes):
    """Check the image's record against the image and answer it."""
    record_path = os.path.join(build, LAB_DIST, LAB_RECORD)
    try:
        with open(record_path, encoding="utf-8") as stream:
            record = json.load(stream)
    except (OSError, ValueError) as error:
        lab_refusal(f"The size record {record_path} cannot be read: {error}.", "It records the sizes the start card shows.", build)
    if not isinstance(record, dict):
        lab_refusal(f"The size record {record_path} is not a JSON object.", "It records the sizes the start card shows.", build)
    for key in sorted(record):
        if key not in LAB_RECORD_KEYS:
            lab_refusal(
                f"The size record {record_path} carries {key}, which a lab image without Ze never records.",
                "The image was built by an older recipe that put Ze or its configs inside it.",
                build,
            )
    for key in LAB_RECORD_KEYS:
        if key not in record:
            lab_refusal(f"The size record {record_path} has no {key}.", "The start card and build.json need every size.", build)
    if not isinstance(record[LAB_RECORD_IDENTITY], str) or not HEX64.match(record[LAB_RECORD_IDENTITY]):
        lab_refusal(
            f"The size record {record_path} has no 64-digit {LAB_RECORD_IDENTITY}.",
            "The lab build identity names the build directory the page loads.",
            build,
        )
    if not isinstance(record[LAB_RECORD_SHA256], str) or not HEX64.match(record[LAB_RECORD_SHA256]):
        lab_refusal(f"The size record {record_path} has no 64-digit {LAB_RECORD_SHA256}.", "It names the image it describes.", build)
    for key in LAB_RECORD_SIZES:
        if type(record[key]) is not int or record[key] <= 0:
            lab_refusal(f"The size record {record_path} has no positive {key}.", "Every part of the image has a size.", build)

    def mismatch(detail):
        lab_refusal(
            f"The size record {record_path} does not match the image {image}: {detail}.",
            "The record and the image come from one image build, so a mismatch means one of them is stale.",
            build,
        )

    if record["imageBytes"] != image_bytes:
        mismatch(f"it records {record['imageBytes']} bytes, the image has {image_bytes}")
    if record["kernelBytes"] + record["filesystemBytes"] != record["imageBytes"]:
        mismatch("kernelBytes plus filesystemBytes is not imageBytes")
    digest = sha256_file(image)
    if record[LAB_RECORD_SHA256] != digest:
        mismatch(f"it records SHA-256 {record[LAB_RECORD_SHA256]}, the image has {digest}")
    return record


def check_lab_build(build):
    """Refuse a lab build the nightly must not publish, and answer its image's size record."""
    dist = os.path.join(build, LAB_DIST)
    if not os.path.isdir(dist):
        lab_refusal(f"{build} holds no {LAB_DIST} directory.", "The lab build writes the SDK and the image there.", build)
    image = os.path.join(dist, LAB_IMAGE)
    if not os.path.isfile(image) or os.path.islink(image):
        lab_refusal(f"The lab build in {dist} has no {LAB_IMAGE}.", "The image is what the router lab boots.", build)
    image_bytes = os.path.getsize(image)
    if image_bytes == 0:
        lab_refusal(f"The image {image} is empty.", "An empty image cannot boot.", build)
    if image_bytes > IMAGE_BYTES_MAX:
        lab_refusal(
            f"The image {image} is larger than 100 MiB ({image_bytes} bytes).",
            "The lab image stays within 100 MiB, the limit the image recipe holds it to.",
            build,
        )
    record = read_size_record(build, image, image_bytes)
    for name in LAB_NOTICES:
        path = os.path.join(dist, name)
        if not os.path.isfile(path) or os.path.islink(path) or os.path.getsize(path) == 0:
            lab_refusal(
                f"The lab build in {dist} has no {name}.",
                "The image carries GPL and LGPL programs, so it is published only with its licence and notice files and SOURCE.md.",
                build,
            )
    entry = os.path.join(dist, SDK_ENTRY)
    if not os.path.isfile(entry) or os.path.islink(entry):
        lab_refusal(f"The lab build in {dist} has no {SDK_ENTRY}.", "It is the SDK module the homepage imports.", build)
    for name in SDK_WORKER_STARTERS:
        path = os.path.join(dist, name)
        try:
            with open(path, encoding="utf-8") as stream:
                code = stream.read()
        except OSError:
            lab_refusal(f"The lab build in {dist} has no {name}.", "It starts one of the SDK's workers.", build)
        if SDK_WORKER_FILE.search(code):
            lab_refusal(
                f"{path} still starts its worker from a file beside it (new URL(\"./...-entry\")).",
                "A Worker cannot start from a file of the nightly site's origin; build-browser.mjs starts each worker from a Blob stub.",
                build,
            )
    return image, record


def copy_sdk(dist, target, build):
    copy_file(os.path.join(dist, SDK_ENTRY), os.path.join(target, SDK_ENTRY))
    for top in SDK_DIRECTORIES:
        root = os.path.join(dist, top)
        if not os.path.isdir(root) or os.path.islink(root):
            lab_refusal(f"The lab build in {dist} has no {top}/ directory.", "The SDK keeps upstream's layout: web.mjs, web/ and core/.", build)
        for directory, subdirectories, files in os.walk(root):
            relative = os.path.relpath(directory, dist)
            make_directory(os.path.join(target, relative))
            for name in sorted(subdirectories + files):
                path = os.path.join(directory, name)
                if os.path.islink(path) or (name in files and not name.endswith(".mjs")):
                    lab_refusal(
                        f"{path} is not an SDK module.",
                        "The SDK's web/ and core/ hold only the .mjs modules build-browser.mjs writes, and the nightly publishes nothing else from them.",
                        build,
                    )
            subdirectories.sort()
            for name in sorted(files):
                copy_file(os.path.join(directory, name), os.path.join(target, relative, name))


def toolchain_versions():
    versions = {}
    for key, variable, program, argument in LAB_TOOLCHAIN:
        command = os.environ.get(variable, program) if variable else program
        try:
            result = subprocess.run([command, argument], capture_output=True, text=True, check=True)
            version = result.stdout.strip().splitlines()[0].strip()
        except (OSError, subprocess.CalledProcessError, IndexError) as error:
            setting = f"set {variable} to the {program} the build used and " if variable else ""
            refuse(
                f"Could not read the {key} version from {command} {argument}: {error}.",
                "build.json records the toolchain that built the image, so the publication runs where the lab was built.",
                f"Run the publication on the build machine ({setting}run again): python3 {SCRIPT} publish-router-lab <lab build> <site>",
            )
        versions[key] = version
    return versions


def router_lab_index(build):
    directory = html.escape(build["build-directory"])
    toolchain = ", ".join(f"{html.escape(key)} {html.escape(value)}" for key, value in build["toolchain"].items())
    commit = html.escape(build["commit"])
    hero = page_hero(
        "Router lab build",
        "Ze router lab build",
        "The emulator's browser SDK and the Linux image that the router lab on the"
        f' <a href="{WEBSITE_URL}">Ze homepage</a> loads, built together from the <code>main</code> branch of Ze.'
        " It is not a release.",
        up="../",
    )
    return page(
        "Ze router lab build",
        hero,
        '<dl class="nightly-facts">\n'
        f"<dt>Version</dt><dd><code>{html.escape(day_version(build['build-date']))}</code></dd>\n"
        f'<dt>Lab build identity</dt><dd><code class="nightly-hash">{html.escape(build["version"])}</code></dd>\n'
        f"<dt>Build directory</dt><dd><code>{directory}/</code></dd>\n"
        f"<dt>Commit</dt><dd>{commit_link(build['commit'])}</dd>\n"
        f"<dt>Build date</dt><dd>{html.escape(build['build-date'])}</dd>\n"
        f"<dt>Toolchain</dt><dd>{toolchain}</dd>\n"
        "</dl>\n"
        "<h2>Files</h2>\n"
        + files_table(build["files"])
        + f'<p>The same list is in <a href="{BUILD_JSON}">{BUILD_JSON}</a>, and the checksums of every file'
        f' under this directory are in <a href="{CHECKSUMS}">{CHECKSUMS}</a>.</p>\n'
        "<h2>Source</h2>\n"
        "<p>The image carries GPL and LGPL programs. Their sources and the recipes that build the image and the"
        f' SDK are in <a href="{REPOSITORY_URL}/tree/{commit}/third_party/unkernel"><code>third_party/unkernel</code></a>'
        f' of the Ze repository at that commit. <a href="{directory}/SOURCE.md">SOURCE.md</a> describes the build,'
        " and the licence and notice files are in the build directory.</p>\n",
    )


def publish_router_lab(build, site):
    build = os.path.abspath(build)
    site = os.path.abspath(site)
    image, record = check_lab_build(build)
    identity = record[LAB_RECORD_IDENTITY]
    dist = os.path.join(build, LAB_DIST)
    head = git("rev-parse", "HEAD")
    if head.returncode != 0:
        refuse(
            f"Could not read the commit of {REPOSITORY}: {head.stderr.decode().strip()}",
            "build.json names the Ze commit the lab build came from.",
            f"Run the publication from the Ze checkout that built the lab: python3 {SCRIPT} publish-router-lab {build} {site}",
        )
    commit = head.stdout.decode().strip()
    toolchain = toolchain_versions()
    final = os.path.join(site, ROUTER_LAB_PROJECT)
    held = sorted(name for name in os.listdir(final) if os.path.isdir(os.path.join(final, name))) if os.path.isdir(final) else []
    directory = identity[:BUILD_DIRECTORY_DIGITS]
    with project_directory(
        site,
        ROUTER_LAB_PROJECT,
        "It already holds the build directory " + (", ".join(held) or "(none)") + ", and the nightly site holds exactly one lab build.",
        f"Publish into a new site directory: python3 {SCRIPT} publish-router-lab {build} <new site directory>",
    ) as stage:
        target = os.path.join(stage, directory)
        make_directory(target)
        copy_sdk(dist, target, build)
        copy_file(image, os.path.join(target, LAB_IMAGE))
        for name in LAB_NOTICES:
            copy_file(os.path.join(dist, name), os.path.join(target, name))
        if sha256_file(os.path.join(target, LAB_IMAGE)) != record[LAB_RECORD_SHA256]:
            lab_refusal(f"{image} changed while it was copied.", "The published image must be the one its size record describes.", build)
        files = [file_entry(stage, f"{directory}/{name}") for name in regular_files(target)]
        modules = [entry for entry in files if entry["name"].endswith(".mjs")]
        entry_module = f"{directory}/{SDK_ENTRY}"
        built = datetime.datetime.fromtimestamp(os.path.getmtime(image), tz=datetime.timezone.utc)
        lab = {
            "project": ROUTER_LAB_PROJECT,
            "version": identity,
            "build-directory": directory,
            "commit": commit,
            "build-date": built.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "toolchain": toolchain,
            "image": {
                "path": f"{directory}/{LAB_IMAGE}",
                "sha256": record[LAB_RECORD_SHA256],
                "image-bytes": record["imageBytes"],
                "kernel-bytes": record["kernelBytes"],
                "filesystem-bytes": record["filesystemBytes"],
                "base-archive-bytes": record["baseArchiveBytes"],
            },
            "sdk": {
                "bytes": sum(entry["bytes"] for entry in modules),
                "entry": entry_module,
                "modules": [entry["name"] for entry in modules if entry["name"] != entry_module],
            },
            "files": files,
        }
        write_json(os.path.join(stage, BUILD_JSON), lab)
        write_text(os.path.join(stage, INDEX_HTML), router_lab_index(lab))
        write_checksums(stage)
    print(f"Wrote {final}/{directory} for lab build {identity} from commit {commit}.")


# ---------------------------------------------------------------------------
# carry-forward


def fetch(url, stream, limit):
    """Copy a whole response, restarting both the output and hash on retry."""
    request = urllib.request.Request(url, headers={"User-Agent": "ze-nightly-carry-forward"})
    for attempt in range(len(CARRY_RETRY_SECONDS) + 1):
        stream.seek(0)
        stream.truncate()
        digest = hashlib.sha256()
        try:
            with urllib.request.urlopen(request, timeout=CARRY_TIMEOUT_SECONDS) as answer:
                if answer.status != 200:
                    refuse(
                        f"{url} answered HTTP {answer.status}.",
                        "The carry-forward needs the entire file in one response.",
                        f"Check the address: curl -fsSI {url}",
                    )
                # A bounded read can return EOF before Content-Length, even
                # between two complete lines of the checksum list.
                expected = answer.length
                received = 0
                for chunk in iter(lambda: answer.read(1024 * 1024), b""):
                    received += len(chunk)
                    if received > limit:
                        refuse(
                            f"{url} is larger than {limit} bytes.",
                            "The response exceeds the nightly site's download limit.",
                            f"Check the address: curl -fsSI {url}",
                        )
                    stream.write(chunk)
                    digest.update(chunk)
                if expected is not None and received != expected:
                    raise ConnectionError(f"incomplete response ({received} of {expected} bytes)")
                return digest.hexdigest()
        except urllib.error.HTTPError as error:
            error.close()
            if error.code in CARRY_RETRY_STATUS and attempt < len(CARRY_RETRY_SECONDS):
                time.sleep(CARRY_RETRY_SECONDS[attempt])
                continue
            refuse(
                f"{url} answered HTTP {error.code}.",
                "The carry-forward copies a project the live nightly site already serves.",
                f"Open {url} in a browser to check the live site, then run the carry-forward again.",
            )
        except (OSError, http.client.IncompleteRead) as error:
            reason = getattr(error, "reason", error)
            if isinstance(reason, (ConnectionError, TimeoutError, http.client.IncompleteRead)) and attempt < len(CARRY_RETRY_SECONDS):
                time.sleep(CARRY_RETRY_SECONDS[attempt])
                continue
            refuse(
                f"Could not read {url}: {reason}.",
                "The carry-forward copies a project the live nightly site already serves.",
                f"Check the network and the address, then run the carry-forward again: curl -fsSI {url}",
            )


def carry_forward(project, site, base=DEFAULT_BASE_URL):
    site = os.path.abspath(site)
    if not PROJECT_NAME.match(project):
        refuse(
            f"{project!r} is not a project name.",
            "A project is one top-level directory of the nightly site, such as ze or router-lab.",
            f"python3 {SCRIPT} carry-forward ze <site directory>",
        )
    if not base.startswith(("https://", "http://")):
        refuse(
            f"{base!r} is not an http or https address.",
            "The carry-forward reads the live nightly site over HTTP.",
            f"python3 {SCRIPT} carry-forward {project} {site} {DEFAULT_BASE_URL}",
        )
    if not base.endswith("/"):
        base += "/"
    origin = f"{base}{project}/"
    with io.BytesIO() as stream:
        fetch(origin + CHECKSUMS, stream, CARRY_CHECKSUMS_BYTES_MAX)
        listing = stream.getvalue()
    expected = {}
    for line in listing.decode("utf-8", errors="replace").splitlines():
        matched = CHECKSUM_LINE.match(line)
        name = matched.group(2) if matched else ""
        parts = name.split("/")
        if matched is None or name == CHECKSUMS or name in expected or any(part in ("", ".", "..") for part in parts):
            refuse(
                f"{origin}{CHECKSUMS} holds the line {line!r}, which names no file of the project.",
                "Each line is a SHA-256 and a path inside the project directory, as sha256sum writes it.",
                f"Check the live list: curl -fsS {origin}{CHECKSUMS}",
            )
        expected[name] = matched.group(1)
    if not expected:
        refuse(
            f"{origin}{CHECKSUMS} lists no file.",
            "A published project lists every file of its directory.",
            f"Check the live list: curl -fsS {origin}{CHECKSUMS}",
        )
    with project_directory(
        site,
        project,
        "The carry-forward writes a new project directory and never replaces files already in it.",
        f"Carry the project into a new site directory: python3 {SCRIPT} carry-forward {project} <new site directory> {base}",
    ) as stage:
        for name, want in expected.items():
            target = os.path.join(stage, *name.split("/"))
            make_directory(os.path.dirname(target))
            url = origin + urllib.parse.quote(name)
            with open(target, "wb") as stream:
                digest = fetch(url, stream, CARRY_FILE_BYTES_MAX)
            os.chmod(target, 0o644)
            if digest != want:
                refuse(
                    f"{url} has SHA-256 {digest}, and {origin}{CHECKSUMS} lists {want}.",
                    "The carry-forward copies the live files unchanged, so every file must match the live checksums.",
                    "Run the carry-forward again once the live site's deployment has finished.",
                )
        write_bytes(os.path.join(stage, CHECKSUMS), listing)
    print(f"Copied {len(expected)} files of {origin} into {os.path.join(site, project)}.")


# ---------------------------------------------------------------------------
# index


def site_index(site):
    site = os.path.abspath(site)
    projects = []
    ze_build = None
    for name in sorted(os.listdir(site)) if os.path.isdir(site) else ():
        if name.startswith(".") or not os.path.isdir(os.path.join(site, name)):
            continue
        path = os.path.join(site, name, BUILD_JSON)
        try:
            with open(path, encoding="utf-8") as stream:
                build = json.load(stream)
        except (OSError, ValueError) as error:
            refuse(
                f"{path} cannot be read: {error}.",
                "Every project directory of the nightly site carries its build.json, and the index lists each one.",
                f"Publish or carry the project into {site} again: python3 {SCRIPT} carry-forward {name} {site}",
            )
        if not isinstance(build, dict) or build.get("project") != name:
            refuse(
                f"{path} does not name the project {name}.",
                "A project's build.json names the directory it is published in.",
                f"Publish or carry the project into {site} again: python3 {SCRIPT} carry-forward {name} {site}",
            )
        for key in ("version", "commit", "build-date"):
            if not isinstance(build.get(key), str) or not build[key]:
                refuse(
                    f"{path} has no {key}.",
                    "The site index shows each project's version, commit and build date.",
                    f"Publish or carry the project into {site} again: python3 {SCRIPT} carry-forward {name} {site}",
                )
        if name == ZE_PROJECT:
            ze_build = build
        projects.append({
            "project": name,
            "version": build["version"],
            "commit": build["commit"],
            "build-date": build["build-date"],
            "link": f"{name}/",
        })
    if not projects:
        refuse(
            f"{site} holds no project directory.",
            "The site index lists the projects of one deployment, so it is written after every project.",
            f"Publish or carry each project into {site} first: python3 {SCRIPT} carry-forward ze {site}",
        )
    rows = []
    for entry in projects:
        shown_version = project_display_version(entry["project"], entry["version"], entry["build-date"])
        version_title = f' title="Lab build identity: {html.escape(entry["version"])}"' if shown_version != entry["version"] else ""
        rows.append(
            f'<tr><td class="nightly-nowrap"><a href="{html.escape(entry["link"])}">{html.escape(entry["project"])}</a></td>'
            f'<td class="nightly-nowrap"><code{version_title}>{html.escape(shown_version)}</code></td>'
            f'<td class="nightly-nowrap">{commit_link(entry["commit"])}</td>'
            f'<td class="nightly-nowrap">{html.escape(entry["build-date"])}</td></tr>\n'
        )
    download = (
        f'<h2 id="download">Download Ze {html.escape(ze_build["version"])}</h2>\n'
        "<p>Ze runs on Linux, cross-compiled for x86-64 (<code>amd64</code>) and 64-bit ARM (<code>arm64</code>)."
        " Choose the download for the machine Ze will run on. See the"
        f' <a href="{ZE_PROJECT}/#verify-and-install">verify and install steps</a> and'
        f' <a href="{ZE_PROJECT}/{CHECKSUMS}">{CHECKSUMS}</a> on the <a href="{ZE_PROJECT}/">Ze nightly page</a>.</p>\n'
        + ze_download_cards(ze_build.get("files") or (), prefix=f"{ZE_PROJECT}/")
        if ze_build is not None
        else ""
    )
    hero = page_hero(
        "Nightly builds",
        "Ze nightly builds",
        "Development builds of the <code>main</code> branch, rebuilt each night. They are not releases.",
    )
    body = (
        download
        + "<h2>Projects</h2>\n"
        '<div class="nightly-table">\n'
        "<table>\n<thead><tr><th>Project</th><th>Version</th><th>Commit</th><th>Build date</th></tr></thead>\n<tbody>\n"
        + "".join(rows)
        + "</tbody>\n</table>\n</div>\n"
        f'<p>The same list is in <a href="{INDEX_JSON}">{INDEX_JSON}</a>.</p>\n'
    )
    for name, content in ((INDEX_JSON, json.dumps({"projects": projects}, indent=2) + "\n"), (INDEX_HTML, page("Ze nightly builds", hero, body))):
        handle, staged = tempfile.mkstemp(prefix=f".{name}.", dir=site)
        with os.fdopen(handle, "wb") as stream:
            stream.write(content.encode("utf-8"))
        os.chmod(staged, 0o644)
        os.replace(staged, os.path.join(site, name))
    print(f"Wrote {os.path.join(site, INDEX_HTML)} and {INDEX_JSON} for {', '.join(entry['project'] for entry in projects)}.")


# ---------------------------------------------------------------------------
# next-index

# A Ze build is named for its UTC day, YY.WW.D (the ISO year minus 2000, the
# ISO week and the ISO weekday), followed by R, its digit within that day:
# nightly-YY.WW.DR for a nightly, YY.WW.DR for a release
# (docs/contributing/releasing.md, "Release Tagging Rules"). Nightlies and
# releases share the digits of a day, and a new build takes one more than the
# highest digit any build of that day used, so the names of one day follow
# time. The day's first nightly is 0; a release is never 0, since the release
# gate refuses that digit. The nightly site holds only its latest build, so
# the digits a day used are the live nightly's, when it was built that day,
# and the day's release tags.
NIGHTLY_VERSION = re.compile(r"^nightly-([0-9]{2}\.[0-9]{2}\.[1-7])([0-9])(-dirty)?$")
DAY_DIGIT_MAX = 9
DAY_YEAR_MIN = 2000
DAY_YEAR_MAX = 2099
NEXT_INDEX_USAGE = f"python3 {SCRIPT} next-index LIVE_BUILD_JSON ZE_CHECKOUT [YYYY-MM-DD]"
LIVE_VERSION_WHY = "The next nightly takes a digit above the live nightly's when that nightly was built the same UTC day."
LIVE_VERSION_FIX = f"Read the live file, which publish-ze writes: curl -s {DEFAULT_BASE_URL}{ZE_PROJECT}/{BUILD_JSON}"


def build_day(date):
    """The name of a UTC date without its digit, YY.WW.D, as version.DayRelease names it."""
    year, week, weekday = date.isocalendar()
    if year < DAY_YEAR_MIN or year > DAY_YEAR_MAX:
        refuse(
            f"{date.isoformat()} lies in ISO year {year}, which a build name cannot carry.",
            f"A build name holds the ISO year minus 2000 in two digits, so it covers {DAY_YEAR_MIN} to {DAY_YEAR_MAX}.",
            f"Give a date of those years: {NEXT_INDEX_USAGE}",
        )
    return f"{year % 100:02d}.{week:02d}.{weekday}"


def live_nightly_version(live_build):
    """The version of the live ze/build.json, or None when there is no file.

    The nightly workflow removes the file when the site answers 404, which
    means the site holds no Ze build. Any file that is present must name a
    version: a digit read as 0 from a broken file could name a second build
    of the day like the first.
    """
    if not os.path.lexists(live_build):
        return None
    try:
        with open(live_build, encoding="utf-8") as stream:
            build = json.load(stream)
    except (OSError, UnicodeDecodeError, json.JSONDecodeError) as error:
        refuse(f"{live_build} is not a readable Ze build.json: {error}.", LIVE_VERSION_WHY, LIVE_VERSION_FIX)
    version = build.get("version") if isinstance(build, dict) else None
    if not isinstance(version, str):
        refuse(f"{live_build} holds no version string.", LIVE_VERSION_WHY, LIVE_VERSION_FIX)
    return version


def next_index(live_build, checkout, date=None):
    """Print the digit the next nightly of the UTC day takes, 0 to 9."""
    if date is None:
        # The producer names the build from its own start, a few seconds
        # later. When the UTC day changes in between, the digit counted for
        # the day that ended names a build of a day that had no build when
        # this ran: higher than needed, still unique.
        today = datetime.datetime.now(datetime.timezone.utc).date()
    else:
        try:
            today = datetime.datetime.strptime(date, "%Y-%m-%d").date()
        except ValueError:
            refuse(
                f"{date!r} is not a date written YYYY-MM-DD.",
                "next-index counts the builds of that UTC day, or of today without the argument.",
                NEXT_INDEX_USAGE,
            )
    day = build_day(today)
    used = {}
    version = live_nightly_version(live_build)
    if version is not None:
        named = NIGHTLY_VERSION.match(version)
        if named is None:
            refuse(
                f"The version {version!r} in {live_build} is not a nightly name, nightly-YY.WW.DR or nightly-YY.WW.DR-dirty.",
                LIVE_VERSION_WHY,
                LIVE_VERSION_FIX,
            )
        if named.group(1) == day:
            used[int(named.group(2))] = f"the live nightly {version}"
    listed = git("tag", "--list", f"{day}[1-9]", checkout=checkout)
    if listed.returncode != 0:
        refuse(
            f"Could not list the release tags of {checkout}: {listed.stderr.decode().strip()}",
            "The day's release tags hold digits the next nightly must not take again.",
            f"Give the Ze checkout with its tags: git -C {checkout} fetch --tags origin",
        )
    tag = re.compile(re.escape(day) + "([1-9])")
    for name in listed.stdout.decode("utf-8").split():
        released = tag.fullmatch(name)
        if released:
            used[int(released.group(1))] = f"the release tag {name}"
    if used:
        highest = max(used)
        if highest == DAY_DIGIT_MAX:
            refuse(
                f"{today.isoformat()} ({day}) already used digit {DAY_DIGIT_MAX}: {used[highest]}.",
                f"A day names at most ten builds, digits 0 to {DAY_DIGIT_MAX}, and each new build takes one more"
                " than the highest digit the day used, so that the names of one day follow time.",
                "Build again after 00:00 UTC, when the next day starts at digit 0: gh workflow run nightly.yml --repo ze-software/nightly",
            )
        reason = f"its highest digit is {highest}, {used[highest]}"
        digit = highest + 1
    else:
        reason = "it has no build yet"
        digit = 0
    print(f"{today.isoformat()} ({day}): {reason}, so the next nightly takes digit {digit}.", file=sys.stderr)
    print(digit)


COMMANDS = {
    "publish-ze": (publish_ze, 2, 2, "publish-ze PREVIEW_BUNDLE SITE_DIRECTORY"),
    "publish-router-lab": (publish_router_lab, 2, 2, "publish-router-lab LAB_BUILD_DIRECTORY SITE_DIRECTORY"),
    "carry-forward": (carry_forward, 2, 3, "carry-forward PROJECT SITE_DIRECTORY [BASE_URL]"),
    "index": (site_index, 1, 1, "index SITE_DIRECTORY"),
    "next-index": (next_index, 2, 3, "next-index LIVE_BUILD_JSON ZE_CHECKOUT [YYYY-MM-DD]"),
}


def main(argv):
    command = COMMANDS.get(argv[1]) if len(argv) > 1 else None
    if command is None or not command[1] <= len(argv) - 2 <= command[2]:
        usages = [command[3]] if command else [entry[3] for entry in COMMANDS.values()]
        for usage in usages:
            print(f"Usage: python3 {SCRIPT} {usage}", file=sys.stderr)
        return 2
    try:
        command[0](*argv[2:])
    except Refusal as refusal:
        print(refusal, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
