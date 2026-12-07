// Design: docs/architecture/core-design.md -- native Bash hook policy
// Related: bash.go -- bashRootBuild, the guard that renders this judgment
// Related: gobuild_text.go -- text fallback and go test -c / -o judgment
// Related: readerline.go -- readerWalk, the walk of the parsed line whose builds this judges
// Related: readers.go -- readerCommand, the readers a judged build line may hold
package hookruntime

import (
	"errors"
	"go/build"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// goBuildOutcome is what bashRootBuild decides about the `go build` and
// compiling `go test` calls of one line.
type goBuildOutcome int

const (
	// goBuildUnspecified is the zero value, which no judgment answers.
	goBuildUnspecified goBuildOutcome = iota
	// goBuildAllowed is a line whose every `go build` and compiling `go test`
	// writes nothing outside bin/ and tmp/session/<id>/bin/, or compiles
	// `go build` packages that produce no binary.
	goBuildAllowed
	// goBuildWholeTree is a build of every package of the module, or, on the
	// text path (goBuildText) where the line does not parse, of any `...`
	// pattern, which the text cannot tell from the module's whole tree. The
	// no-whole-tree rule forbids it whatever its output.
	goBuildWholeTree
	// goBuildBinary is a `go build` that writes its result outside bin/ and
	// tmp/session/<id>/bin/, or one whose packages or output the hook cannot
	// place.
	goBuildBinary
	// goBuildTestBinary is a `go test -c` or `go test -o` that writes its
	// test binary outside bin/ and tmp/session/<id>/bin/, or whose output the
	// hook cannot place.
	goBuildTestBinary
	// goBuildToolchain is a line judged by its text (goBuildText) that names
	// -toolexec, -overlay or -modfile, which make the go command run or read
	// what the line names, whatever its -o says.
	goBuildToolchain
)

// goCommandKind names which Go subcommand a build-guard candidate invokes.
type goCommandKind int

const (
	goCommandUnspecified goCommandKind = iota
	goCommandBuild
	goCommandTest
)

// goBuildToolchainFlag matches a -toolexec, -overlay or -modfile flag in a
// line's text, with one dash or two, joined to its value by `=` or spaced,
// and after `=` or a quote, so inside a GOFLAGS assignment too. `-mod=` is
// another flag and does not match.
var goBuildToolchainFlag = regexp.MustCompile(`(?:^|[\s='"])--?(toolexec|overlay|modfile)(?:[\s='"]|$)`)

// goBuildToolchainEffect says what each flag goBuildToolchainFlag matches
// makes the toolchain run or read.
var goBuildToolchainEffect = map[string]string{
	"toolexec": "makes the go command run the program it names for every compile and link step",
	"overlay":  "makes the go command read the files its JSON file names in place of the sources the hook reads",
	"modfile":  "makes the go command read the module file it names in place of go.mod",
}

// goBuildWalkMax bounds how many directories one `/...` pattern visits. A
// pattern that reaches more without finding two packages is refused, so the
// hook's cost per call stays bounded whatever the pattern names.
const goBuildWalkMax = 2048

// goBuildTextWholeTree is the text judgment's whole-tree build: a `go build`
// followed, within the same command text, by a `...` pattern.
var goBuildTextWholeTree = regexp.MustCompile(`go\s+build\s[^;&|\n]*\.{3}`)

// Go build/test flag names shared between the value-flag table and the parsers.
const (
	goFlagModfile  = "-modfile"
	goFlagOverlay  = "-overlay"
	goFlagTags     = "-tags"
	goFlagToolexec = "-toolexec"
)

// goBuildValueFlags are the go build flags whose value is the next word when
// no `=` joins it to the flag.
var goBuildValueFlags = map[string]bool{
	"-C": true, "-asmflags": true, "-buildmode": true, "-compiler": true,
	"-covermode": true, "-coverpkg": true, "-gccgoflags": true, "-gcflags": true,
	"-installsuffix": true, "-ldflags": true, "-mod": true, goFlagModfile: true,
	"-o": true, goFlagOverlay: true, "-p": true, "-pgo": true, "-pkgdir": true,
	goFlagTags: true, goFlagToolexec: true,
}

// buildCheckout is what one hook call reads of the checkout once: its root,
// the root with every symbolic link resolved, and the module path its go.mod
// declares, "" when that cannot be read, which resolves no import path.
type buildCheckout struct {
	root     string
	physical string
	module   string
}

// goBuildArgs is what one `go build` names.
type goBuildArgs struct {
	output    string
	hasOutput bool
	// directory is the -C value, the directory the build runs in, relative to
	// the shell's working directory.
	directory string
	tags      []string
	packages  []string
	// cwd is the shell's logical working directory when the build runs ($PWD,
	// which the go command reads relative packages from): the checkout root,
	// or the directory a literal cd earlier on the line moved to, and "" when
	// the hook cannot tell.
	cwd string
	// physical is cwd with every symbolic link resolved, the directory the
	// kernel resolves a relative -o and -C from, and "" when cwd is.
	physical string
	// moved reports a cd earlier on the line.
	moved bool
	// textJudged reports a flag that hands the go command a program to run
	// (-toolexec) or a file that replaces what the hook reads (-overlay,
	// -modfile), so the line is judged by its text (goBuildText), which
	// refuses a line that names one of the three whatever its -o
	// (spec-agent-economy-6-shell-parser AC-34). A flag that reaches the
	// build only through the hook's own GOFLAGS is not in the line's text,
	// so there the text verdict is the one the -o path decides. The parse
	// only declines to lift that verdict for a flag whose effect it cannot
	// read.
	textJudged bool
}

// parseGoBuild reads the arguments after `go build`. A flag spelled with two
// dashes is the same flag, as the go command reads it.
func parseGoBuild(arguments []string) goBuildArgs {
	var args goBuildArgs
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		if argument == "--" {
			args.packages = append(args.packages, arguments[index+1:]...)
			break
		}
		if !strings.HasPrefix(argument, "-") {
			args.packages = append(args.packages, argument)
			continue
		}
		name, value, joined := strings.Cut(strings.TrimPrefix(argument, "-"), "=")
		name = "-" + strings.TrimPrefix(name, "-")
		if !joined && goBuildValueFlags[name] && index+1 < len(arguments) {
			index++
			value = arguments[index]
		}
		switch name {
		case "-o":
			args.output, args.hasOutput = value, true
		case "-C":
			args.directory = value
		case goFlagTags:
			args.tags = strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
		case goFlagToolexec, goFlagOverlay, goFlagModfile:
			args.textJudged = true
		}
	}
	return args
}

// goFlags answers the flags GOFLAGS sets for a build: the hook's own
// environment first, then an assignment on the command line before the build,
// which the go command reads in the same way. Each is a space-separated list
// of `-flag=value` words.
func goFlags(before []string) []string {
	flags := strings.Fields(os.Getenv("GOFLAGS"))
	for _, word := range before {
		if value, found := strings.CutPrefix(word, "GOFLAGS="); found {
			flags = append(flags, strings.Fields(value)...)
		}
	}
	return flags
}

// binOutput reports whether a path relative to the checkout root is under
// bin/ or under a session's own bin/ directory.
func binOutput(output string) bool {
	clean := filepath.ToSlash(filepath.Clean(output))
	if clean == "bin" || strings.HasPrefix(clean, "bin/") {
		return true
	}
	return sessionBinPath.MatchString(clean)
}

// insideCheckout answers a directory relative to the checkout root, and false
// when it lies outside, compared by path as the go command reads it: a
// symbolic link such as /proc/self/cwd is outside.
func insideCheckout(root, path string) (string, bool) {
	relative, err := filepath.Rel(root, filepath.Clean(path))
	if err != nil {
		return "", false
	}
	if relative == ".." || strings.HasPrefix(relative, "../") {
		return "", false
	}
	return relative, true
}

// goBuildBase answers the directory a build's relative packages resolve from:
// the shell's logical working directory, which the go command reads from
// $PWD, or, when the build names -C, the directory the go command changes to,
// which it then reads physically (goBuildDirectory). It answers false when
// the hook cannot tell.
func goBuildBase(args goBuildArgs) (string, bool) {
	if args.directory != "" {
		return goBuildDirectory(args)
	}
	if args.cwd == "" {
		return "", false
	}
	return args.cwd, true
}

// goBuildOutputBase answers the directory the kernel resolves a relative -o
// from: the physical working directory, or the -C directory.
func goBuildOutputBase(args goBuildArgs) (string, bool) {
	if args.directory != "" {
		return goBuildDirectory(args)
	}
	if args.physical == "" {
		return "", false
	}
	return args.physical, true
}

// goBuildDirectory answers the -C directory with every symbolic link
// resolved: the go command changes to it with chdir, which the kernel
// resolves from the physical working directory.
func goBuildDirectory(args goBuildArgs) (string, bool) {
	base := args.physical
	if filepath.IsAbs(args.directory) {
		base = "/"
	}
	if base == "" {
		return "", false
	}
	return physicalPath(base, args.directory, true)
}

// expandedPathCharacters are the characters a shell expands in a path, so a
// path holding one is not the path the go command receives.
const expandedPathCharacters = "$`*?[~{"

// outputInBin reports whether the -o value resolves to the checkout's bin/ or
// a session bin/ directory, from the directory the build runs in, and whether
// it could be resolved at all. The path is resolved as the kernel resolves
// it, every symbolic link followed, both as typed and cleaned, because the
// go command may clean it before it writes: a `link/..` then climbs from the
// link's target in one reading and not in the other, and both must land in
// bin/. The checkout root is compared with its links resolved too.
func outputInBin(checkout buildCheckout, args goBuildArgs) (inBin, resolved bool) {
	if strings.ContainsAny(args.output, expandedPathCharacters) {
		return false, false
	}
	base := "/"
	if !filepath.IsAbs(args.output) {
		var ok bool
		base, ok = goBuildOutputBase(args)
		if !ok {
			return false, false
		}
	}
	for _, output := range []string{args.output, filepath.Clean(args.output)} {
		target, ok := physicalPath(base, output, false)
		if !ok {
			return false, false
		}
		relative, inside := insideCheckout(checkout.physical, target)
		if !inside {
			return false, true
		}
		if !binOutput(relative) {
			return false, true
		}
	}
	return true, true
}

// physicalPath answers the path a name reaches from base as the kernel
// resolves it: every symbolic link it meets is followed, so a `..` after a
// link climbs from the link's target. A component that does not exist yet is
// joined as written, because the go command creates it as a directory, and a
// `..` after it climbs back out of it. existing requires every component to
// exist. It answers false when a component cannot be read, is a link that
// cannot be resolved, or is missing where existing asks. The loop is bounded
// by the components of name.
func physicalPath(base, name string, existing bool) (string, bool) {
	resolved := filepath.Clean(base)
	missing := false
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, part)
		if missing {
			resolved = next
			continue
		}
		info, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) && !existing {
			missing, resolved = true, next
			continue
		}
		if err != nil {
			return "", false
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			resolved = next
			continue
		}
		target, err := filepath.EvalSymlinks(next)
		if err != nil {
			return "", false
		}
		resolved = target
	}
	return resolved, true
}

// wholeTreePattern reports whether a package pattern names every package of
// the module: `./...`, `...` or `all`, or a `/...` pattern whose directory,
// cleaned, is the module root, by import path or by path.
func wholeTreePattern(checkout buildCheckout, args goBuildArgs, pattern string) bool {
	if oneOf(pattern, "./...", "...", "all") {
		return true
	}
	base, recursive := strings.CutSuffix(pattern, "/...")
	if !recursive {
		return false
	}
	dir, ok := goBuildPackageDir(checkout, args, recursiveBase(base))
	if !ok {
		return false
	}
	return dir == filepath.Clean(checkout.root)
}

// recursiveBase answers the directory part of a `/...` pattern: `//...`
// leaves "", which names the filesystem root.
func recursiveBase(base string) string {
	if base == "" {
		return "/"
	}
	return base
}

// goBuildPackage is one package a build names, with the directory it resolves
// to and whether it is a main package.
type goBuildPackage struct {
	name string
	dir  string
	main bool
}

// judgeGoBuild decides what one `go build` writes, and the advice its refusal
// carries. The go command writes a binary only for a single main package: a
// single non-main package and several packages are compiled and discarded
// ("go help build"), so those pass. Everything the hook cannot place is
// judged as a build that could write a binary, because a guard that cannot
// see what it builds must not clear it: a pattern or a package it cannot
// resolve to a directory of the checkout, an output it cannot resolve, a
// build that resolves no package at all, and a build after a cd with no
// output under bin/.
func judgeGoBuild(checkout buildCheckout, args goBuildArgs) (goBuildOutcome, string) {
	for _, pattern := range args.packages {
		if wholeTreePattern(checkout, args, pattern) {
			return goBuildWholeTree, adviceLine("`"+pattern+"` compiles every package of the module, which is the release check's job, never a session's.") +
				adviceLine("Use: ./le repo changed scope print both, then go build only the packages it names")
		}
		base, recursive := strings.CutSuffix(pattern, "/...")
		if !recursive {
			continue
		}
		if _, ok := goBuildPackageDir(checkout, args, recursiveBase(base)); !ok {
			return goBuildBinary, adviceLine("`"+pattern+"` names no package directory under the checkout, so the hook cannot tell what it compiles.") +
				adviceLine("Use: name the packages from the checkout root: go build ./internal/<area>/...")
		}
	}
	use := adviceLine("Use: " + strings.TrimSpace("go build -o bin/"+outputName(checkout, args)+" "+strings.Join(args.packages, " ")))
	if args.hasOutput {
		inBin, resolved := outputInBin(checkout, args)
		if inBin {
			return goBuildAllowed, ""
		}
		if !resolved {
			return goBuildBinary, adviceLine("-o "+args.output+" cannot be resolved: it holds a character the shell expands, a link the hook cannot resolve, or it is relative to a directory a cd moved to that the hook cannot follow.") +
				adviceLine("Use: run it from the checkout root, or name the directory with -C: go build -C <dir> -o <path to bin/> <packages>")
		}
		return goBuildBinary, adviceLine("-o "+args.output+" writes the result outside the checkout's bin/.") + use
	}
	if args.moved {
		return goBuildBinary, adviceLine("It runs after a cd, so the hook cannot tell which directory its packages are in.") +
			adviceLine("Use: run it from the checkout root, or name the directory with -C: go build -C <dir> <packages>")
	}
	if len(args.packages) == 0 {
		return goBuildBinary, adviceLine("It names no package, so it builds the current directory into it.") +
			adviceLine("Use: go build -o bin/<name> ./cmd/<name> for a binary, or name the packages to compile: go build ./internal/<area>/")
	}
	packages, unresolved := goBuildPackages(checkout, args)
	if unresolved != "" {
		return goBuildBinary, adviceLine(unresolved+", so the hook cannot tell whether it builds a binary.") + use
	}
	if len(packages) == 0 {
		return goBuildBinary, adviceLine("No Go file of "+strings.Join(args.packages, " ")+" is built under its tags, so the hook cannot tell what it writes.") +
			adviceLine("Use: name the tags the packages need: go build -tags <tags> "+strings.Join(args.packages, " "))
	}
	if len(packages) != 1 {
		return goBuildAllowed, ""
	}
	if !packages[0].main {
		return goBuildAllowed, ""
	}
	return goBuildBinary, adviceLine(packages[0].name+" is a main package, so the binary lands in the working directory.") +
		adviceLine("Use: go build -o bin/"+filepath.Base(packages[0].dir)+" "+packages[0].name)
}

// adviceLine renders one line of a build refusal's advice.
func adviceLine(text string) string {
	return "  " + red + "→" + reset + " " + text + "\n"
}

// outputName answers the binary name the advice puts under bin/: the last
// element of the one package named, or the placeholder when there are several.
func outputName(checkout buildCheckout, args goBuildArgs) string {
	if len(args.packages) != 1 {
		return "<name>"
	}
	if dir, ok := goBuildPackageDir(checkout, args, args.packages[0]); ok {
		return filepath.Base(dir)
	}
	return filepath.Base(args.packages[0])
}

// goBuildPackageLimit is how many packages goBuildPackages reads before it
// stops: two already mean the go command writes nothing.
const goBuildPackageLimit = 2

// goBuildPackages answers the packages the build names, at most
// goBuildPackageLimit, or the reason one cannot be resolved. A directory
// that belongs to a module nested below the checkout root is not resolved,
// and neither is a `/...` pattern under the checkout's tmp/, where scratch Go
// files collect: a walk never reads there, from its start directory either.
func goBuildPackages(checkout buildCheckout, args goBuildArgs) ([]goBuildPackage, string) {
	reader := packageReader{checkout: checkout, args: args, context: build.Default, seen: map[string]bool{}}
	reader.context.BuildTags = args.tags
	scratch := filepath.Join(checkout.root, "tmp")
	for _, pattern := range args.packages {
		base, recursive := strings.CutSuffix(pattern, "/...")
		if recursive {
			base = recursiveBase(base)
		}
		dir, ok := goBuildPackageDir(checkout, args, base)
		if !ok {
			return nil, "`" + pattern + "` names no package directory under the checkout"
		}
		if strings.Contains(base, "...") {
			return nil, "`" + pattern + "` is a pattern the hook does not expand"
		}
		if _, under := insideCheckout(scratch, dir); under && recursive {
			// A walk never reads the scratch tree, from its start either.
			return nil, "`" + pattern + "` is under tmp/, where scratch Go files collect"
		}
		if nestedModule(checkout.root, dir) {
			return nil, "`" + pattern + "` belongs to a module nested below the checkout root"
		}
		if !recursive {
			if problem := reader.add(dir, pattern); problem != "" {
				return nil, problem
			}
			continue
		}
		if problem := reader.walk(dir, pattern); problem != "" {
			return nil, problem
		}
		if len(reader.packages) == goBuildPackageLimit {
			break
		}
	}
	return reader.packages, ""
}

// nestedModule reports whether a directory inside the checkout, or one of its
// parents below the root, holds a go.mod of its own. The walk up is bounded by
// the directory's depth below the root.
func nestedModule(root, dir string) bool {
	root = filepath.Clean(root)
	for current := filepath.Clean(dir); current != root; current = filepath.Dir(current) {
		if holdsGoMod(current) {
			return true
		}
		if filepath.Dir(current) == current {
			return false
		}
	}
	return false
}

// holdsGoMod reports whether a directory holds a go.mod file.
func holdsGoMod(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

// packageReader collects the packages of one build, under its tags.
type packageReader struct {
	checkout buildCheckout
	args     goBuildArgs
	context  build.Context
	seen     map[string]bool
	packages []goBuildPackage
	// visited counts the directories walk has read, bounded by goBuildWalkMax.
	visited int
}

// add reads one directory as a package. A directory with no Go file the tags
// select is no package, and the go command compiles nothing there.
func (reader *packageReader) add(dir, name string) string {
	if len(reader.packages) == goBuildPackageLimit {
		return ""
	}
	if reader.seen[dir] {
		return ""
	}
	found, err := reader.context.ImportDir(dir, 0)
	if _, none := errors.AsType[*build.NoGoError](err); none {
		return ""
	}
	if err != nil {
		return "`" + name + "` could not be read as a package: " + err.Error()
	}
	reader.seen[dir] = true
	reader.packages = append(reader.packages, goBuildPackage{name: name, dir: dir, main: found.IsCommand()})
	return ""
}

// walk reads the directories a `/...` pattern reaches below dir, the way the
// go command walks them, and stops once goBuildPackageLimit packages are
// found. It skips testdata, vendor, every directory whose name starts with
// `.` or `_`, a directory that holds its own go.mod (another module, which
// the go command does not enter either), and the checkout's tmp/. It refuses
// a walk that visits more than goBuildWalkMax directories.
func (reader *packageReader) walk(dir, pattern string) string {
	problem := ""
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if path != dir && reader.skips(path, entry.Name()) {
			return filepath.SkipDir
		}
		reader.visited++
		if reader.visited > goBuildWalkMax {
			problem = "`" + pattern + "` reaches more than " + strconv.Itoa(goBuildWalkMax) + " directories before two packages"
			return filepath.SkipAll
		}
		problem = reader.add(path, packageName(reader.checkout, reader.args, path))
		if problem != "" {
			return filepath.SkipAll
		}
		if len(reader.packages) == goBuildPackageLimit {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "`" + pattern + "` could not be walked: " + err.Error()
	}
	return problem
}

// skips reports whether a `/...` pattern leaves a directory out.
func (reader *packageReader) skips(path, name string) bool {
	if anyPrefix(name, ".", "_") {
		return true
	}
	if oneOf(name, testdataDir, "vendor") {
		return true
	}
	if filepath.Clean(path) == filepath.Join(reader.checkout.root, "tmp") {
		return true
	}
	return holdsGoMod(path)
}

// packageName answers a walked package directory as the relative path a
// caller types, `./cmd/ze`. dir is anchored under checkout.root; when the
// build named -C, base is physical (goBuildDirectory), so dir is shifted onto
// checkout.physical before computing the relative path.
func packageName(checkout buildCheckout, args goBuildArgs, dir string) string {
	base, ok := goBuildBase(args)
	if !ok {
		return dir
	}
	target := dir
	if args.directory != "" {
		if checkout.physical == "" {
			return dir
		}
		relative, inside := insideCheckout(checkout.root, dir)
		if !inside {
			return dir
		}
		target = filepath.Join(checkout.physical, relative)
	}
	relative, err := filepath.Rel(base, target)
	if err != nil {
		return dir
	}
	return "./" + filepath.ToSlash(relative)
}

// goBuildPackageDir resolves one package argument to its directory under
// checkout.root: a relative or absolute path, or an import path inside the
// checkout's module. When -C is set, a relative package resolves from the
// physical -C directory (goBuildDirectory), is verified inside
// checkout.physical, and is re-anchored under checkout.root so every
// downstream checkout-root check (whole-tree, tmp/, nested modules) compares
// against one root even when checkout.root passes through a symbolic link.
// It answers false for anything else, a standard-library package and a word
// holding an unexpanded variable included, for a path outside the checkout,
// for a relative path when the hook cannot tell the directory it is relative
// to, and for a path that is not a directory.
func goBuildPackageDir(checkout buildCheckout, args goBuildArgs, pkg string) (string, bool) {
	var dir string
	physical := false
	switch {
	case pkg == "." || pkg == ".." || anyPrefix(pkg, "./", "../"):
		base, ok := goBuildBase(args)
		if !ok {
			return "", false
		}
		dir = filepath.Join(base, pkg)
		physical = args.directory != ""
	case filepath.IsAbs(pkg):
		dir = filepath.Clean(pkg)
	default:
		if checkout.module == "" {
			return "", false
		}
		if pkg == checkout.module {
			dir = checkout.root
			break
		}
		relative, inside := strings.CutPrefix(pkg, checkout.module+"/")
		if !inside {
			return "", false
		}
		dir = filepath.Join(checkout.root, filepath.FromSlash(relative))
	}
	root := checkout.root
	if physical {
		if checkout.root == "" {
			return "", false
		}
		if checkout.physical == "" {
			return "", false
		}
		root = checkout.physical
	}
	relative, inside := insideCheckout(root, dir)
	if !inside {
		return "", false
	}
	if physical {
		dir = filepath.Join(checkout.root, relative)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", false
	}
	return filepath.Clean(dir), info.IsDir()
}

// modulePath answers the module path the checkout's go.mod declares, and ""
// when it cannot be read, which resolves no import path.
func modulePath(root string) string {
	body, err := os.ReadFile(filepath.Join(root, "go.mod")) //nolint:gosec // the go.mod of the checkout root the hook judges
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(body), "\n") {
		if module, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
			return strings.Trim(strings.TrimSpace(module), `"`)
		}
	}
	return ""
}

// goBuildLine judges every `go build` a line runs. Its text judgment
// (goBuildText) is the verdict, and the words are read instead only on a
// reader+build line: one that parses (parse, the call's one parse), whose
// every node the reader-line walk admits (readerWalk), and whose every simple
// command is a reader its judge admits (readerAdmit) or a build at the top
// level of the line, so nothing but the builds can run a build, and each one
// is judged by its arguments. A build is a command whose assignments are only
// GOFLAGS (goBuildAt) and whose words open with `go build`; its arguments are
// the parsed words, so a redirection, wherever it is written, is never one of
// them. The text judgment stays the verdict for every other line: one that
// does not parse; one holding a shell, a launcher (`time`, `env`, `xargs`),
// an interpreter or any command the reader set does not hold, which may run
// a build its quotes hide; a build inside a construct, behind another
// assignment, with a word the shell expands, or with a -toolexec, -overlay or
// -modfile flag (goBuildArgs), which the text judgment then refuses when the
// line's text names it; and a line with a redirection that writes a file,
// because a reader could write the package the hook reads before the build
// compiles it, or the configuration a later reader runs. A literal cd moves
// the directory relative packages and outputs resolve from when it holds for
// what follows (lineCommand.persists); any other cd leaves it unknown.
// identity is the caller's own identity line, which the line may start with
// (AC-14). A panic inside the walk answers the text judgment (review I4);
// readGoBuildLine is the walk without the recover.
func goBuildLine(root, command string, parse commandParse, identity string) (outcome goBuildOutcome, refusal string) {
	defer func() {
		if recover() != nil {
			outcome, refusal = goBuildText(command)
		}
	}()
	return readGoBuildLine(root, command, parse, identity)
}

// readGoBuildLine is goBuildLine without its recover.
func readGoBuildLine(root, command string, parse commandParse, identity string) (goBuildOutcome, string) {
	if !deletionLineReadable(command, parse) {
		return goBuildText(command)
	}
	statements, outside := afterIdentityLine(command, parse.file.Stmts, identity)
	if outside != "" {
		return goBuildText(command)
	}
	// expandedKind marks a build or compiling test whose -o value the shell
	// expands, which stops the walk where the command stands, as the loop over
	// the commands did before the parse: a command outside the readers before
	// it keeps the text verdict, and a file write is judged after the builds.
	expandedKind := goCommandUnspecified
	admit := func(candidate lineCommand) string {
		if readerAdmit(candidate) == "" {
			return ""
		}
		if candidate.nested {
			return "a command inside a construct"
		}
		words, expands := buildWords(candidate)
		at, kind := goCommandAt(words)
		if kind == goCommandUnspecified {
			return "a command outside the reader set"
		}
		// A word the shell expands (`$_`, `GOFLAGS=$X`, a glob) is not the
		// text the hook reads: it may carry a -toolexec flag or another
		// package, so the build is judged by its text. An -o value the shell
		// expands can leave bin/ (`bin/$X` with X holding `../`), so it is
		// refused outright.
		if outputExpands(kind, words[at+2:], expands[at+2:]) {
			expandedKind = kind
			return "an -o value the shell expands"
		}
		if slices.Contains(expands, true) {
			return "a build word the shell expands"
		}
		return ""
	}
	walk := readerWalk{source: command, admit: admit, recordWrites: true}
	if outside := walk.statements(statements, readerPlace{leftmost: true}); outside != "" {
		switch expandedKind {
		case goCommandBuild:
			return goBuildBinary, strings.TrimSuffix(adviceLine("The -o path holds a word the shell expands, so the hook cannot tell whether the binary lands under bin/.")+
				adviceLine("Use: go build -o bin/<name> ./cmd/<name>, with a literal name"), "\n")
		case goCommandTest:
			return goBuildTestBinary, strings.TrimSuffix(adviceLine("The -o path holds a word the shell expands, so the hook cannot tell whether the test binary lands under bin/.")+
				adviceLine("Use: go test -c -o bin/<name>.test ./<pkg>, with a literal name")+
				adviceLine("Or:  go test -c -o tmp/session/<id>/bin/<name>.test ./<pkg>"), "\n")
		case goCommandUnspecified:
		}
		return goBuildText(command)
	}
	if walk.wrote {
		return goBuildText(command)
	}
	builds := 0
	for _, candidate := range walk.line.commands {
		if readerAdmit(candidate) != "" {
			builds++
		}
	}
	if builds == 0 {
		return goBuildAllowed, ""
	}
	physicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return goBuildBinary, strings.TrimSuffix(adviceLine("The checkout root cannot be resolved ("+err.Error()+"), so the hook cannot tell where the build writes.")+
			adviceLine("Use: go build -o bin/<name> ./cmd/<name>, from the checkout root"), "\n")
	}
	checkout := buildCheckout{root: root, physical: physicalRoot, module: modulePath(root)}
	cwd, physical, moved := filepath.Clean(root), physicalRoot, false
	for _, candidate := range walk.line.commands {
		if candidate.words[0] == "cd" {
			moved = true
			if !candidate.persists {
				cwd, physical = "", ""
				continue
			}
			cwd, physical = cdTarget(cwd, candidate.words[1:], candidate.expands[1:])
			continue
		}
		if readerAdmit(candidate) == "" {
			continue
		}
		words, _ := buildWords(candidate)
		at, kind := goCommandAt(words)
		switch kind {
		case goCommandUnspecified:
			continue
		case goCommandBuild:
			args := parseGoBuild(append(goFlags(words[:at]), words[at+2:]...))
			if args.textJudged {
				return goBuildText(command)
			}
			args.cwd, args.physical, args.moved = cwd, physical, moved
			outcome, advice := judgeGoBuild(checkout, args)
			if outcome != goBuildAllowed {
				return outcome, strings.TrimSuffix(advice, "\n")
			}
		case goCommandTest:
			args, compile := parseGoTest(append(goFlags(words[:at]), words[at+2:]...))
			if !compile && !args.hasOutput {
				continue
			}
			if args.textJudged {
				return goBuildText(command)
			}
			args.cwd, args.physical, args.moved = cwd, physical, moved
			outcome, advice := judgeGoTest(checkout, args)
			if outcome != goBuildAllowed {
				return outcome, strings.TrimSuffix(advice, "\n")
			}
		}
	}
	return goBuildAllowed, ""
}

// buildWords answers a command's assignments in front, each as `NAME=value`
// with its value read by readWord, then its words, with whether the shell
// expands each, parallel: the words goCommandAt, parseGoBuild and parseGoTest
// read.
func buildWords(command lineCommand) ([]string, []bool) {
	words := slices.Concat(command.assigns, command.words)
	expands := slices.Concat(command.assignsExpand, command.expands)
	return words, expands
}

// outputExpands reports whether a build or test command's -o value, given as
// the next word or joined with `=`, one dash or two, holds a word the shell
// expands. Flag scanning stops at `--`, and at `-args` / `--args` for
// `go test`, where remaining words belong to the test binary itself. Values of
// other value-taking flags are skipped so a pattern such as `-run -o` is not
// mistaken for `-o`.
func outputExpands(kind goCommandKind, words []string, expands []bool) bool {
	for index := 0; index < len(words); index++ {
		word := words[index]
		if word == "--" {
			return false
		}
		if kind == goCommandTest && oneOf(word, "-args", "--args") {
			return false
		}
		if !strings.HasPrefix(word, "-") {
			continue
		}
		if word == "-" {
			continue
		}
		name, _, joined := strings.Cut(strings.TrimPrefix(word, "-"), "=")
		name = "-" + strings.TrimPrefix(name, "-")
		if joined {
			if name == "-o" && expands[index] {
				return true
			}
			continue
		}
		if !goCommandTakesValue(kind, name) {
			continue
		}
		if index+1 >= len(words) {
			continue
		}
		index++
		if name == "-o" && expands[index] {
			return true
		}
	}
	return false
}

// goCommandTakesValue reports whether a normalized single-dash flag consumes
// the next argument for the given Go subcommand.
func goCommandTakesValue(kind goCommandKind, name string) bool {
	switch kind {
	case goCommandBuild:
		return goBuildValueFlags[name]
	case goCommandTest:
		return goTestTakesValue(name)
	case goCommandUnspecified:
		return false
	}
	return false
}

// goCommandAt answers where `go build` or `go test` opens a command's words,
// after any leading GOFLAGS assignments, and goCommandUnspecified when the
// command is neither. Any other assignment makes the command unrecognized, so
// its line is judged by its text: a variable can name a program the go command
// runs (CC, CXX, GOTOOLCHAIN) or change which files a package holds (GOOS,
// GOARCH, CGO_ENABLED, GOEXPERIMENT), and the hook reads the packages under
// none of them.
func goCommandAt(words []string) (int, goCommandKind) {
	at := 0
	for at < len(words) && shellAssignment(words[at]) {
		if !strings.HasPrefix(words[at], "GOFLAGS=") {
			return 0, goCommandUnspecified
		}
		at++
	}
	if at+1 >= len(words) {
		return 0, goCommandUnspecified
	}
	if filepath.Base(words[at]) != "go" {
		return 0, goCommandUnspecified
	}
	switch words[at+1] {
	case "build":
		return at, goCommandBuild
	case "test":
		return at, goCommandTest
	}
	return 0, goCommandUnspecified
}

// shellAssignment reports whether a word is a `NAME=value` assignment, which
// the shell reads as an environment setting for the command that follows.
func shellAssignment(word string) bool {
	name, _, found := strings.Cut(word, "=")
	if !found || name == "" {
		return false
	}
	for index, character := range name {
		if character == '_' || ('A' <= character && character <= 'Z') || ('a' <= character && character <= 'z') {
			continue
		}
		if index != 0 && '0' <= character && character <= '9' {
			continue
		}
		return false
	}
	return true
}

// searchPermission is the access(2) mode bit that asks whether a directory
// can be entered (X_OK).
const searchPermission = 0x1

// cdTarget answers the logical and the physical directory a cd moves to from
// the logical directory cwd, and "" for both when the hook cannot tell: an
// unknown cwd, a CDPATH in the environment, no operand or several, `cd -`,
// `cd -P` (which resolves links before it reads `..`), an operand the shell
// expands, and a target that is not a directory the shell can enter, where
// the cd fails and the shell stays where it was. A cd is logical by default:
// it joins the operand to $PWD and cleans `..` as text, and the physical
// directory is that path with its links resolved.
func cdTarget(cwd string, arguments []string, expands []bool) (string, string) {
	if cwd == "" {
		return "", ""
	}
	if os.Getenv("CDPATH") != "" {
		return "", ""
	}
	operands := make([]string, 0, 1)
	for index, argument := range arguments {
		if expands[index] {
			return "", ""
		}
		if oneOf(argument, "-L", "-e", "-@", "--") {
			continue
		}
		operands = append(operands, argument)
	}
	if len(operands) != 1 {
		return "", ""
	}
	target := operands[0]
	if strings.HasPrefix(target, "-") {
		return "", ""
	}
	if strings.ContainsAny(target, expandedPathCharacters+"\\") {
		return "", ""
	}
	logical := target
	if !filepath.IsAbs(logical) {
		logical = filepath.Join(cwd, logical)
	}
	physical, err := filepath.EvalSymlinks(logical)
	if err != nil {
		return "", ""
	}
	info, err := os.Stat(physical)
	if err != nil {
		return "", ""
	}
	if !info.IsDir() {
		return "", ""
	}
	if syscall.Access(physical, searchPermission) != nil {
		return "", ""
	}
	return logical, physical
}
