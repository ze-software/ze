// Design: docs/architecture/appliance/iso-installer.md -- the serial console value a hardware model states
// Overview: modelreg.go -- the registry that reads the value from a model file

package appliance

import (
	"strconv"
	"strings"
)

// consoleDevice is a kind of serial port a model's console can be on.
type consoleDevice uint8

const (
	consoleDeviceUnspecified consoleDevice = iota //nolint:unused // Zero value reserved as Unspecified; no case names it.
	// consoleTTYS is an 8250 port.
	consoleTTYS
	// consoleTTYAMA is an ARM PL011 port, which only an arm64 box has.
	consoleTTYAMA
)

// consoleParity is the parity bit of a serial line.
type consoleParity uint8

const (
	consoleParityUnspecified consoleParity = iota
	consoleParityNone
	consoleParityEven
	consoleParityOdd
)

// serialConsole is a console= value of the kernel command line that names a
// serial port. Only parseSerialConsole builds one. The zero value is a model
// that states no console.
type serialConsole struct {
	// text is the value as the file states it.
	text   string
	device consoleDevice
	port   uint8
	speed  uint32
	parity consoleParity
	bits   uint8
}

// consolePorts are the serial ports a console can name. Each count is the
// smallest the driver has on an architecture Ze builds for: the driver takes a
// number at or above its count as port 0 and gives no error.
var consolePorts = []struct {
	prefix string
	device consoleDevice
	count  uint64
}{
	// LINUX-SERIAL-CONSOLE: "ttyX for any other virtual console ttySx for a serial port"
	{"ttyS", consoleTTYS, 8},
	// The document does not name the PL011 port. The kernel's driver does
	// (docs/architecture/appliance/gokrazy-build-pins.md, "Facts").
	{"ttyAMA", consoleTTYAMA, 14},
}

// consoleSpeeds are the speeds a console can state. None is the start of
// another, so a value opens with at most one of them.
//
// LINUX-SERIAL-CONSOLE: "The maximum baudrate is 115200."
//
// enumeration: gated by TestConsoleSpeedsMatchTheModel
var consoleSpeeds = []struct {
	text string
	baud uint32
}{
	{"9600", 9600},
	{"19200", 19200},
	{"38400", 38400},
	{"57600", 57600},
	{"115200", 115200},
}

// consoleFrames are the parity and bits that can follow the speed, in the one
// spelling Ze takes. Flow control is not among them.
//
// LINUX-SERIAL-CONSOLE: "For the serial port this defines the baudrate/parity/bits/flow control of the port, in the format BBBBPNF, where BBBB is the speed, P is parity (n/o/e), N is number of bits, and F is flow control ('r' for RTS)."
var consoleFrames = []struct {
	text   string
	parity consoleParity
	bits   uint8
}{
	// LINUX-SERIAL-CONSOLE: "and F is flow control ('r' for RTS). Default is 9600n8."
	{"", consoleParityNone, 8},
	{"n8", consoleParityNone, 8},
	{"n7", consoleParityNone, 7},
	{"e8", consoleParityEven, 8},
	{"e7", consoleParityEven, 7},
	{"o8", consoleParityOdd, 8},
	{"o7", consoleParityOdd, 7},
}

// parseSerialConsole reads a console value a model states. It takes a strict
// subset of what the kernel reads, so that the kernel reads each accepted value
// as exactly what it says.
//
// Whether the box's architecture has the port is checkModelKeysAgree's to say.
func parseSerialConsole(text string) (serialConsole, bool) {
	// LINUX-SERIAL-CONSOLE: "The format of this option is:: console=device,options"
	port, options, hasOptions := strings.Cut(text, ",")
	if !hasOptions {
		return serialConsole{}, false
	}
	console := serialConsole{text: text}
	if !console.readPort(port) {
		return serialConsole{}, false
	}
	if !console.readOptions(options) {
		return serialConsole{}, false
	}
	return console, true
}

// readPort sets the device and the port number from the text before the comma.
//
// See the LINUX-SERIAL-CONSOLE row quoted on consolePorts.
func (c *serialConsole) readPort(text string) bool {
	for _, ports := range consolePorts {
		digits, hasPrefix := strings.CutPrefix(text, ports.prefix)
		if !hasPrefix {
			continue
		}
		number, err := strconv.ParseUint(digits, 10, 8)
		if err != nil {
			return false
		}
		if number >= ports.count {
			return false
		}
		// The kernel reads ttyS01 as port 1, a second spelling of ttyS1.
		if len(digits) > 1 && digits[0] == '0' {
			return false
		}
		c.device = ports.device
		c.port = uint8(number)
		return true
	}
	return false
}

// readOptions sets the speed, the parity and the bits from the text after the
// comma. A second comma is refused here, because no option holds one.
//
// See the LINUX-SERIAL-CONSOLE rows quoted on consoleSpeeds and consoleFrames.
func (c *serialConsole) readOptions(text string) bool {
	for _, speed := range consoleSpeeds {
		rest, hasSpeed := strings.CutPrefix(text, speed.text)
		if !hasSpeed {
			continue
		}
		for _, frame := range consoleFrames {
			if rest == frame.text {
				c.speed = speed.baud
				c.parity = frame.parity
				c.bits = frame.bits
				return true
			}
		}
		return false
	}
	return false
}
