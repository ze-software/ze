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
	"time"

	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	vppEngineFolder    = "lib/vpp_crypto_engines/"
	vppEngineEnding    = "_crypto_engine.so"
	startCheckUsable   = "usable"
	startCheckRefused  = "refused"
	moduleMissingCode  = "doctor-vpp-module-missing"
	openSSLEngine      = "openssl"
	wireESPPrefix      = "ESP("
	wireESPInUDPPrefix = "UDP-encap: ESP("
	vppDirectionRx     = "rx"
	vppDirectionTx     = "tx"
	startTimeFieldStat = 22
	// wireOtherLinesMax bounds the packets of neither tunnel that a report shows.
	wireOtherLinesMax = 20
)

var (
	cryptoHandlerColumns = []string{"Algorithm", "Op", "Simple", "Chained", "Async"}
	cryptoEngineNameRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	terminalColorRe      = regexp.MustCompile("\x1b\\[[0-9;]*m")
	// VPP names a WireGuard interface by a number that VPP chooses.
	vppWireGuardNameRe = regexp.MustCompile(`^wg\d+$`)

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

// cryptoHandlerKey is one row of `show crypto handlers`.
type cryptoHandlerKey struct{ algorithm, operation string }

// cryptoHandlersInUse names the engine that VPP uses for a row: for a packet in one
// buffer, and for one in a chain of buffers. An empty name means that no engine has
// a handler.
type cryptoHandlersInUse struct{ simple, chained string }

// cryptoHandlerLayout is where the columns of `show crypto handlers` start.
type cryptoHandlerLayout struct{ simple, chained, async int }

// parseVPPCryptoHandlers reads `show crypto handlers`. VPP writes a table with fixed
// columns and terminal colors, and marks the engine in use with a star. The second row
// of an algorithm leaves the first column empty:
//
//	Algorithm        Op   Simple                    Chained            Async
//	aes-256-gcm      enc  openssl native* ipsecmb   openssl ipsecmb*   -
//	                 dec  openssl native* ipsecmb   openssl ipsecmb*   -
//
// Any other layout is an error, because a wrong column would name a wrong engine.
func parseVPPCryptoHandlers(output string) (map[cryptoHandlerKey]cryptoHandlersInUse, error) {
	rows := make(map[cryptoHandlerKey]cryptoHandlersInUse)
	var layout cryptoHandlerLayout
	algorithm := ""
	for line := range strings.Lines(output) {
		line = strings.TrimRight(terminalColorRe.ReplaceAllString(line, ""), " \r\n")
		if line == "" {
			continue
		}
		if layout.simple == 0 {
			if slices.Equal(strings.Fields(line), cryptoHandlerColumns) {
				layout = cryptoHandlerLayout{strings.Index(line, "Simple"), strings.Index(line, "Chained"), strings.Index(line, "Async")}
			}
			continue
		}
		key, use, err := layout.readRow(line, algorithm)
		if err != nil {
			return nil, fmt.Errorf("`show crypto handlers`, row %q: %w", line, err)
		}
		if _, twice := rows[key]; twice {
			return nil, errors.New(tbDetail("`show crypto handlers` has two rows for ", key.algorithm, " ", key.operation))
		}
		rows[key] = use
		algorithm = key.algorithm
	}
	if layout.simple == 0 {
		return nil, errors.New(tbDetail("`show crypto handlers` has no line with the columns ", strings.Join(cryptoHandlerColumns, ", ")))
	}
	return rows, nil
}

// readRow reads one row without its colors. above is the algorithm of the row before.
func (l cryptoHandlerLayout) readRow(line, above string) (cryptoHandlerKey, cryptoHandlersInUse, error) {
	refuse := func(err error) (cryptoHandlerKey, cryptoHandlersInUse, error) {
		return cryptoHandlerKey{}, cryptoHandlersInUse{}, err
	}
	if len(line) <= l.async {
		return refuse(errors.New("it does not have all the columns"))
	}
	for _, column := range []int{l.simple, l.chained, l.async} {
		if line[column-1] != ' ' {
			return refuse(errors.New("it does not fit the columns of the first line"))
		}
	}
	var key cryptoHandlerKey
	names := strings.Fields(line[:l.simple])
	switch {
	case len(names) == 2 && line[0] != ' ':
		key = cryptoHandlerKey{algorithm: names[0], operation: names[1]}
	case len(names) == 1 && line[0] == ' ' && above != "":
		key = cryptoHandlerKey{algorithm: above, operation: names[0]}
	default:
		return refuse(errors.New("it does not name one algorithm and one operation"))
	}
	var use cryptoHandlersInUse
	var err error
	if use.simple, err = handlerInUse(line[l.simple:l.chained]); err != nil {
		return refuse(err)
	}
	if use.chained, err = handlerInUse(line[l.chained:l.async]); err != nil {
		return refuse(err)
	}
	return key, use, nil
}

// handlerInUse answers the one engine of a cell that has the star. A cell of "-"
// answers the empty name: no engine has a handler.
func handlerInUse(cell string) (string, error) {
	engines := strings.Fields(cell)
	if slices.Equal(engines, []string{"-"}) {
		return "", nil
	}
	inUse := ""
	for _, engine := range engines {
		name, starred := strings.CutSuffix(engine, "*")
		if !cryptoEngineNameRe.MatchString(name) {
			return "", errors.New(tbDetail(strconv.Quote(engine), " is no name of an engine"))
		}
		if !starred {
			continue
		}
		if inUse != "" {
			return "", errors.New(tbDetail("both ", inUse, " and ", name, " are marked as in use"))
		}
		inUse = name
	}
	if inUse == "" {
		return "", errors.New("no engine is marked as in use")
	}
	return inUse, nil
}

// cryptoHandlerFault judges that VPP does not fall back to OpenSSL on a CPU with AES
// instructions. Without them OpenSSL is the right choice, and nothing is judged.
//
// It asks about each form of AES-GCM that ESP can use. ESP authenticates 8 bytes
// beside the packet, or 12 with extended sequence numbers, and its tag has 16 bytes.
// VPP has a name for each of these fixed sizes, and one for any size.
func cryptoHandlerFault(output string, hasAES bool) string {
	if strings.TrimSpace(output) == "" {
		return "VPP answered nothing to `show crypto handlers`"
	}
	if !hasAES {
		return ""
	}
	rows, err := parseVPPCryptoHandlers(output)
	if err != nil {
		return err.Error()
	}
	for _, cipher := range []string{"aes-128-gcm", "aes-192-gcm", "aes-256-gcm"} {
		for _, size := range []string{"", "-icv16-aad8", "-icv16-aad12"} {
			for _, operation := range []string{"enc", "dec"} {
				key := cryptoHandlerKey{algorithm: cipher + size, operation: operation}
				use, listed := rows[key]
				if !listed {
					return tbDetail("`show crypto handlers` has no row for ", key.algorithm, " ", key.operation)
				}
				if fault := slowHandlerFault(key, "a packet in one buffer", use.simple); fault != "" {
					return fault
				}
				if fault := slowHandlerFault(key, "a packet in a chain of buffers", use.chained); fault != "" {
					return fault
				}
			}
		}
	}
	return ""
}

func slowHandlerFault(key cryptoHandlerKey, packet, engine string) string {
	if engine == "" {
		return tbDetail("VPP has no handler for ", key.algorithm, " ", key.operation, " and ", packet)
	}
	if engine == openSSLEngine {
		return tbDetail("VPP uses OpenSSL for ", key.algorithm, " ", key.operation, " and ", packet, ", on a CPU with AES instructions")
	}
	return ""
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
	// ESPInUDP is how many of the ESP packets were inside UDP.
	ESPInUDP int
	// ClearLines holds the first clear packets.
	ClearLines []string
	// OtherLines holds the first packets of neither tunnel, such as those of IKE.
	OtherLines []string
}

// evidence answers the counts, the clear packets and the first other ones, so that
// a failure shows what the cable carried in place of a tunnel.
func (w *wireTraffic) evidence() string {
	var tb textbuf.Buffer
	tb.Str("ESP: ").Int(int64(w.ESPOut)).Str(" from VPP, ").Int(int64(w.ESPIn)).Str(" to VPP, ").
		Int(int64(w.ESPInUDP)).Str(" of them in UDP\nWireGuard: ").Int(int64(w.WireGuardOut)).Str(" from VPP, ").
		Int(int64(w.WireGuardIn)).Str(" to VPP\ncleartext: ").Int(int64(w.ClearOut)).Str(" from VPP, ").
		Int(int64(w.ClearIn)).Str(" to VPP")
	for _, line := range w.OtherLines {
		tb.Str("\nother: ").Str(line)
	}
	for _, line := range w.ClearLines[:min(len(w.ClearLines), wireOtherLinesMax)] {
		tb.Str("\ncleartext: ").Str(line)
	}
	return tb.String()
}

// parseWireTraffic reads the output of `tcpdump -n -t -r <file>`. IKE chooses between
// plain ESP and ESP inside UDP port 4500 by what it finds out about NAT, and both are
// encrypted, so both count as ESP. IKE on that port is "NONESP-encap" and does not.
func parseWireTraffic(output string) wireTraffic {
	var wire wireTraffic
	for line := range strings.Lines(output) {
		wire.add(strings.TrimSpace(line))
	}
	return wire
}

// add counts one packet, as tcpdump prints it without a time.
func (w *wireTraffic) add(line string) {
	packet := wirePacketRe.FindStringSubmatch(line)
	if packet == nil {
		return
	}
	source, rest := packet[1], packet[3]
	if wireInnerAddressRe.MatchString(line) {
		w.addClear(source, line)
		return
	}
	if strings.HasPrefix(rest, wireESPPrefix) {
		countWirePacket(source, &w.ESPOut, &w.ESPIn)
		return
	}
	if strings.HasPrefix(rest, wireESPInUDPPrefix) {
		w.ESPInUDP++
		countWirePacket(source, &w.ESPOut, &w.ESPIn)
		return
	}
	if strings.HasSuffix(source, "."+memoryWGPort) {
		countWirePacket(source, &w.WireGuardOut, &w.WireGuardIn)
		return
	}
	if len(w.OtherLines) < wireOtherLinesMax {
		w.OtherLines = append(w.OtherLines, line)
	}
}

// vppWireGuardNames answers the WireGuard interfaces that `show interface` lists,
// under the names of VPP.
func vppWireGuardNames(output string) []string {
	var names []string
	for line := range strings.Lines(output) {
		// A line of a counter starts with a space and has no name.
		name, _, _ := strings.Cut(line, " ")
		if vppWireGuardNameRe.MatchString(strings.TrimSpace(name)) {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return names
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

// killTimeFault judges whether enough of the long pings was left when ze was gone.
// sincePings is the time from before the first ping to after the kill.
func killTimeFault(sincePings time.Duration) string {
	left := memoryLongPingLength - sincePings
	if left >= memoryAfterKillMin {
		return ""
	}
	return tbDetail("ze was gone ", sincePings.Round(time.Second).String(), " after the pings began, and they last ",
		memoryLongPingLength.String(), ": at least ", memoryAfterKillMin.String(), " of them has to follow the kill")
}

// processStartTime reads the start time out of /proc/<pid>/stat. With the PID it
// names one process, also when Linux uses the number again. A process that ended and
// that nobody waited for still has the file, and is an error.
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
	if slices.Contains([]string{"Z", "X"}, fields[0]) {
		return "", fmt.Errorf("%w: its state is %s", errProcessEnded, fields[0])
	}
	return fields[index], nil
}

// errProcessEnded is the answer of processStartTime for a process that ended and that
// nobody waited for.
var errProcessEnded = errors.New("the process has ended")
