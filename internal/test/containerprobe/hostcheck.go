// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: main.go -- the dispatch that falls through to the table of this file
// Related: process.go -- the kill-process and respawned modes
// Related: inside.go -- the inside, peer-line and peer-source modes
// Related: generations.go -- the layers, volume-kept and image-delete modes
//
// The modes of this file and its three siblings each do, in Go, what a
// functional test once did with a shell or Python helper of its own: a .ci
// step runs no script (docs/architecture/testing/ci-format.md, "A step never
// runs a script of its own"). Each mode prints one line per check it judged
// and exits 1 when one fails, as the modes of main.go do.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// extraMode is one mode of the table below: the words its usage line names,
// its bounds on the argument count, and its run, which answers the exit
// status: 0 when every check held, 1 when one failed.
type extraMode struct {
	usage   string
	argsMin int
	// argsMax is the most arguments the mode takes, or argsUnbounded.
	argsMax int
	run     func(args []string) int
}

// argsUnbounded is the argsMax of a mode that takes a list.
const argsUnbounded = -1

// checked turns a mode that answers whether its checks held into a run.
func checked(mode func(args []string) bool) func(args []string) int {
	return func(args []string) int {
		if mode(args) {
			return 0
		}
		return 1
	}
}

// extraModes are the modes the switch of main does not list, by name.
var extraModes = map[string]extraMode{
	"absent":             {"PATH...", 1, argsUnbounded, checked(absent)},
	"no-marked":          {"TEXT", 1, 1, checked(func(args []string) bool { return noMarked(args[0]) })},
	"shared-netns":       {"STORE NAME", 2, 2, checked(func(args []string) bool { return sharedNetns(args[0], args[1]) })},
	"fds":                {"NAME", 1, 1, checked(func(args []string) bool { return fds(args[0]) })},
	"resolver":           {"NAME exact|prefix|has SERVER...", 3, argsUnbounded, checked(resolver)},
	"bridge-filter":      {"TABLE CHAIN BRIDGE", 3, 3, checked(func(args []string) bool { return bridgeFilter(args[0], args[1], args[2]) })},
	"host-end-of":        {"NAME BRIDGE END-FILE [PID-FILE]", 3, 4, checked(hostEndOf)},
	"kept":               {"NAME BRIDGE PID-FILE END-FILE DROPPED-END-FILE", 5, 5, checked(kept)},
	"swap-file":          {"LIVE BACKUP SOURCE", 3, 3, checked(func(args []string) bool { return swapFile(args[0], args[1], args[2]) })},
	"restore-file":       {"LIVE BACKUP", 2, 2, checked(func(args []string) bool { return restoreFile(args[0], args[1]) })},
	"stage-unprivileged": {"DIR UID FILE...", 3, argsUnbounded, checked(stageUnprivileged)},
	"as":                 {"UID GID PROGRAM [ARG...]", 3, argsUnbounded, asUser},
	"kill-process":       {"RECORD WORD...", 2, argsUnbounded, checked(killProcess)},
	"respawned":          {"RECORD WORD...", 2, argsUnbounded, checked(respawned)},
	"inside":             {"NAME read|blocked ADDRESS PORT | NAME resolve SERVER QNAME ADDRESS", 4, 5, checked(inside)},
	// read is inside's read from the namespace the probe was started in, as
	// `ip netns exec` starts it in a client namespace.
	"read":         {"ADDRESS PORT", 2, 2, checked(func(args []string) bool { return insideRead(args[0], args[1]) })},
	"peer-line":    {"ADDRESS PORT LINE", 3, 3, checked(func(args []string) bool { return peer(args[0], args[1], fixedAnswer(args[2])) })},
	"peer-source":  {"ADDRESS PORT", 2, 2, checked(func(args []string) bool { return peer(args[0], args[1], sourceAnswer) })},
	"layers":       {"mark|updated|rolled-back|cleared DATA NAME MARKER", 4, 4, checked(layers)},
	"volume-kept":  {"write|updated|rolled-back DATA NAME", 3, 3, checked(volumeKept)},
	"image-delete": {"ready|check UNUSED-REFERENCE USED-REFERENCE NAME", 4, 4, checked(imageDelete)},
}

// runExtraMode runs mode name of the table with args and answers its exit
// status. A mode or an argument count the table refuses fails the probe.
func runExtraMode(name string, args []string) int {
	mode, found := extraModes[name]
	if !found {
		fail("unknown mode " + strconv.Quote(name) + "\n" + usage + extraUsage())
	}
	if len(args) < mode.argsMin {
		fail("usage: ze-containerprobe " + name + " " + mode.usage)
	}
	if mode.argsMax != argsUnbounded && len(args) > mode.argsMax {
		fail("usage: ze-containerprobe " + name + " " + mode.usage)
	}
	return mode.run(args)
}

// extraUsage is the part of the usage line the table holds, in name order.
func extraUsage() string {
	names := make([]string, 0, len(extraModes))
	for name := range extraModes {
		names = append(names, name)
	}
	slices.Sort(names)
	var text strings.Builder
	for _, name := range names {
		text.WriteString(" | " + name + " " + extraModes[name].usage)
	}
	return text.String()
}

// absent requires every path to be absent, now: no wait.
func absent(paths []string) bool {
	passed := true
	for _, path := range paths {
		_, err := os.Lstat(path)
		seen := "present"
		if err != nil {
			seen = err.Error()
		}
		passed = judge(path+" is absent", errors.Is(err, os.ErrNotExist), seen) && passed
	}
	return passed
}

// noMarked requires that no network device on the host carries mark in its
// alias, which is where the owned-device mark lives (hostEnd reads it there).
// An entry with no alias file, such as bonding_masters, is no device.
func noMarked(mark string) bool {
	devices, err := os.ReadDir(sysClassNet)
	if err != nil {
		return judge("the host's network devices are listed", false, err.Error())
	}
	var marked []string
	for _, device := range devices {
		alias, err := os.ReadFile(filepath.Join(sysClassNet, device.Name(), "ifalias")) //nolint:gosec // a device the kernel lists
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return judge("the alias of "+device.Name()+" is read", false, err.Error())
		}
		if strings.Contains(string(alias), mark) {
			marked = append(marked, device.Name()+" ("+strings.TrimSpace(string(alias))+")")
		}
	}
	return judge("no device carries "+mark, len(marked) == 0, strings.Join(marked, ","))
}

// sharedNetns waits for the report of container name in store, then requires
// the network namespace it saw from inside to be the probe's own, the host's.
func sharedNetns(store, name string) bool {
	facts, err := awaitReport(filepath.Join(testStoreUpper(store, name), strings.TrimPrefix(reportPath, "/")))
	if err != nil {
		return judge("the container wrote its report", false, err.Error())
	}
	host, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		return judge("the host's network namespace is read", false, err.Error())
	}
	return judge("the container shares the host's network namespace "+host, facts["ns-net"] == host, seenFact(facts, "ns-net"))
}

// containerPID answers the first process of container name's control group,
// its entrypoint.
func containerPID(name string) (string, error) {
	lines, err := readLines(filepath.Join(pluginControlGroups, name, "cgroup.procs"))
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "", errors.New("no process in the control group of " + name)
	}
	return lines[0], nil
}

// fds prints every descriptor the entrypoint of container name holds, and
// requires each to be one fdAllowed accepts.
func fds(name string) bool {
	pid, err := containerPID(name)
	if err != nil {
		return judge("the process of "+name+" is found", false, err.Error())
	}
	folder := filepath.Join(procRoot, pid, "fd")
	entries, err := os.ReadDir(folder)
	if err != nil {
		return judge("the descriptors of "+name+" are listed", false, err.Error())
	}
	passed := true
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(folder, entry.Name()))
		if err != nil {
			return judge("descriptor "+entry.Name()+" of "+name+" is read", false, err.Error())
		}
		fmt.Println("probe: fd " + entry.Name() + " -> " + target)
		if !fdAllowed(entry.Name(), target) {
			passed = judge("fd "+entry.Name()+" is one a container's entrypoint may hold", false, target)
		}
	}
	if passed {
		fmt.Println("probe: no leaked fds")
	}
	return passed
}

// fdAllowed says whether descriptor number may point at target in a
// container's entrypoint: standard input from /dev/null, standard output and
// error to the daemon's pipes, and at any number the event descriptors of the
// Go runtime and the cpu.max file the runtime reads.
func fdAllowed(number, target string) bool {
	switch number {
	case "0":
		if target == "/dev/null" {
			return true
		}
	case "1", "2":
		if strings.HasPrefix(target, "pipe:[") && strings.HasSuffix(target, "]") {
			return true
		}
	}
	switch target {
	case "anon_inode:[eventpoll]", "anon_inode:[eventfd]", "/sys/fs/cgroup/cpu.max":
		return true
	}
	return false
}

// resolverFolder is where the container plugin writes the resolver file of
// each container (internal/plugins/container/network/resolver.go): the probe
// links no ze package.
const resolverFolder = "/run/ze-container/resolv"

// The modes of resolver.
const (
	resolverExact  = "exact"
	resolverPrefix = "prefix"
	resolverHas    = "has"
)

// resolver judges the resolv.conf of container name, as the container sees
// it and as the host file it is mounted from holds it.
//
//   - exact: both hold exactly one nameserver line per SERVER, in order.
//   - prefix: both hold the same lines, starting with those, and none names a
//     loopback address.
//   - has: the container's names the first SERVER.
func resolver(args []string) bool {
	name, mode, servers := args[0], args[1], args[2:]
	pid, err := containerPID(name)
	if err != nil {
		return judge("the process of "+name+" is found", false, err.Error())
	}
	inside, err := nonEmptyLines(filepath.Join(procRoot, pid, "root", "etc", "resolv.conf"))
	if err != nil {
		return judge("the resolv.conf of "+name+" is read", false, err.Error())
	}
	var host []string
	if mode != resolverHas {
		host, err = nonEmptyLines(filepath.Join(resolverFolder, name+".conf"))
		if err != nil {
			return judge("the host resolver file of "+name+" is read", false, err.Error())
		}
	}
	checks, err := resolverChecks(mode, servers, host, inside)
	if err != nil {
		fail("probe resolver: " + err.Error())
	}
	passed := true
	for _, judged := range checks {
		passed = judge(judged.what, judged.ok, judged.seen) && passed
	}
	if passed {
		fmt.Println("probe: " + name + " resolv.conf=" + strings.Join(inside, ";"))
	}
	return passed
}

// resolverChecks answers the checks of one resolver mode over the lines of
// the host file and of the container's file.
func resolverChecks(mode string, servers, host, inside []string) ([]check, error) {
	want := make([]string, 0, len(servers))
	for _, server := range servers {
		want = append(want, "nameserver "+server)
	}
	seenInside := strings.Join(inside, ";")
	switch mode {
	case resolverExact:
		return []check{
			{"the host file holds " + strings.Join(want, ";"), slices.Equal(host, want), strings.Join(host, ";")},
			{"the container's file holds " + strings.Join(want, ";"), slices.Equal(inside, want), seenInside},
		}, nil
	case resolverPrefix:
		leading := len(inside) >= len(want) && slices.Equal(inside[:len(want)], want)
		loopback := slices.ContainsFunc(inside, func(line string) bool {
			return line == "nameserver 127.0.0.1" || line == "nameserver ::1"
		})
		return []check{
			{"the container's file is the host file", slices.Equal(host, inside), strings.Join(host, ";") + " != " + seenInside},
			{"the container's file starts with " + strings.Join(want, ";"), leading, seenInside},
			{"no loopback name server leaked into the container's file", !loopback, seenInside},
		}, nil
	case resolverHas:
		named := len(want) > 0 && strings.Contains(strings.Join(inside, "\n"), want[0])
		return []check{{"the container's file names " + strings.Join(want, ";"), named, seenInside}}, nil
	}
	return nil, errors.New("mode " + strconv.Quote(mode) + " is not exact, prefix or has")
}

// nonEmptyLines answers the lines of the file at path, each trimmed of
// surrounding space, without the empty ones.
func nonEmptyLines(path string) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // cliio:allow containerprobe reads a resolver file the test names
	if err != nil {
		return nil, err
	}
	var lines []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines, nil
}

// bridgeSetting is the kernel setting that sends bridged IPv4 traffic through
// the IP hooks, the forward chain among them.
const bridgeSetting = "/proc/sys/net/bridge/bridge-nf-call-iptables"

// bridgeSettingAbsent is the value bridgeFilter gives the setting on a host
// whose kernel has no bridgeSetting file.
const bridgeSettingAbsent = "absent"

// bridgeFilter records whether the forward chain CHAIN of inet table TABLE
// saw traffic bridged within BRIDGE, and requires its counter to agree with
// bridgeSetting: packets counted when it is 1, none when it is 0 or absent.
func bridgeFilter(table, chain, bridge string) bool {
	setting := bridgeSettingAbsent
	value, err := os.ReadFile(bridgeSetting)
	if err == nil {
		setting = strings.TrimSpace(string(value))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return judge(bridgeSetting+" is read", false, err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliTimeout)
	defer cancel()
	listing, err := exec.CommandContext(ctx, "nft", "list", "chain", "inet", table, chain).Output() // #nosec G204 G702 -- the table and chain the .ci step names
	if err != nil {
		return judge("nft lists chain "+chain+" of inet "+table, false, err.Error())
	}
	fmt.Println("probe: bridge-nf-call-iptables=" + setting)
	os.Stdout.Write(listing) //nolint:errcheck,gosec // the listing is printed for the reader of a failure
	packets, found := bridgeCounter(string(listing), bridge)
	if !found {
		return judge("the counter of the term matching "+bridge+" both ways is listed", false, oneLine(listing))
	}
	sees := "no"
	if packets > 0 {
		sees = "yes"
	}
	count := string(strconv.AppendUint(nil, packets, 10))
	fmt.Println("probe: br_netfilter-sees-same-network=" + sees + " packets=" + count)
	return judge("the forward counter matches bridge-nf-call-iptables", bridgeAgrees(setting, packets), "bridge-nf-call-iptables="+setting+" packets="+count)
}

// bridgeCounter answers the packets counted by the rule matching traffic in
// and out of bridge, read from an nft ruleset listing.
func bridgeCounter(listing, bridge string) (uint64, bool) {
	quoted := regexp.QuoteMeta(`"` + bridge + `"`)
	rule := regexp.MustCompile(`iifname ` + quoted + ` oifname ` + quoted + ` counter packets ([0-9]+)`)
	match := rule.FindStringSubmatch(listing)
	if match == nil {
		return 0, false
	}
	packets, err := strconv.ParseUint(match[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return packets, true
}

// bridgeAgrees says whether packets agrees with the bridge setting. A setting
// other than 1, 0 or absent agrees with nothing: it is no state the test knows.
func bridgeAgrees(setting string, packets uint64) bool {
	switch setting {
	case "1":
		return packets > 0
	case "0", bridgeSettingAbsent:
		return packets == 0
	}
	return false
}

// hostEndOf finds the host end of container name's link: the member of
// bridge whose interface index is the iflink of the container's eth0, read
// through the container's root, whose sysfs is its own network namespace's.
// It writes the member's name to the file endFile names, and with a fourth
// argument the container's process to that file.
func hostEndOf(args []string) bool {
	name, bridge, endFile := args[0], args[1], args[2]
	pid, err := containerPID(name)
	if err != nil {
		return judge("the process of "+name+" is found", false, err.Error())
	}
	iflink, err := os.ReadFile(filepath.Join(procRoot, pid, "root", strings.TrimPrefix(sysClassNet, "/"), attachedLink, "iflink")) //nolint:gosec // the container the .ci step names
	if err != nil {
		return judge("the iflink of "+name+"'s "+attachedLink+" is read", false, err.Error())
	}
	end, err := bridgeMemberWithIndex(bridge, strings.TrimSpace(string(iflink)))
	if err != nil {
		return judge("a member of "+bridge+" is the host end of "+name, false, err.Error())
	}
	if err := os.WriteFile(endFile, []byte(end+"\n"), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe records the host end for a later step
		return judge("the host end is recorded in "+endFile, false, err.Error())
	}
	if len(args) == 4 {
		if err := os.WriteFile(args[3], []byte(pid+"\n"), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe records the process for a later step
			return judge("the process is recorded in "+args[3], false, err.Error())
		}
	}
	fmt.Println("probe: recorded " + name + " pid=" + pid + " host-end=" + end)
	return true
}

// bridgeMemberWithIndex answers the member of bridge whose ifindex is index.
func bridgeMemberWithIndex(bridge, index string) (string, error) {
	members, err := os.ReadDir(filepath.Join(sysClassNet, bridge, "brif"))
	if err != nil {
		return "", err
	}
	for _, member := range members {
		value, err := os.ReadFile(filepath.Join(sysClassNet, member.Name(), "ifindex")) //nolint:gosec // a device the bridge lists
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(string(value)) == index {
			return member.Name(), nil
		}
	}
	return "", errors.New("no member of " + bridge + " has ifindex " + index)
}

// kept requires container name to run the process pidFile recorded, bridge
// to hold only the host end endFile recorded, and the host end droppedFile
// recorded to be gone.
func kept(args []string) bool {
	name, bridge := args[0], args[1]
	recorded := make([]string, 0, 3)
	for _, file := range args[2:] {
		lines, err := readLines(file)
		if err != nil {
			return judge("the record "+file+" is read", false, err.Error())
		}
		if len(lines) == 0 {
			return judge("the record "+file+" holds a line", false, "an empty file")
		}
		recorded = append(recorded, lines[0])
	}
	recordedPID, end, dropped := recorded[0], recorded[1], recorded[2]
	pid, err := containerPID(name)
	if err != nil {
		pid = err.Error()
	}
	passed := judge(name+" kept its process "+recordedPID, pid == recordedPID, pid)
	members, err := os.ReadDir(filepath.Join(sysClassNet, bridge, "brif"))
	names := make([]string, 0, len(members))
	for _, member := range members {
		names = append(names, member.Name())
	}
	if err != nil {
		names = append(names, err.Error())
	}
	passed = judge("the bridge "+bridge+" holds only "+end, err == nil && slices.Equal(names, []string{end}), strings.Join(names, ",")) && passed
	_, err = os.Lstat(filepath.Join(sysClassNet, dropped))
	passed = judge("the removed host end "+dropped+" is gone", errors.Is(err, os.ErrNotExist), filepath.Join(sysClassNet, dropped)) && passed
	if passed {
		fmt.Println("probe: " + name + " kept pid=" + pid + " host-end=" + end + "; " + dropped + " gone")
	}
	return passed
}

// absentSuffix names the record swapFile leaves when live did not exist.
const absentSuffix = ".absent"

// swapFile keeps the content of live in backup, or records in backup.absent
// that live did not exist, then writes the content of source to live,
// through a link when live is one.
func swapFile(live, backup, source string) bool {
	replacement, err := os.ReadFile(source) //nolint:gosec // cliio:allow containerprobe reads the tmpfs file the .ci step names
	if err != nil {
		return judge("the replacement "+source+" is read", false, err.Error())
	}
	content, err := os.ReadFile(live) //nolint:gosec // cliio:allow containerprobe keeps the file the .ci step names
	switch {
	case err == nil:
		if err := os.WriteFile(backup, content, 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe writes the backup the .ci step names
			return judge("the content of "+live+" is kept in "+backup, false, err.Error())
		}
	case errors.Is(err, os.ErrNotExist):
		if err := os.WriteFile(backup+absentSuffix, []byte("# absent\n"), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe records that the file was absent
			return judge("the absence of "+live+" is recorded", false, err.Error())
		}
	default:
		return judge(live+" is read", false, err.Error())
	}
	if err := os.WriteFile(live, replacement, 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe writes the file the .ci step names
		return judge(live+" holds the content of "+source, false, err.Error())
	}
	fmt.Println("probe: " + live + " holds the content of " + source + ", what it held is kept in " + backup)
	return true
}

// restoreFile undoes swapFile: it puts the content backup kept back in live,
// replacing a link there as a move would, or removes live when swapFile
// recorded that it did not exist.
func restoreFile(live, backup string) bool {
	content, err := os.ReadFile(backup) //nolint:gosec // cliio:allow containerprobe reads the backup the .ci step names
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Remove(live); err != nil && !errors.Is(err, os.ErrNotExist) {
			return judge(live+" is removed", false, err.Error())
		}
		if err := os.Remove(backup + absentSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return judge(backup+absentSuffix+" is removed", false, err.Error())
		}
		fmt.Println("probe: " + live + " is absent again")
		return true
	}
	if err != nil {
		return judge(backup+" is read", false, err.Error())
	}
	staging := live + ".probe-staging"
	if err := os.WriteFile(staging, content, 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe stages the restored file beside it
		return judge(live+" is restored", false, err.Error())
	}
	if err := os.Rename(staging, live); err != nil {
		return judge(live+" is restored", false, err.Error())
	}
	if err := os.Remove(backup); err != nil {
		return judge(backup+" is removed", false, err.Error())
	}
	fmt.Println("probe: " + live + " is restored from " + backup)
	return true
}

// stageUnprivileged prepares a directory an unprivileged account can run ze
// from: it removes dir, which must be a test store path, then makes it world
// readable with a copy of the ze on the PATH and of each file, and a data
// folder owned by uid.
func stageUnprivileged(args []string) bool {
	dir, owner, files := args[0], args[1], args[2:]
	uid, err := strconv.Atoi(owner)
	if err != nil {
		fail("probe stage-unprivileged: UID " + strconv.Quote(owner) + " is not a number")
	}
	if err := reset(dir); err != nil {
		return judge(dir+" is removed", false, err.Error())
	}
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(data, 0o750); err != nil {
		return judge(data+" is made", false, err.Error())
	}
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // the account the test drops to must reach the copies
		return judge(dir+" is world readable", false, err.Error())
	}
	ze, err := exec.LookPath("ze")
	if err != nil {
		return judge("ze is on the PATH", false, err.Error())
	}
	if err := copyFile(ze, filepath.Join(dir, "ze"), 0o755); err != nil {
		return judge("ze is copied into "+dir, false, err.Error())
	}
	for _, file := range files {
		if err := copyFile(file, filepath.Join(dir, filepath.Base(file)), 0o644); err != nil {
			return judge(file+" is copied into "+dir, false, err.Error())
		}
	}
	if err := os.Chown(data, uid, uid); err != nil {
		return judge(data+" is owned by "+owner, false, err.Error())
	}
	fmt.Println("probe: " + dir + " holds ze and " + strconv.Itoa(len(files)) + " files, and " + data + " is owned by " + owner)
	return true
}

// copyFile copies source to target and gives target mode, whatever the umask.
func copyFile(source, target string, mode os.FileMode) error {
	in, err := os.Open(source) //nolint:gosec // a file the .ci step names, or the ze on the PATH
	if err != nil {
		return err
	}
	defer in.Close()                                                          //nolint:errcheck // a read-only file
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode) //nolint:gosec // cliio:allow containerprobe writes into the directory it staged
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck,gosec // the copy error is the one reported
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(target, mode)
}

// asUser runs PROGRAM with its arguments as user UID and group GID, with no
// supplementary group, passes it the probe's standard streams and every
// termination signal the probe gets, and answers its exit status: 128 plus
// the signal number when a signal ended it. A failure of the probe itself
// exits 2.
func asUser(args []string) int {
	uid, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil {
		fail("probe as: UID " + strconv.Quote(args[0]) + " is not a number")
	}
	gid, err := strconv.ParseUint(args[1], 10, 32)
	if err != nil {
		fail("probe as: GID " + strconv.Quote(args[1]) + " is not a number")
	}
	child := exec.CommandContext(context.Background(), args[2], args[3:]...) // #nosec G204 G702 -- the program the .ci step names, run under the account it names
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	child.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{}}}
	stops := make(chan os.Signal, 2)
	signal.Notify(stops, syscall.SIGTERM, syscall.SIGINT)
	if err := child.Start(); err != nil {
		fail("probe as: " + err.Error())
	}
	exited := make(chan error, 1)
	go awaitExit(child, exited)
	for {
		select {
		case received := <-stops:
			child.Process.Signal(received) //nolint:errcheck,gosec // an exited child is what the wait below reports
		case err := <-exited:
			return childStatus(err)
		}
	}
}

// childStatus answers the exit status a child's wait error stands for.
func childStatus(err error) int {
	if err == nil {
		return 0
	}
	exited, isExit := errors.AsType[*exec.ExitError](err)
	if !isExit {
		fmt.Fprintln(os.Stderr, "probe as: "+err.Error()) //nolint:errcheck // the exit status carries the failure
		return 2
	}
	if status, isStatus := exited.Sys().(syscall.WaitStatus); isStatus && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return exited.ExitCode()
}
