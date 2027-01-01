// Design: docs/architecture/testing/interop.md -- encrypted traffic through a VPP that ze starts from memory
// Overview: vppevidencememory.go -- the lab whose answers these functions judge
// Related: vppdirectstart.go -- mappedDriveFiles and the program name of a VPP from memory
//
// Each function here reads text and answers a verdict, so a unit test can show
// that it fails. A verdict is the empty string, or what is wrong.
package testdeployment

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppEngineFolder    = "lib/vpp_crypto_engines/"
	vppEngineEnding    = "_crypto_engine.so"
	startCheckUsable   = "usable"
	startCheckRefused  = "refused"
	moduleMissingCode  = "doctor-vpp-module-missing"
	wireESPPrefix      = "ESP("
	vppDirectionRx     = "rx"
	vppDirectionTx     = "tx"
	startTimeFieldStat = 22
)

var (
	// The two protected networks are 10.151.0.0/16 and 10.152.0.0/16. On the cable
	// they appear only inside an encrypted packet, which tcpdump cannot show.
	wireInnerAddressRe = regexp.MustCompile(`\b10\.15[12]\.\d{1,3}\.\d{1,3}`)
	wirePacketRe       = regexp.MustCompile(`^IP (\S+) > (\S+): (.*)$`)
)

// memoryStartFiles is what the lab read about the VPP that runs.
type memoryStartFiles struct {
	Record      string // start-record
	Check       string // start-check
	StartupConf string // startup.conf
	Program     string // the target of /proc/<pid>/exe
	Maps        string // /proc/<pid>/maps
	Environment string // /proc/<pid>/environ, one variable on each line
}

// startRecordIdentity is the process that start-record names.
type startRecordIdentity struct {
	PID        int    `json:"pid"`
	PidfdInode uint64 `json:"pidfd_inode"`
}

// storedStartCheck is the part of start-check that the proofs judge.
type storedStartCheck struct {
	PidfdInode uint64 `json:"pidfd-inode"`
	Verdict    string `json:"verdict"`
	Asked      struct {
		Plugins []string `json:"plugins"`
	} `json:"asked"`
	Missing struct {
		CryptoEngines []string `json:"crypto-engines"`
	} `json:"missing"`
	Warnings []struct {
		Engine string `json:"engine"`
		Reason string `json:"reason"`
	} `json:"warnings"`
}

// refusedEngines names the engines that this CPU cannot run. Ze accepted each one
// with the reason that VPP logged.
func (c *storedStartCheck) refusedEngines() []string {
	engines := make([]string, 0, len(c.Warnings))
	for _, warning := range c.Warnings {
		engines = append(engines, warning.Engine)
	}
	return engines
}

func parseStartRecordIdentity(text string) (startRecordIdentity, error) {
	var record startRecordIdentity
	if err := json.Unmarshal([]byte(text), &record); err != nil {
		return startRecordIdentity{}, fmt.Errorf("parse start-record: %w", err)
	}
	if record.PID <= 0 {
		return startRecordIdentity{}, errors.New("start-record names no process")
	}
	if record.PidfdInode == 0 {
		return startRecordIdentity{}, errors.New("start-record holds no pidfd inode")
	}
	return record, nil
}

func parseStoredStartCheck(text string) (storedStartCheck, error) {
	var check storedStartCheck
	if err := json.Unmarshal([]byte(text), &check); err != nil {
		return storedStartCheck{}, fmt.Errorf("parse start-check: %w", err)
	}
	return check, nil
}

// memoryStartFault judges that the VPP of files was started from the memory of ze,
// that ze checked that very process, and that it may be used.
func memoryStartFault(files *memoryStartFiles, pluginDir string) string {
	record, err := parseStartRecordIdentity(files.Record)
	if err != nil {
		return err.Error()
	}
	check, err := parseStoredStartCheck(files.Check)
	if err != nil {
		return err.Error()
	}
	if check.PidfdInode != record.PidfdInode {
		return "start-check is about another process than start-record"
	}
	if check.Verdict != startCheckUsable {
		return tbDetail("start-check says ", strconv.Quote(check.Verdict), ", want ", startCheckUsable)
	}
	if slices.Contains(check.Asked.Plugins, vppBundleDPDKPlugin) {
		return "VPP was given the DPDK plugin, which probes the network cards of the host"
	}
	if program := strings.TrimSpace(files.Program); program != vppDirectStartExe {
		return tbDetail("the program of VPP is ", strconv.Quote(program), ", want ", vppDirectStartExe)
	}
	if want := tbDetail("path ", path.Join(programbundle.MemoryRoot, pluginDir)); !hasTrimmedLine(files.StartupConf, want) {
		return tbDetail("startup.conf has no line ", strconv.Quote(want))
	}
	// An empty answer has no file of a drive either, and proves nothing.
	if !strings.Contains(files.Maps, "/memfd:") {
		return "VPP maps no memory file"
	}
	for _, file := range mappedDriveFiles(files.Maps) {
		if path.Base(file) != vppDirectStartHostLibrary {
			return tbDetail("VPP maps the file ", file, " of a drive")
		}
	}
	if strings.TrimSpace(files.Environment) == "" {
		return "the environment of VPP could not be read"
	}
	for line := range strings.Lines(files.Environment) {
		if strings.HasPrefix(line, zeFolderVariable+"=") {
			return tbDetail("VPP was started with ", strings.TrimSpace(line), ", which names a folder with the files of VPP")
		}
	}
	return ""
}

func hasTrimmedLine(text, want string) bool {
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

// vppFilesOnDisk compares the output of sha256sum over the disk of a container with
// the manifest, and answers each file whose content is a program or a library of the
// bundle, whatever its name. vppMemoryZe MUST be in the listing: it shows that the
// listing read the disk at all.
func vppFilesOnDisk(listing string, manifest *programbundle.Manifest) ([]string, error) {
	bundled := make(map[string]string, len(manifest.Files))
	for i := range manifest.Files {
		file := &manifest.Files[i]
		if file.SHA256 == "" {
			continue
		}
		// The licence texts are no part of VPP, and a distribution ships the same ones.
		if strings.HasPrefix(file.Path, "licences/") {
			continue
		}
		bundled[strings.ToLower(file.SHA256)] = file.Path
	}
	if len(bundled) == 0 {
		return nil, errors.New("the manifest of the bundle names no file")
	}
	var found []string
	sawProgram := false
	for line := range strings.Lines(listing) {
		sum, file, split := strings.Cut(strings.TrimSpace(line), "  ")
		if !split {
			continue
		}
		if file == vppMemoryZe {
			sawProgram = true
		}
		if name, isBundled := bundled[strings.ToLower(sum)]; isBundled {
			found = append(found, tbDetail(file, " is ", name))
		}
	}
	if !sawProgram {
		return nil, errors.New(tbDetail("the listing of the disk does not hold ", vppMemoryZe, ", so it proves nothing"))
	}
	return found, nil
}

// bundledEngines answers the names of the crypto engines in the bundle, sorted.
func bundledEngines(manifest *programbundle.Manifest) []string {
	var engines []string
	for i := range manifest.Files {
		name, inFolder := strings.CutPrefix(manifest.Files[i].Path, vppEngineFolder)
		if !inFolder {
			continue
		}
		if engine, isEngine := strings.CutSuffix(name, vppEngineEnding); isEngine {
			engines = append(engines, engine)
		}
	}
	slices.Sort(engines)
	return engines
}

// parseVPPCryptoEngines reads the names out of `show crypto engines`.
func parseVPPCryptoEngines(output string) ([]string, error) {
	var engines []string
	header := false
	for line := range strings.Lines(output) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if !header {
			header = fields[0] == vppNameColumn && fields[1] == "Prio"
			continue
		}
		if _, err := strconv.Atoi(fields[1]); err == nil {
			engines = append(engines, fields[0])
		}
	}
	if !header {
		return nil, errors.New("`show crypto engines` has no line with the columns Name and Prio")
	}
	return engines, nil
}

// cryptoEngineFault judges that VPP lists each engine of the bundle, apart from
// those of refused, which this CPU cannot run.
func cryptoEngineFault(output string, bundled, refused []string) string {
	if len(bundled) == 0 {
		return "the bundle holds no crypto engine"
	}
	listed, err := parseVPPCryptoEngines(output)
	if err != nil {
		return err.Error()
	}
	for _, engine := range bundled {
		if slices.Contains(refused, engine) {
			continue
		}
		if !slices.Contains(listed, engine) {
			return tbDetail("VPP does not list the crypto engine ", engine, " of the bundle")
		}
	}
	return ""
}

// cpuHasAES reads the first line of CPU flags from /proc/cpuinfo: "flags" on amd64,
// "Features" on arm64.
func cpuHasAES(cpuinfo string) (bool, error) {
	for line := range strings.Lines(cpuinfo) {
		name, flags, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		if slices.Contains([]string{"flags", "Features"}, strings.TrimSpace(name)) {
			return slices.Contains(strings.Fields(flags), "aes"), nil
		}
	}
	return false, errors.New("/proc/cpuinfo names no CPU flags")
}

// cryptoHandlerFault judges that VPP does not fall back to OpenSSL on a CPU with AES
// instructions. Without them OpenSSL is the right choice, and nothing is judged.
//
// The layout of `show crypto handlers` of VPP v26.06 is not recorded in this
// repository yet, so no answer can be read and every one fails. The report holds the
// whole answer: put it in testdata, and write the parser against it.
func cryptoHandlerFault(output string, hasAES bool) string {
	if strings.TrimSpace(output) == "" {
		return "VPP answered nothing to `show crypto handlers`"
	}
	if !hasAES {
		return ""
	}
	return "the layout of `show crypto handlers` is not recorded yet, so the engine in use is unknown: " +
		"record the answer below and write its parser in cryptoHandlerFault"
}

// withoutReadlinkFault judges what ze did with a VPP whose library leaves readlink
// unanswered. VPP then starts, finds no crypto engine and says nothing, and ze MUST
// refuse it with the names of all engines.
func withoutReadlinkFault(checkText, refusal string, bundled []string) string {
	if len(bundled) == 0 {
		return "the bundle holds no crypto engine"
	}
	check, err := parseStoredStartCheck(checkText)
	if err != nil {
		return err.Error()
	}
	if check.Verdict != startCheckRefused {
		return tbDetail("start-check says ", strconv.Quote(check.Verdict), ", want ", startCheckRefused)
	}
	missing := slices.Sorted(slices.Values(check.Missing.CryptoEngines))
	if !slices.Equal(missing, bundled) {
		return tbDetail("ze misses the crypto engines ", strconv.Quote(strings.Join(missing, ", ")),
			", want ", strconv.Quote(strings.Join(bundled, ", ")))
	}
	var stored struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(refusal), &stored); err != nil {
		return fmt.Errorf("parse start-refusal: %w", err).Error()
	}
	if stored.Code != moduleMissingCode {
		return tbDetail("ze refused VPP under ", strconv.Quote(stored.Code), ", want ", moduleMissingCode)
	}
	return ""
}

// wireTraffic counts the IPv4 packets on the cable between VPP and its peer. Out is
// from VPP to the peer. A clear packet shows an address of a protected network.
type wireTraffic struct {
	ESPOut       int
	ESPIn        int
	WireGuardOut int
	WireGuardIn  int
	ClearOut     int
	ClearIn      int
	// ClearLines holds the first clear packets.
	ClearLines []string
}

// parseWireTraffic reads the output of `tcpdump -n -t -r <file>`.
func parseWireTraffic(output string) wireTraffic {
	var wire wireTraffic
	for line := range strings.Lines(output) {
		line = strings.TrimSpace(line)
		packet := wirePacketRe.FindStringSubmatch(line)
		if packet == nil {
			continue
		}
		source, rest := packet[1], packet[3]
		if wireInnerAddressRe.MatchString(line) {
			wire.addClear(source, line)
			continue
		}
		if strings.HasPrefix(rest, wireESPPrefix) {
			countWirePacket(source, &wire.ESPOut, &wire.ESPIn)
			continue
		}
		if strings.HasSuffix(source, "."+memoryWGPort) {
			countWirePacket(source, &wire.WireGuardOut, &wire.WireGuardIn)
		}
	}
	return wire
}

func (w *wireTraffic) addClear(source, line string) {
	if len(w.ClearLines) < LogTailLines {
		w.ClearLines = append(w.ClearLines, line)
	}
	for _, behindVPP := range []string{ipsecTunnelLanHostIP, memoryWGLanHostIP, ipsecTunnelGWAddr} {
		if wireEndpoint(source, behindVPP) {
			w.ClearOut++
			return
		}
	}
	w.ClearIn++
}

// countWirePacket counts a packet by the tunnel end that sent it. One from any
// other address belongs to neither tunnel.
func countWirePacket(source string, out, in *int) {
	if wireEndpoint(source, ipsecTunnelGWAddr) {
		*out++
	}
	if wireEndpoint(source, ipsecTunnelPeerAddr) {
		*in++
	}
}

// wireEndpoint reports whether tcpdump's word, with or without a port, is address.
func wireEndpoint(word, address string) bool {
	return word == address || strings.HasPrefix(word, address+".")
}

// wireEncryptedFault judges that the cable carried packets of both tunnels both ways
// and no packet of a protected network in the clear.
func wireEncryptedFault(wire *wireTraffic, packets int) string {
	var tb textbuf.Buffer
	if wire.ClearOut+wire.ClearIn > 0 {
		return tb.Str("cleartext on the cable: ").Int(int64(wire.ClearOut)).Str(" packets from VPP and ").
			Int(int64(wire.ClearIn)).Str(" to VPP").String()
	}
	for _, one := range []struct {
		name  string
		count int
	}{
		{"ESP from VPP", wire.ESPOut},
		{"ESP to VPP", wire.ESPIn},
		{"WireGuard from VPP", wire.WireGuardOut},
		{"WireGuard to VPP", wire.WireGuardIn},
	} {
		if one.count < packets {
			return tb.Str("the cable carried ").Int(int64(one.count)).Str(" packets of ").Str(one.name).
				Str(", want at least ").Int(int64(packets)).String()
		}
	}
	return ""
}

// wireControlFault judges the packets that were sent in the clear on purpose. When
// the capture does not show them both ways, it cannot show a leak either.
func wireControlFault(wire *wireTraffic) string {
	if wire.ClearOut == 0 {
		return "the capture misses a cleartext packet from VPP that was sent on purpose, so it would miss a leak"
	}
	if wire.ClearIn == 0 {
		return "the capture misses a cleartext packet to VPP that was sent on purpose, so it would miss a leak"
	}
	return ""
}

// wireGuardTransfer reads `wg show <device> transfer` for the one peer key.
func wireGuardTransfer(key, output string) (received, sent uint64, err error) {
	fields := strings.Fields(output)
	if len(fields) != 3 {
		return 0, 0, errors.New("WireGuard did not report exactly one peer transfer")
	}
	if fields[0] != key {
		return 0, 0, errors.New("WireGuard transfer belongs to a different peer")
	}
	if received, err = strconv.ParseUint(fields[1], 10, 64); err != nil {
		return 0, 0, fmt.Errorf("read WireGuard received byte count: %w", err)
	}
	if sent, err = strconv.ParseUint(fields[2], 10, 64); err != nil {
		return 0, 0, fmt.Errorf("read WireGuard sent byte count: %w", err)
	}
	return received, sent, nil
}

// tunnelCounter is one counter of a tunnel, read from the Linux peer or from VPP.
type tunnelCounter struct {
	name  string
	value uint64
	// perPacket is how much one packet adds to it at least.
	perPacket uint64
}

// tunnelCounterFault judges that each counter advanced by at least packets packets
// between two readings.
func tunnelCounterFault(before, after []tunnelCounter, packets uint64) string {
	if len(after) == 0 {
		return "no tunnel counter was read"
	}
	if len(before) != len(after) {
		return "the two readings do not hold the same counters"
	}
	for i := range after {
		one, earlier := after[i], before[i]
		if one.name != earlier.name {
			return tbDetail("the two readings do not hold the same counters: ", earlier.name, " and ", one.name)
		}
		var tb textbuf.Buffer
		if one.value < earlier.value {
			return tb.Str(one.name).Str(" went back from ").Uint(earlier.value).Str(" to ").Uint(one.value).String()
		}
		if advance, want := one.value-earlier.value, packets*one.perPacket; advance < want {
			return tb.Str(one.name).Str(" advanced by ").Uint(advance).Str(", want at least ").Uint(want).String()
		}
	}
	return ""
}

// renderTunnelCounters answers one line for each counter. Both readings MUST have
// passed tunnelCounterFault.
func renderTunnelCounters(before, after []tunnelCounter) []string {
	lines := make([]string, 0, len(after))
	for i := range after {
		var tb textbuf.Buffer
		lines = append(lines, tb.Str(after[i].name).Str(": ").Uint(before[i].value).Str(" -> ").Uint(after[i].value).String())
	}
	return lines
}

// uninterruptedPingFault judges a ping that ran while ze was killed: VPP forwards by
// itself, so each of the memoryLongPing requests MUST have its answer.
func uninterruptedPingFault(name, output string) string {
	sent, received, err := parsePingCounts(output)
	if err != nil {
		return tbDetail(name, ": ", err.Error())
	}
	var tb textbuf.Buffer
	if sent != memoryLongPing {
		return tb.Str(name).Str(": ping sent ").Int(int64(sent)).Str(" packets, want ").Int(memoryLongPing).String()
	}
	if received != sent {
		return tb.Str(name).Str(": ").Int(int64(sent - received)).Str(" of ").Int(int64(sent)).
			Str(" packets got no answer while ze was killed").String()
	}
	return ""
}

// processStartTime reads the start time out of /proc/<pid>/stat. With the PID it
// names one process, also when Linux uses the number again.
func processStartTime(stat string) (string, error) {
	// The name of the process is in parentheses and can hold spaces.
	_, afterName, found := strings.CutLast(stat, ")")
	if !found {
		return "", errors.New("/proc/<pid>/stat has no process name")
	}
	// Field 3 is the first one after the name.
	fields := strings.Fields(afterName)
	const index = startTimeFieldStat - 3
	if len(fields) <= index {
		return "", errors.New("/proc/<pid>/stat has no start time")
	}
	return fields[index], nil
}
