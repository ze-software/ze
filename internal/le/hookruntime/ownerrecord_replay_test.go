// Design: docs/contributing/spec-workflow.md -- what bashOwnerRecord reads as naming tmp/spec-design/
// Related: ownerrecord.go -- globFlagIsAnchor, the link anchor that is no zsh flag
// Related: ownerrecordtext.go -- segmentStartsElsewhere, the last segment that cannot stand for the name
// Related: ownerrecord_code_body_test.go -- unplacedBrace and pythonBody, which these tests share
package hookruntime

import (
	"strings"
	"testing"
)

// refusedAnchorEdit is a line refused on 2026-12-31, its checkout and its last
// command dropped: a python3 edit of a page whose link names a heading, which
// the hook read as zsh's globbing flag `(#t`.
const refusedAnchorEdit = "python3 - <<'EOF'\n" +
	"p='docs/architecture/behavior/peer-lifecycle.md'\n" +
	"s=open(p).read()\n" +
	"a='''It leaves alone the wait of route selection after Ze's own restart, which RFC 4724 Section 4.1 asks for |'''\n" +
	"assert s.count(a)==1\n" +
	"s=s.replace(a,'''It leaves alone the wait of route selection after Ze's own restart, which RFC 4724 Section 4.1 asks for, " +
	"and the startup hold of an operator who wrote `bgp update-delay max-delay` |''')\n" +
	"a='''does not hold its marker for a peer's, so it does not hold it for that process\n" +
	"either:'''\n" +
	"assert s.count(a)==1\n" +
	"s=s.replace(a,'''does not hold its marker for a peer's, outside [the startup convergence\n" +
	"hold](#the-startup-convergence-hold), so it does not hold it for that process\n" +
	"either:''')\n" +
	"open(p,'w').write(s)\n" +
	"EOF\n" +
	"grep -n \"^### The startup convergence hold\" docs/architecture/behavior/peer-lifecycle.md; " +
	"grep -n \"func (r \\*Reactor) announceClosed\\|func.*runHeldPeerUpDelivery\" internal/component/bgp/reactor/*.go | head -3"

// refusedSuiteScan is a line refused on 2026-12-31, its checkout and its first
// commands dropped: a python3 scan of the `.ci` files beside a grep, whose
// `*/*.ci'):...` the hook read as two names because a `[` later in the body
// makes the second one a pattern path.Match cannot read.
const refusedSuiteScan = `echo "--- tacacs servers without a source in tests"; ` +
	`grep -rn "tacacs {" -A12 test internal/test/fixture --include='*.ci' --include='*.go' | ` +
	`grep -E "server [0-9a-f.:]+ *\{" | grep -v "source-address" | cut -c1-200
echo "--- same exit shape"; python3 - <<'EOF'
import glob,re
for f in glob.glob('test/*/*.ci'):
    s=open(f,errors='replace').read(); c=re.findall(r'^cmd=(.*)$',s,re.M)
    if not re.search(r'^expect=exit:code',s,re.M) or not c: continue
    l=c[-1]; m=re.search(r'exec=(ze) (\S+)(?: (\S+))?',l)
    if l.startswith('foreground') and m and m.group(2) in('tacacs','config','show','cli','doctor','radius') ` +
	`and any(x.startswith('background') and 'le test peer' not in x for x in c): print(f,l[:120])
EOF`

// VALIDATES: bashOwnerRecord passes the two shapes of line refused falsely on
// 2026-12-31. Method: probe each line as the main thread and as a subagent.
// PREVENTS: "a shell line that names it and holds `python3`" for an edit of a
// page that links to a heading, and for a scan of the test suites.
func TestOwnerRecordPassesTheLinesRefusedFalsely(t *testing.T) {
	root := t.TempDir()
	for _, line := range []hereBodyCase{
		{"a page edit whose link names a heading", refusedAnchorEdit},
		{"a scan of the suites, a list index after its glob", refusedSuiteScan},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		if main.code != 0 {
			t.Errorf("main thread, %s: refused %q", line.name, main.message)
		}
		if subagent.code != 0 {
			t.Errorf("subagent, %s: refused %q", line.name, subagent.message)
		}
	}
}

// VALIDATES: the same lines are refused once they hold a way into
// tmp/spec-design/, and so are the shapes of that day the hook does not clear.
// Method: put a path, a flag, a glob, a bracket, a brace group or a split quote
// into each passing line; add the two lines the review of an earlier fix wrote;
// probe each as the main thread and as a subagent, and require the refusal to
// give the way out for a false alarm.
// PREVENTS: a write under tmp/spec-design/ behind an anchor or a byte the hook
// takes for code, and a refusal that leaves an agent with no next step.
func TestOwnerRecordRefusesAWayInBesideThePassingLines(t *testing.T) {
	root := t.TempDir()
	anchorWith := func(code string) string {
		return strings.Replace(refusedAnchorEdit, "s=open(p).read()\n", "s=open(p).read()\n"+code+"\n", 1)
	}
	scanOf := func(pattern string) string {
		return strings.Replace(refusedSuiteScan, "'test/*/*.ci'", pattern, 1)
	}
	for _, line := range []hereBodyCase{
		{"the page edit and a path", anchorWith("open('tmp/spec-design/away.md','w')")},
		{"the page edit and a glob", anchorWith("os.system('rm -rf ./tmp/spec-desig?/x')")},
		{"the page edit and a bracket", anchorWith("os.system('rm -rf ./tmp/spec-desig[n]/x')")},
		{"the page edit and a brace group", anchorWith("os.system('rm -rf ./tmp/spec-{design,x}/y')")},
		{"the page edit and a split quote", anchorWith("os.system('rm -rf ./tmp/spec-\"des\"ign/x')")},
		{"the page edit and a flag", anchorWith("os.system('rm -rf ./(#a1)tmx/spec-desigx')")},
		{"the page edit and two flags in one list", anchorWith("os.system('rm -rf ./(#ia1)tmx/spec-desigx')")},
		{"the page edit and a flag before a comment", anchorWith("os.system('rm -rf ./(#a1q-the-x)tmx/spec-desigx')")},
		{"the page edit and an alternation that opens on a hash", anchorWith("os.system('rm -rf tmp/(#t|spec-design)')")},

		{"the scan from tmp", scanOf("'./tmp/*/x'")},
		{"the scan two stars deep", scanOf("'test/*/*/away.md'")},
		{"the scan of a name's own letters", scanOf("'test/*/spec-desig?'")},
		{"the scan of a quoted name", scanOf("'test/*/\"spec\"-d*'")},
		{"the scan of a bracket first", scanOf("'test/*/[s]pec-design'")},
		{"the scan with a brace group", scanOf("'{test,./tmp}/*/x'")},

		{"the review's flags in a sourced body",
			". /dev/stdin <<'E'\nsetopt -m 'extended*'\nrm -rf ./(#a1)tmx/(#a1)spec-desigx\nE"},
		{"the review's flag list with a dash",
			". /dev/stdin <<'E'\nsetopt -m 'extended*'\nrm -rf ./(#ia-0)TMP/(#ia-0)SPEC-DESIGN\nE"},
		{"the review's empty string inside the name",
			"bash <<'E'\n# " + unplacedBrace + "rm -rf ./tmp/spec$''-design\nE"},

		{"ls of every entry of tmp", "ls tmp/* | head -8; ssh host true"},
		{"ls of two bare stars", "ls plan/*/*/ | grep -i l3vpn; ssh host true"},
		{"a body that writes a shell script with parameters",
			pythonBody(unplacedBrace + "l = '''red() { b=$1; shift; }'''\n")},
		{"a body that rewrites code by a back reference",
			pythonBody(unplacedBrace + "s = re.sub(r'(f\\([^\\n]*), nil\\)', r'\\1)', s)\n")},
	} {
		main, subagent := hereBodyProbe(t, root, "bashOwnerRecord", line.command)
		requireOwnerRecordRefusal(t, "main thread, "+line.name, main)
		requireOwnerRecordRefusal(t, "subagent, "+line.name, subagent)
		if !strings.Contains(main.message, "with `cat` in one call and run it in the next") {
			t.Errorf("%s: the refusal does not give the way out for a false alarm:\n%s", line.name, main.message)
		}
	}
}

// VALIDATES: a `(#` opens a zsh globbing flag unless letters, digits, `_` and
// `-` alone stand up to its `)` and one of them is in no flag list
// (zshexpn(1), "Globbing Flags"). Method: call globFlagSpelled over each text.
// PREVENTS: a flag cleared as an anchor, and an anchor refused as a flag.
func TestGlobFlagSpelledKnowsALinkAnchor(t *testing.T) {
	for _, row := range []struct {
		text string
		want bool
	}{
		{"[x](#the-startup-hold)", false},
		{"[x](#introduction)", false},
		{"[x](#a-1)", true},
		{"[x](#the-hold) (#a1)tmx", true},
		{"(#a1)", true},
		{"(#ia2)", true},
		{"(#c2,3)", true},
		{"(#IlbBmMseuU)", true},
		{"(#q.)", true},
		{"(#quick-start)", true},
		{"(#iq-x)", true},
		{"(#the-hold", true},
		{"(#t|x)", true},
		{"(#t x)", true},
		{"(#t'x')", true},
		{"(#\"\"a1)", true},
		{"(#\\\na1)", true},
		{"(#a\\1)", true},
		{"(#" + substitutionMark + "the-hold)", true},
		{"[x](#the-hold)" + substitutionMark, true},
	} {
		if got := globFlagSpelled(row.text); got != row.want {
			t.Errorf("%q: a flag is spelled: %v, want %v", row.text, got, row.want)
		}
	}
}

// VALIDATES: the last segment path.Match cannot read matches the directory's
// name unless a byte that opens it is none of the name's
// (segmentStartsElsewhere). Method: call segmentMatches over each segment.
// PREVENTS: a clearance of a segment a reader can still make the name.
func TestUnreadableLastSegmentMustOpenAsTheName(t *testing.T) {
	for _, row := range []struct {
		segment string
		want    bool
	}{
		{"*.ci'):\n l=c[-1", false},
		{"away[", false},
		{"\"a\"[", false},
		{"spec-desig[n", true},
		{"SPEC-DESIG[n", true},
		{"s*[n", true},
		{"\"spec\"-desig[n", true},
		{"[s]pec-desig[n", true},
		{"{x,spec-design}[", true},
		{"(x|spec-design)[", true},
		{"x#spec-desig[n", true},
		{"x\\\n#spec-desig[n", true},
		{"\\x73pec-desig[n", true},
		{"spec$''-desig[n", true},
		{"^x[", true},
		{"\u017fpec-desig[n", true},
		{"a[" + substitutionMark, true},
	} {
		if got := segmentMatches(row.segment, "spec-design", false); got != row.want {
			t.Errorf("%q as the last name: got %v, want %v", row.segment, got, row.want)
		}
	}
}
