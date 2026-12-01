# Browser terminal renderer

The website's interactive Ze console uses xterm.js 6.0.0 to interpret terminal
output and addon-fit 0.11.0 to size the console to its container. The site serves
the ES modules, CSS and both MIT licences from `website/assets/vendor/xterm/`.

Both releases come from commit `f447274f430fd22513f6adbf9862d19524471c04`.
The archive here contains the upstream `src/`, `typings/`, `css/` and
`addons/addon-fit/` directories, plus the root licence, package manifest,
package lock and `bin/esbuild.mjs`. The TypeScript includes the browser's
terminal parser, renderer and the Microsoft VS Code components used by the
renderer. The upstream commit tarball had SHA-256
`82337f91a9df63998d89ba906389d5152a2e8278b558ea72c5dec25ec93a591e`.
[Upstream release](https://github.com/xtermjs/xterm.js/releases/tag/6.0.0)

The checked-in ES modules originate from the published packages' `lib/` files.
Ze omits the trailing source-map URL when serving them. The package archives
matched the registry's SHA-512 integrity values.

| Package | SHA-512 in base64 |
| --- | --- |
| [@xterm/xterm 6.0.0](https://registry.npmjs.org/@xterm/xterm/6.0.0) | `TQwDdQGtwwDt+2cgKDLn0IRaSxYu1tSUjgKarSDkUM0ZNiSRXFpjxEsvc/Zgc5kq5omJ+V0a8/kIM2WD3sMOYg==` |
| [@xterm/addon-fit 0.11.0](https://registry.npmjs.org/@xterm/addon-fit/0.11.0) | `jYcgT6xtVYhnhgxh3QgYDnnNMYTcf8ElbxxFzX0IZo+vabQqSPAjC3c1wJrKB5E19VwQei89QCiZZP86DCPF7g==` |

## Rebuild offline

Run the following from the Ze checkout with Bash, GNU tar, xz, the GNU
coreutils, sed and esbuild 0.25.2 installed. Set `ESBUILD` if the executable
is outside `PATH`. The build reads the source archive and verifies its SHA-256
before compiling both modules. The last command compares all five rebuilt
files with the copies the website serves.

```sh
xterm_output=$(mktemp -d)
bash third_party/xterm/build.sh "$xterm_output"
diff -qr website/assets/vendor/xterm "$xterm_output"
```
