// Design: website/AI.md -- a drawn page is its own markup, style and script around computed parts
// Related: drawn.go renders the page this file computes.
// Related: activityhistory.go names the published copy of the size history the page script reads.
// Related: activity.go draws the calendar a talk deck embeds, from its own reading of the commits.
package site

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/repo/objects"
	reporewrite "github.com/ze-software/ze/internal/le/repo/rewrite"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
)

// The published activity page: its name in drawnPages, its directory in the
// artifact, and its route.
const (
	activityName      = "activity"
	activityDirectory = "project/activity"
	activityRoute     = "/" + activityDirectory + "/"
)

// activityCommits is the series that counts commits.
const activityCommits = "commits"

// activityPart is an index into activityParts. The page script reads the parts
// by the same numbers.
type activityPart int

const (
	activityZe activityPart = iota
	activityTests
	activityLe
	activityWebsite
	activityDocs
	activityPlans
	// The parts from here on are what others wrote.
	activityOthers
	activityRFC
	activityPartCount
)

// activityParts holds the name of each part and what it is.
var activityParts = [activityPartCount][2]string{
	activityZe:      {"Ze", "The router itself: the code that runs on it."},
	activityTests:   {"Tests", "Everything that proves the rest works, the tests of le and of the website included."},
	activityLe:      {"le", "Our own tool. It runs the tests, checks the code and guides the AI agents. It is not in the router."},
	activityWebsite: {"Website", "This site, and the program that builds it."},
	activityDocs:    {"Documentation", "Guides, architecture, and our notes on each RFC."},
	activityPlans:   {"Plans", "What we still want to build, what we learned, and the rules for AI agents."},
	activityOthers:  {"Code from others", "Go modules and programs we keep a copy of, so that a build needs nothing from the Internet."},
	activityRFC:     {"RFC texts", "The standards themselves, as published. We read them; we did not write them."},
}

// activityPlace is a part of the repository and a group inside that part.
type activityPlace struct {
	part  activityPart
	group string
}

type activityRule struct {
	activityPlace
	paths *regexp.Regexp
}

func activityPaths(part activityPart, group, pattern string) activityRule {
	return activityRule{activityPlace{part, group}, regexp.MustCompile(pattern)}
}

// activityRules places a path by the first row that matches it. A day is
// measured as it was, so an old home stands beside the new one.
var activityRules = []activityRule{
	activityPaths(activityDocs, "Records of RFC requirements and their tests", `^standards/reference/README`),
	activityPaths(activityRFC, "RFC texts", `^standards/rfc/full/|^rfc/(full/|rfc\d+[^/]*\.txt$|[^/]*\.txt$)|^docs/rfc/.*\.txt$`),
	activityPaths(activityRFC, "Drafts, guidance and other standards", `^standards/(reference/|rfc/drafts/|rfc/declined/texts/|[a-z]+/full/)|^reference/|^rfc/(drafts/|reference/|declined/texts/)`),
	// Tests, wherever they are.
	activityPaths(activityTests, "Unit tests of the website program", `^internal/le/site/(.*_test\.go$|.*testdata/)`),
	activityPaths(activityTests, "Unit tests of le", `^(internal/le|letools|cmd/le|scripts|tools)/(.*_test\.go$|.*testdata/|.*_test\.py$|.*test_[^/]*\.py$)`),
	activityPaths(activityTests, "Tests against other routers", `^test/(interop|exabgp|integration)`),
	activityPaths(activityTests, "Tests of the running program", `^(test|qa)/|\.(ci|et|wb)$`),
	activityPaths(activityTests, "Test programs and fixtures", `^internal/((test|chaos|perf)/|testutil)|^cmd/ze-(test|chaos|perf|analy[sz]e)`),
	activityPaths(activityTests, "Unit tests of Ze", `_test\.go$|(^|/)testdata/`),
	// The website.
	activityPaths(activityWebsite, "Program that builds it", `^internal/le/site/|^scripts/(website|site)`),
	activityPaths(activityWebsite, "Terminal demos", `^demos/`),
	activityPaths(activityWebsite, "News and update reports", `^website/changes/`),
	activityPaths(activityWebsite, "Data", `^website/data/`),
	activityPaths(activityWebsite, "Styles and scripts", `^website/assets/`),
	activityPaths(activityWebsite, "Pages", `^(website|pages)/`),
	// le and what surrounds it.
	activityPaths(activityLe, "Labs with other routers", `^internal/le/interoplab/`),
	activityPaths(activityLe, "Test runners", `^internal/le/(test|verify|gaterun|chaos|perf|mock|lab|population|heavytool)/`),
	activityPaths(activityLe, "RFC checks", `^internal/le/(rfc|standards)/`),
	activityPaths(activityLe, "Documentation checks", `^internal/le/(doc|derived|weekly|data|feature)/`),
	activityPaths(activityLe, "Hooks and helpers for the AI agents", `^internal/le/(hookruntime|ai|session|scratch|worktree)/|^\.claude/hooks/.*\.(sh|py)$`),
	activityPaths(activityLe, "Code and design checks", `^internal/le/(arch|go|cli|yang|config|plugin|web|repo|deps|vendorpatch|linuxlimit|textrepr)/`),
	activityPaths(activityLe, "Plans and commits", `^internal/le/(spec|commit|push|github|job|rollback|runlog)/`),
	activityPaths(activityLe, "Builds and machines", `^internal/le/`),
	activityPaths(activityLe, "Older scripts", `^(scripts|letools|tools|hack|research|cmd/le|mk)/|^Makefile$|\.mk$`),
	activityPaths(activityLe, "Project settings", `^(\.github|\.golangci|\.agents)/|^\.[^/]+$|^(le|launcher-lib|ze|zem|zem-demo|tools\.go|go\.(mod|sum)|dependency-ledger\.txt|feature-(gates\.txt|tags)|LICENSE|NOTICE)$`),
	// Words.
	activityPaths(activityPlans, "Plans still to do", `^plan/(release|post-release|spec-[^/]*$|proposals|handover)`),
	activityPaths(activityPlans, "Lessons and records", `^(docs/)?plan/|^(handover|parked)/`),
	activityPaths(activityPlans, "Rules for AI agents", `^(ai|\.claude)/|^(AGENTS|CLAUDE|GEMINI)\.md$`),
	activityPaths(activityDocs, "RFC summaries", `^(standards/[a-z]+|rfc)/(short|declined/short)/`),
	activityPaths(activityDocs, "Records of RFC requirements and their tests", `^(standards|rfc)/`),
	activityPaths(activityDocs, "Architecture", `^docs/architecture/`),
	activityPaths(activityDocs, "User guides", `^(docs/(guide|features)|features|examples)/|^docs/[^/]*$`),
	activityPaths(activityDocs, "Notes for contributors, and research", `^docs/`),
	activityPaths(activityDocs, "User guides", `^[^/]*\.md$`),
	// Ze itself is everything left, so these rows only sort it.
	activityPaths(activityZe, "Generated code", `(_templ|\.pb)\.go$`),
	activityPaths(activityZe, "BGP", `^internal/(core/(bgp|rib)/|component/(bgp|bfd|gtsm|policy)|bgp|reactor|rib|exabgp|plugins?/(bgp|exabgp|irr|addressgroup|flowspec|as112|bfd|mrt)|component/resolve|analy[sz]e|mrt)|^pkg/bgp|^internal/plugin/(rib|gr|rs|rr)`),
	activityPaths(activityZe, "OSPF, IS-IS, MPLS and other routing", `^internal/(plugins/(ospf|isis|ldp|rsvpte|static|connected|fib|vrrp|redistribute|routingtable|kernel|policyroute|local|networkinstance)|component/(mpls|sysrib|rib))`),
	activityPaths(activityZe, "Broadband, tunnels and VPN", `^internal/component/(l2tp|ike|radius|tacacs|aaa|pki|ppp)`),
	activityPaths(activityZe, "Interfaces, firewall and traffic", `^internal/(component|plugins)/(iface|firewall|traffic|vpp|mtu|sysctl|kernelcap|cos|copp|ddos|flowexport|anomaly|coldplug|host/|host$)`),
	activityPaths(activityZe, "Services: DNS, DHCP, time, containers", `^internal/plugins/(container|ntp|dhcp|dnsresolver|geodns|tftp|imageserver|provision)`),
	activityPaths(activityZe, "Web, API and monitoring", `^internal/component/(web|lg|api|mcp|gnmi|telemetry|ai|aihelp|managed|support|doctor|hub)|^(api|pkg/fleet)/`),
	activityPaths(activityZe, "Command line and configuration", `^internal/(component/(config|cli|command|cmd|ssh|authz)|yang|config|plugins/(init|completion|help|[a-z]+-cmd|config-cli|env|connect/|explain|passwd|thanks|skills|diag|debug|log|signal|meta))|^cmd/|^yang/`),
	activityPaths(activityZe, "Plugin system and small plugins", `^internal/(component/)?plugins?/|^pkg/|^internal/ipc`),
	activityPaths(activityZe, "Appliance and Linux kernel", `^internal/(appliance|install)/|^(deploy|gokrazy|appliance)/`),
}

// activityPlaceOf answers where a path belongs. What counts as third-party is
// the rule of the size history and of MeasureCommittedActivity, never a
// second one.
func activityPlaceOf(path string) activityPlace {
	if reporewrite.ThirdPartyPath(path) {
		if strings.HasPrefix(path, "vendor/") {
			return activityPlace{activityOthers, "Go modules"}
		}
		if strings.HasPrefix(path, "gokrazy/tools/vendor/") {
			return activityPlace{activityOthers, "Go modules"}
		}
		return activityPlace{activityOthers, "Copied programs and libraries"}
	}
	for _, rule := range activityRules {
		if rule.paths.MatchString(path) {
			return rule.activityPlace
		}
	}
	return activityPlace{activityZe, "Shared core"}
}

// activityCounts is one count for each part.
type activityCounts [activityPartCount]int

func (counts activityCounts) sum(parts func(activityPart) bool) int {
	total := 0
	for part, count := range counts {
		if parts(activityPart(part)) {
			total += count
		}
	}
	return total
}

func (part activityPart) ours() bool       { return part < activityOthers }
func (part activityPart) firstParty() bool { return part != activityOthers }
func (part activityPart) every() bool      { return true }

// activityLogDay is one day of the calendar, by the UTC day of the author.
type activityLogDay struct {
	Commits int `json:"commits"`
	// Touched counts the commits that changed each part.
	Touched activityCounts `json:"touched"`
	Added   activityCounts `json:"added"`
	Removed activityCounts `json:"removed"`
}

// activityChange is the lines added and removed from the first commit up to one
// commit. The difference is what the tree of that commit holds.
type activityChange struct{ added, removed activityCounts }

// activityLog is one reading of the whole commit history.
type activityLog struct {
	days    map[sitehistory.Date]*activityLogDay
	changes map[string]activityChange
	places  map[string]activityPlace
	// end closes the calendar. A later commit still counts in changes.
	end time.Time
	// lines counts the lines of blobs, for the few files that turned between
	// text and binary. Git prints no count for those.
	lines func(ids []string) (map[string]int, error)
}

func newActivityLog(end time.Time, lines func([]string) (map[string]int, error)) *activityLog {
	return &activityLog{days: map[sitehistory.Date]*activityLogDay{}, changes: map[string]activityChange{},
		places: map[string]activityPlace{}, end: end, lines: lines}
}

// activityCommit is the commit being read.
type activityCommit struct {
	id string
	// day is nil for a commit after the calendar's end.
	day *activityLogDay
	// merge says the lines are those a merge brought in, which the calendar
	// has already counted in the commits it merged.
	merge   bool
	change  activityChange
	touched [activityPartCount]bool
	files   map[string][]string
}

// activityReadLog reads the history of head in one pass of git log. That pass
// is the slow part of the page, because git compares every file every commit
// changed.
func activityReadLog(ctx context.Context, repository, head string, end time.Time) (*activityLog, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "--no-replace-objects", "-c", "core.quotePath=false", "-c", "log.showSignature=false", //nolint:gosec // fixed git verb over a resolved commit
		"-C", repository, "log", "--topo-order", "--reverse", "--no-renames", "--no-textconv", "--raw", "--numstat", "--no-abbrev",
		"--diff-merges=first-parent", "--format=@%H %at %ct %P", head, "--")
	var complaint bytes.Buffer
	command.Stderr = &complaint
	output, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	log := newActivityLog(end, func(ids []string) (map[string]int, error) { return activityBlobLines(ctx, repository, ids) })
	readErr := log.read(output)
	if readErr != nil {
		// git blocks on a pipe nobody reads, so it is stopped before the wait.
		cancel()
	}
	exitErr := command.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if exitErr != nil {
		return nil, fmt.Errorf("git log of %s: %w: %s", head, exitErr, strings.TrimSpace(complaint.String()))
	}
	return log, nil
}

// read takes the output of git log: a line for the commit, a raw line for each
// file it changed, then a numstat line for each of the same files.
func (log *activityLog) read(output io.Reader) error {
	scanner := bufio.NewScanner(output)
	scanner.Buffer(nil, 1<<20)
	var commit *activityCommit
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if line[0] == '@' {
			log.close(commit)
			next, err := log.open(line)
			if err != nil {
				return err
			}
			commit = next
			continue
		}
		if commit == nil {
			return fmt.Errorf("git log printed %q before any commit", line)
		}
		if line[0] == ':' {
			meta, path, _ := strings.Cut(line[1:], "\t")
			commit.files[path] = strings.Fields(meta)
			continue
		}
		if err := log.count(commit, line); err != nil {
			return fmt.Errorf("commit %s: %w", commit.id, err)
		}
	}
	log.close(commit)
	return scanner.Err()
}

func (log *activityLog) open(line string) (*activityCommit, error) {
	fields := strings.Fields(line[1:])
	if len(fields) < 3 {
		return nil, fmt.Errorf("git log printed the commit line %q", line)
	}
	authored, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("the author time of commit %s: %w", fields[0], err)
	}
	committed, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("the commit time of commit %s: %w", fields[0], err)
	}
	parents := fields[3:]
	commit := &activityCommit{id: fields[0], merge: len(parents) > 1, files: map[string][]string{}}
	if len(parents) > 0 {
		change, known := log.changes[parents[0]]
		if !known {
			return nil, fmt.Errorf("git log printed commit %s before its parent %s", commit.id, parents[0])
		}
		commit.change = change
	}
	if !time.Unix(committed, 0).Before(log.end) {
		return commit, nil
	}
	date := sitehistory.DateOf(time.Unix(authored, 0))
	if log.days[date] == nil {
		log.days[date] = &activityLogDay{}
	}
	commit.day = log.days[date]
	commit.day.Commits++
	return commit, nil
}

func (log *activityLog) close(commit *activityCommit) {
	if commit == nil {
		return
	}
	log.changes[commit.id] = commit.change
}

// count takes one numstat line of a commit. The calendar counts what git
// prints, as MeasureCommittedActivity does. The size counts regular files only,
// as the size history does, so a symbolic link has no lines there.
func (log *activityLog) count(commit *activityCommit, line string) error {
	fields := strings.SplitN(line, "\t", 3)
	if len(fields) != 3 {
		return fmt.Errorf("git log printed %q, which is no count of lines", line)
	}
	path := fields[2]
	file := commit.files[path]
	if len(file) != 5 {
		return fmt.Errorf("git log counts the lines of %s and does not say what changed", path)
	}
	place, known := log.places[path]
	if !known {
		place = activityPlaceOf(path)
		log.places[path] = place
	}
	part := place.part
	calendar := commit.day != nil && !commit.merge
	if calendar && !commit.touched[part] {
		commit.touched[part] = true
		commit.day.Touched[part]++
	}

	oldMode, newMode, oldID, newID := file[0], file[1], file[2], file[3]
	var added, removed int
	if fields[0] == "-" {
		if file[4] != "M" {
			return nil // a binary file that came or went
		}
		lines, err := log.lines([]string{oldID, newID})
		if err != nil {
			return err
		}
		added, removed = lines[newID], lines[oldID]
	} else {
		var err error
		if added, err = strconv.Atoi(fields[0]); err != nil {
			return fmt.Errorf("the lines added to %s: %w", path, err)
		}
		if removed, err = strconv.Atoi(fields[1]); err != nil {
			return fmt.Errorf("the lines removed from %s: %w", path, err)
		}
		if calendar {
			commit.day.Added[part] += added
			commit.day.Removed[part] += removed
		}
	}
	if activityRegular(newMode) {
		commit.change.added[part] += added
	}
	if activityRegular(oldMode) {
		commit.change.removed[part] += removed
	}
	return nil
}

func activityRegular(mode string) bool { return mode == "100644" || mode == "100755" }

// activityBlobLines counts the lines of blobs by the rule of the size history:
// a binary file has none, and an unfinished last line is a line.
func activityBlobLines(ctx context.Context, repository string, ids []string) (map[string]int, error) {
	unique := slices.Compact(slices.Sorted(slices.Values(ids)))
	lines := make(map[string]int, len(unique))
	err := objects.Stream(ctx, repository, unique, func(id string, blob []byte) error {
		if bytes.IndexByte(blob[:min(len(blob), 8000)], 0) >= 0 {
			lines[id] = 0
			return nil
		}
		lines[id] = bytes.Count(blob, []byte{'\n'})
		if len(blob) > 0 && blob[len(blob)-1] != '\n' {
			lines[id]++
		}
		return nil
	})
	return lines, err
}

// agrees refuses a log whose totals are not those of MeasureCommittedActivity,
// which reads the same commits on its own.
func (log *activityLog) agrees(window *reporewrite.ActivityWindow) error {
	start, end := sitehistory.DateOf(window.Start), sitehistory.DateOf(window.End)
	var commits, active, peak int
	var added, removed activityCounts
	for date, day := range log.days {
		if date.Compare(start) < 0 {
			continue
		}
		if date.Compare(end) > 0 {
			continue
		}
		commits += day.Commits
		active++
		peak = max(peak, day.Commits)
		for part := range added {
			added[part] += day.Added[part]
			removed[part] += day.Removed[part]
		}
	}
	for _, figure := range []struct {
		name      string
		got, want int
	}{
		{activityCommits, commits, window.Commits.Total},
		{"days with a commit", active, window.Commits.ActiveDays},
		{"commits on the busiest day", peak, window.Commits.Peak},
		{"lines added", added.sum(activityPart.firstParty), window.Lines.Total},
		{"lines removed", removed.sum(activityPart.firstParty), window.Deleted.Total},
		{"lines added to the code from others", added[activityOthers], window.ThirdPartyLines.Total},
		{"lines removed from the code from others", removed[activityOthers], window.ThirdPartyDeleted.Total},
	} {
		if figure.got != figure.want {
			return fmt.Errorf("the log split into parts counts %d %s, and the measured calendar counts %d", figure.got, figure.name, figure.want)
		}
	}
	return nil
}

// activityMeasure reads the measured calendar and the log that splits it into
// parts, side by side. A session may commit between the two readings, and
// their totals then differ, so the pair is read again.
func activityMeasure(ctx context.Context, repository string) (*reporewrite.ActivityWindow, *activityLog, error) {
	today := buildClock()
	year, month, day := today.Date()
	end := time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC)
	var disagreement error
	for range 3 {
		head, err := objects.Resolve(ctx, repository, "HEAD")
		if err != nil {
			return nil, nil, err
		}
		var window reporewrite.ActivityWindow
		var log *activityLog
		err = inParallel(2, func(index int) error {
			var err error
			if index == 0 {
				window, err = reporewrite.MeasureCommittedActivity(repository, reporewrite.ActivityDaysDefault, today)
				return err
			}
			log, err = activityReadLog(ctx, repository, head, end)
			return err
		})
		if err != nil {
			return nil, nil, err
		}
		if disagreement = log.agrees(&window); disagreement == nil {
			return &window, log, nil
		}
		after, err := objects.Resolve(ctx, repository, "HEAD")
		if err != nil {
			return nil, nil, err
		}
		if after == head {
			return nil, nil, disagreement
		}
	}
	return nil, nil, fmt.Errorf("a commit landed during each of three readings of the history, so run the build again: %w", disagreement)
}

// activityDay is what each part held on one recorded day: its lines, and the
// lines added and removed since the recorded day before.
type activityDay struct {
	Date  sitehistory.Date          `json:"date"`
	Parts [activityPartCount][3]int `json:"parts"`
}

// sizes splits each recorded day of the size history into parts. The parts of a
// day must add up to the total the history holds for it.
func (log *activityLog) sizes(days []sitehistory.DayRecord) ([]activityDay, error) {
	sizes := make([]activityDay, len(days))
	var before activityChange
	for index := range days {
		day := &days[index]
		change, known := log.changes[day.Commit]
		if !known {
			return nil, opererr.New("the size history measured "+day.Date.String()+" at commit "+day.Commit+", which is not in the history of HEAD",
				"the page splits the size of each recorded day by the commits that lead to it",
				"git fetch --unshallow in a shallow clone, or ./le site history update all after a rewrite of the history")
		}
		sizes[index].Date = day.Date
		held, published := 0, 0
		for part := range change.added {
			lines := change.added[part] - change.removed[part]
			held += lines
			sizes[index].Parts[part] = [3]int{lines, change.added[part] - before.added[part], change.removed[part] - before.removed[part]}
		}
		for _, section := range day.Sections {
			published += activityInt(section.Lines)
		}
		if held != published {
			return nil, fmt.Errorf("on %s the parts hold %d lines, and %s says %d", day.Date, held, sitehistory.HistoryFile, published)
		}
		before = change
	}
	return sizes, nil
}

func activityInt(count uint64) int {
	return int(count) //nolint:gosec // the history reader bounds every count at 2^48
}

// activityHolding is what one part holds on the newest recorded day.
type activityHolding struct {
	Files  int             `json:"files"`
	Groups []activityGroup `json:"groups"`
}

// activityGroup is one box of the map. Where names the directories that hold
// most of its lines.
type activityGroup struct {
	Name  string   `json:"name"`
	Lines int      `json:"lines"`
	Where []string `json:"where"`
}

// activityInside sorts the files of one recorded day into groups. It counts
// them again, so it refuses a day whose sections it does not find as recorded.
func activityInside(ctx context.Context, repository string, day *sitehistory.DayRecord) (*[activityPartCount]activityHolding, error) {
	entries, err := objects.List(ctx, repository, day.Commit)
	if err != nil {
		return nil, err
	}
	entries = slices.DeleteFunc(entries, func(entry objects.Entry) bool { return !entry.Regular() })
	ids := make([]string, len(entries))
	for index := range entries {
		ids[index] = entries[index].ID
	}
	lines, err := activityBlobLines(ctx, repository, ids)
	if err != nil {
		return nil, err
	}

	var holdings [activityPartCount]activityHolding
	groups := map[activityPlace]map[string]int{}
	sections := map[string]sitehistory.SectionValues{}
	for index := range entries {
		path, count := entries[index].Path, lines[entries[index].ID]
		place := activityPlaceOf(path)
		holdings[place.part].Files++
		if groups[place] == nil {
			groups[place] = map[string]int{}
		}
		groups[place][activityDirectoryOf(path)] += count
		id := sitehistory.SectionOf(path).ID
		section := sections[id]
		section.Files++
		section.Lines += uint64(count) //nolint:gosec // a count of lines is never negative
		sections[id] = section
	}
	for _, section := range sitehistory.Sections() {
		recorded := day.Sections[section.ID]
		got, want := sections[section.ID], sitehistory.SectionValues{Files: recorded.Files, Lines: recorded.Lines}
		if got != want {
			return nil, fmt.Errorf("%s holds %d files and %d lines at commit %s, and %s says %d and %d; run ./le site history update",
				section.Label, got.Files, got.Lines, day.Commit, sitehistory.HistoryFile, want.Files, want.Lines)
		}
	}
	for place, directories := range groups {
		group := activityGroup{Name: place.group}
		for directory, count := range directories {
			group.Lines += count
			group.Where = append(group.Where, directory)
		}
		slices.SortFunc(group.Where, func(a, b string) int {
			return cmp.Or(cmp.Compare(directories[b], directories[a]), cmp.Compare(a, b))
		})
		group.Where = group.Where[:min(3, len(group.Where))]
		holdings[place.part].Groups = append(holdings[place.part].Groups, group)
	}
	for part := range holdings {
		slices.SortFunc(holdings[part].Groups, func(a, b activityGroup) int {
			return cmp.Or(cmp.Compare(b.Lines, a.Lines), cmp.Compare(a.Name, b.Name))
		})
	}
	return &holdings, nil
}

// activityDirectoryOf answers the first three directories of a path, or the
// path of a file at the root.
func activityDirectoryOf(path string) string {
	names := strings.Split(path, "/")
	if len(names) == 1 {
		return path
	}
	return strings.Join(names[:min(3, len(names)-1)], "/")
}

// activityData is what the page script draws. The sections are not in it: the
// script reads them in the published size history.
type activityData struct {
	Window  [2]sitehistory.Date                  `json:"window"`
	Parts   [activityPartCount][2]string         `json:"parts"`
	Days    []activityDay                        `json:"days"`
	Inside  *[activityPartCount]activityHolding  `json:"inside"`
	Commits map[sitehistory.Date]*activityLogDay `json:"commits"`
}

// activitySlots answers the computed parts of website/pages/activity.html.
func activitySlots(paths Paths, root string) ([]string, error) {
	ctx := context.Background()
	history, err := sitehistory.ReadHistory(paths.Repository)
	if errors.Is(err, sitehistory.ErrNoHistory) {
		return nil, opererr.Wrap(err, "the size of the repository has not been recorded",
			"the page publishes the sizes "+sitehistory.HistoryFile+" holds", "./le site history update")
	}
	if err != nil {
		return nil, err
	}
	days := history.Days()
	newest := &days[len(days)-1]
	window, log, err := activityMeasure(ctx, paths.Repository)
	if err != nil {
		return nil, err
	}
	sizes, err := log.sizes(days)
	if err != nil {
		return nil, err
	}
	inside, err := activityInside(ctx, paths.Repository, newest)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(activityData{
		Window: [2]sitehistory.Date{sitehistory.DateOf(window.Start), sitehistory.DateOf(window.End)},
		Parts:  activityParts, Days: sizes, Inside: inside, Commits: log.days,
	})
	if err != nil {
		return nil, err
	}

	var held activityCounts
	for part, values := range sizes[len(sizes)-1].Parts {
		held[part] = values[0]
	}
	total := held.sum(activityPart.every)
	return []string{
		"{ours}", activityMillions(held.sum(activityPart.ours)),
		"{ze}", activityMillions(held[activityZe]),
		"{total}", groupThousands(total),
		"{size_day}", activityDayText(newest.Date),
		"{map_list}", activityPartsHTML(held, inside),
		"{type_rows}", activityTypeRows(history.Sections(), newest),
		"{go}", activityGoHTML(newest),
		"{calendar}", activityCalendarHTML(window),
		"{start}", window.Start.Format(displayDateLayout),
		"{end}", window.End.Format(displayDateLayout),
		"{gaps}", activityGapsText(days, log),
		"{trees}", html.EscapeString(strings.Join(reporewrite.ThirdPartyTrees(), ", ")),
		"{history}", html.EscapeString(root + historyDataFile),
		"{data}", escapeEmbeddedJSON(payload),
	}, nil
}

func activityMillions(count int) string {
	return strconv.FormatFloat(float64(count)/1e6, 'f', 1, 64)
}

// activityTime answers the first instant of a date.
func activityTime(date sitehistory.Date) time.Time {
	instant, err := time.Parse(time.DateOnly, date.String())
	if err != nil {
		panic("BUG: site.activityTime: a recorded date does not read back: " + err.Error())
	}
	return instant
}

func activityDayText(date sitehistory.Date) string {
	return activityTime(date).Format(displayDateLayout)
}

// activityPartsHTML lists the parts and their groups for a reader without
// JavaScript. The script puts the map in its place.
func activityPartsHTML(held activityCounts, inside *[activityPartCount]activityHolding) string {
	var out textbuf.Buffer
	out.Str("<ul>\n")
	for part, name := range activityParts {
		out.Str("<li><span>").Str(html.EscapeString(name[0])).Str("</span> <b>").Str(groupThousands(held[part])).
			Str("</b> <small>").Str(html.EscapeString(name[1]))
		for index, group := range inside[part].Groups {
			if index == 0 {
				out.Str(" Inside: ")
			} else {
				out.Str("; ")
			}
			out.Str(html.EscapeString(group.Name)).Byte(' ').Str(groupThousands(group.Lines))
		}
		out.Str("</small></li>\n")
	}
	return out.Str("</ul>").String()
}

func activityRow(name string, counts ...uint64) string {
	var out textbuf.Buffer
	out.Str(`<tr><th scope="row">`).Str(html.EscapeString(name)).Str("</th>")
	for _, count := range counts {
		out.Str("<td>").Str(groupThousands(activityInt(count))).Str("</td>")
	}
	return out.Str("</tr>\n").String()
}

// activityTypeRows lists the sections of the size history, on the newest
// recorded day.
func activityTypeRows(sections []sitehistory.Section, day *sitehistory.DayRecord) string {
	var out textbuf.Buffer
	var all sitehistory.SectionValues
	for _, section := range sections {
		values := day.Sections[section.ID]
		out.Str(activityRow(section.Label, values.Files, values.Lines, values.Gained, values.Lost))
		all.Files += values.Files
		all.Lines += values.Lines
		all.Gained += values.Gained
		all.Lost += values.Lost
	}
	return out.Str(activityRow("All", all.Files, all.Lines, all.Gained, all.Lost)).String()
}

// activityGoHTML is the Go composition, on the newest recorded day.
func activityGoHTML(day *sitehistory.DayRecord) string {
	production, tests, third := day.Sections["go-production"], day.Sections["go-tests"], day.Sections["third-party-go"]
	row := func(name string, count func(sitehistory.SectionValues) uint64) string {
		return activityRow(name, count(production), count(tests), count(production)+count(tests), count(third))
	}
	lines := func(values sitehistory.SectionValues) uint64 { return values.Lines }
	var out textbuf.Buffer
	out.Str("<table><thead><tr><th>Go</th><th>Go production</th><th>Go tests</th><th>Both together</th><th>Third-party Go</th></tr></thead><tbody>\n")
	out.Str(row("Files", func(values sitehistory.SectionValues) uint64 { return values.Files }))
	out.Str(row("Code", func(values sitehistory.SectionValues) uint64 { return values.Go.Code }))
	out.Str(row("Blank", func(values sitehistory.SectionValues) uint64 { return values.Go.Blank }))
	out.Str(row("Comments", func(values sitehistory.SectionValues) uint64 { return values.Go.Comment }))
	out.Str(row("Total", lines))
	out.Str("</tbody></table>\n<p>On ").Str(activityDayText(day.Date)).Str(", all Go files together held ").
		Str(groupThousands(activityInt(lines(production) + lines(tests) + lines(third)))).
		Str(" lines. The third-party Go comes from ").Str(groupThousands(activityInt(day.Modules))).Str(" modules.</p>")
	return out.String()
}

// activityCalendarHTML states the calendar's totals, for both metrics. The script
// replaces it by the sentence of the metric the reader chose.
func activityCalendarHTML(window *reporewrite.ActivityWindow) string {
	var out textbuf.Buffer
	out.Str("<p><b>").Str(groupThousands(window.Commits.Total)).Str(" commits</b> from ").Str(window.Start.Format(displayDateLayout)).
		Str(" to ").Str(window.End.Format(displayDateLayout)).Str(", on ").Str(groupThousands(window.Commits.ActiveDays)).
		Str(" of the ").Str(groupThousands(activityDaysShown(window))).Str(" days. The busiest was ").
		Str(window.Commits.PeakDay.Format(displayDateLayout)).Str(", with ").Str(groupThousands(window.Commits.Peak)).Str(".</p>\n")
	out.Str("<p><b>").Str(groupThousands(window.Lines.Total)).Str(" lines added</b>, and ").Str(groupThousands(window.Deleted.Total)).
		Str(" removed. The difference is ").Str(groupThousands(window.Lines.Total - window.Deleted.Total)).
		Str(". The most in one day was ").Str(groupThousands(window.Lines.Peak)).Str(", on ").
		Str(window.Lines.PeakDay.Format(displayDateLayout)).Str(".</p>")
	return out.String()
}

// activityGapsText names the days between the first and the newest recorded day
// that have no size of their own.
func activityGapsText(days []sitehistory.DayRecord, log *activityLog) string {
	recorded := map[sitehistory.Date]bool{}
	for index := range days {
		recorded[days[index].Date] = true
	}
	var idle, late []string
	last := activityTime(days[len(days)-1].Date)
	for day := activityTime(days[0].Date); day.Before(last); day = day.AddDate(0, 0, 1) {
		date := sitehistory.DateOf(day)
		if recorded[date] {
			continue
		}
		if log.days[date] == nil {
			idle = append(idle, day.Format(displayDateLayout))
			continue
		}
		late = append(late, day.Format(displayDateLayout))
	}
	text := ""
	if len(idle) > 0 {
		text += " Days with no commit: " + strings.Join(idle, ", ") + "."
	}
	if len(late) > 0 {
		text += " Days with commits but no size of their own: " + strings.Join(late, ", ") + ". Their lines show on the next recorded day."
	}
	return text
}
