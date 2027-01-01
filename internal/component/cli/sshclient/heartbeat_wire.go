// Design: docs/architecture/ssh/README.md -- the two SSH global requests of commit monitored
// Related: heartbeat_client.go -- HeartbeatResponder, the client end of the heartbeat
// Related: heartbeat_settings.go -- where the operator's values come from
//
// heartbeat_wire.go is the one definition of what the two requests carry, for
// both ends: the SSH server component imports this package.
//
// Each payload has a fixed length, in octets:
//
//	ze-client@ze-software.com, client to router, after the login:
//	  0      1         2        3
//	  +------+---------+--------+--------+
//	  | set  | interval| set    | losses |
//	  +------+---------+--------+--------+
//
//	ze-heartbeat@ze-software.com, router to client:
//	  0         1        2 .. 9
//	  +---------+--------+-----------------+
//	  | interval| losses | apply number    |
//	  +---------+--------+-----------------+
//
//	the answer to a heartbeat, client to router:
//	  0 .. 7            8
//	  +-----------------+--------------+
//	  | apply number    | login worked |
//	  +-----------------+--------------+

package sshclient

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The names of the two SSH global requests. Both want a reply.
const (
	// HeartbeatRequestName is the request the router sends to the client in each
	// interval of a monitored commit. Its payload is a HeartbeatMessage, and the
	// payload of a success is a HeartbeatAnswer.
	HeartbeatRequestName = "ze-heartbeat@ze-software.com"
	// ClientRequestName is the request the client sends once after the login, to
	// say that it answers heartbeats. Its payload is an OperatorHeartbeat.
	ClientRequestName = "ze-client@ze-software.com"
)

// The range of the interval, in seconds, and of the loss limit. It is the range
// of both leaves of `system ssh heartbeat`, and each end checks it again in what
// the other end sent.
const (
	HeartbeatValueMin = 1
	HeartbeatValueMax = 60
)

// The defaults of the two leaves of `system ssh heartbeat`. A configuration holds
// no YANG default, so a value that nobody set takes these. A test of the SSH
// server component checks that they are the defaults of the schema.
const (
	HeartbeatIntervalDefault  = 1
	HeartbeatLossLimitDefault = 3
)

// The names that an error gives to the two settings. They are the leaf names.
const (
	heartbeatIntervalName  = "interval"
	heartbeatLossLimitName = "loss-limit"
)

// Payload lengths, in octets.
const (
	operatorHeartbeatOctets = 4
	heartbeatMessageOctets  = 10
	heartbeatAnswerOctets   = 9
)

// errHeartbeatApplyMissing refuses a message that names no apply.
var errHeartbeatApplyMissing = errors.New("the heartbeat names no apply")

// HeartbeatRangeError says that one heartbeat setting is out of range. Setting
// is the leaf name, interval or loss-limit.
type HeartbeatRangeError struct {
	Setting string
	Value   uint8
}

// Error names the setting, the value and the range.
func (e *HeartbeatRangeError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("the heartbeat ").Str(e.Setting).Str(" is ").Int(int64(e.Value)).
		Str(", and Ze accepts ").Int(HeartbeatValueMin).Str(" to ").Int(HeartbeatValueMax).String()
}

// checkHeartbeatValue answers a *HeartbeatRangeError for a value out of range.
func checkHeartbeatValue(setting string, value uint8) error {
	if value < HeartbeatValueMin {
		return &HeartbeatRangeError{Setting: setting, Value: value}
	}
	if value > HeartbeatValueMax {
		return &HeartbeatRangeError{Setting: setting, Value: value}
	}
	return nil
}

// checkPayloadLength refuses a payload that is not exactly want octets long.
func checkPayloadLength(payload []byte, want int) error {
	if len(payload) != want {
		return fmt.Errorf("the payload is %d octets long, and it must be %d", len(payload), want)
	}
	return nil
}

// HeartbeatTiming is an interval and a loss limit that are both in range. Build
// it with NewHeartbeatTiming. The zero value is no timing, and
// NewHeartbeatMessage refuses it.
type HeartbeatTiming struct {
	interval  uint8
	lossLimit uint8
}

// NewHeartbeatTiming checks both values. The error is a *HeartbeatRangeError.
func NewHeartbeatTiming(intervalSeconds, lossLimit uint8) (HeartbeatTiming, error) {
	if err := checkHeartbeatValue(heartbeatIntervalName, intervalSeconds); err != nil {
		return HeartbeatTiming{}, err
	}
	if err := checkHeartbeatValue(heartbeatLossLimitName, lossLimit); err != nil {
		return HeartbeatTiming{}, err
	}
	return HeartbeatTiming{interval: intervalSeconds, lossLimit: lossLimit}, nil
}

// Interval is the time between two heartbeats.
func (t HeartbeatTiming) Interval() time.Duration {
	return time.Duration(t.interval) * time.Second
}

// LossLimit is how many losses in a row roll the change back.
func (t HeartbeatTiming) LossLimit() uint8 { return t.lossLimit }

// LossTime is the interval times the loss limit.
func (t HeartbeatTiming) LossTime() time.Duration {
	return t.Interval() * time.Duration(t.lossLimit)
}

// OperatorHeartbeat is what the operator asked for on their own side. Each value
// is optional, and one that is set is in range. The zero value is valid: the
// operator set neither, so the values of the router apply.
type OperatorHeartbeat struct {
	intervalSet  bool
	interval     uint8
	lossLimitSet bool
	lossLimit    uint8
}

// WithInterval answers h with the interval set. The error is a
// *HeartbeatRangeError.
func (h OperatorHeartbeat) WithInterval(seconds uint8) (OperatorHeartbeat, error) {
	if err := checkHeartbeatValue(heartbeatIntervalName, seconds); err != nil {
		return OperatorHeartbeat{}, err
	}
	h.intervalSet, h.interval = true, seconds
	return h, nil
}

// WithLossLimit answers h with the loss limit set. The error is a
// *HeartbeatRangeError.
func (h OperatorHeartbeat) WithLossLimit(losses uint8) (OperatorHeartbeat, error) {
	if err := checkHeartbeatValue(heartbeatLossLimitName, losses); err != nil {
		return OperatorHeartbeat{}, err
	}
	h.lossLimitSet, h.lossLimit = true, losses
	return h, nil
}

// Interval answers the interval in seconds, and whether the operator set one.
func (h OperatorHeartbeat) Interval() (seconds uint8, set bool) { return h.interval, h.intervalSet }

// LossLimit answers the loss limit, and whether the operator set one.
func (h OperatorHeartbeat) LossLimit() (losses uint8, set bool) { return h.lossLimit, h.lossLimitSet }

// operatorHeartbeatPayload is the layout of a ClientRequestName payload.
type operatorHeartbeatPayload struct {
	IntervalSet  bool
	Interval     uint8
	LossLimitSet bool
	LossLimit    uint8
}

// Payload encodes h for a ClientRequestName request.
func (h OperatorHeartbeat) Payload() []byte {
	return ssh.Marshal(operatorHeartbeatPayload{
		IntervalSet:  h.intervalSet,
		Interval:     h.interval,
		LossLimitSet: h.lossLimitSet,
		LossLimit:    h.lossLimit,
	})
}

// ParseOperatorHeartbeat decodes the payload of a ClientRequestName request. A
// value that is set and out of range answers a *HeartbeatRangeError: the client
// did announce itself, and the router MUST then refuse a monitored commit rather
// than run it with other values. A value that is not set is not read.
func ParseOperatorHeartbeat(payload []byte) (OperatorHeartbeat, error) {
	if err := checkPayloadLength(payload, operatorHeartbeatOctets); err != nil {
		return OperatorHeartbeat{}, err
	}
	var wire operatorHeartbeatPayload
	if err := ssh.Unmarshal(payload, &wire); err != nil {
		return OperatorHeartbeat{}, err
	}
	var heartbeat OperatorHeartbeat
	var err error
	if wire.IntervalSet {
		if heartbeat, err = heartbeat.WithInterval(wire.Interval); err != nil {
			return OperatorHeartbeat{}, err
		}
	}
	if wire.LossLimitSet {
		if heartbeat, err = heartbeat.WithLossLimit(wire.LossLimit); err != nil {
			return OperatorHeartbeat{}, err
		}
	}
	return heartbeat, nil
}

// HeartbeatMessage is one heartbeat: the timing in force and the number of the
// apply under test. Build it with NewHeartbeatMessage. The zero value is no
// message.
type HeartbeatMessage struct {
	timing HeartbeatTiming
	apply  uint64
}

// NewHeartbeatMessage builds the heartbeat for the apply of that number, which
// is never 0 and MUST be new for each apply: the client logs in again when it
// reads a number that differs from the one before.
func NewHeartbeatMessage(timing HeartbeatTiming, apply uint64) (HeartbeatMessage, error) {
	if _, err := NewHeartbeatTiming(timing.interval, timing.lossLimit); err != nil {
		return HeartbeatMessage{}, err
	}
	if apply == 0 {
		return HeartbeatMessage{}, errHeartbeatApplyMissing
	}
	return HeartbeatMessage{timing: timing, apply: apply}, nil
}

// Timing is the interval and the loss limit in force.
func (m HeartbeatMessage) Timing() HeartbeatTiming { return m.timing }

// Apply is the number of the apply under test.
func (m HeartbeatMessage) Apply() uint64 { return m.apply }

// heartbeatMessagePayload is the layout of a HeartbeatRequestName payload.
type heartbeatMessagePayload struct {
	Interval  uint8
	LossLimit uint8
	Apply     uint64
}

// Payload encodes m for a HeartbeatRequestName request.
func (m HeartbeatMessage) Payload() []byte {
	return ssh.Marshal(heartbeatMessagePayload{
		Interval:  m.timing.interval,
		LossLimit: m.timing.lossLimit,
		Apply:     m.apply,
	})
}

// ParseHeartbeatMessage decodes the payload of a HeartbeatRequestName request.
func ParseHeartbeatMessage(payload []byte) (HeartbeatMessage, error) {
	if err := checkPayloadLength(payload, heartbeatMessageOctets); err != nil {
		return HeartbeatMessage{}, err
	}
	var wire heartbeatMessagePayload
	if err := ssh.Unmarshal(payload, &wire); err != nil {
		return HeartbeatMessage{}, err
	}
	timing, err := NewHeartbeatTiming(wire.Interval, wire.LossLimit)
	if err != nil {
		return HeartbeatMessage{}, err
	}
	return NewHeartbeatMessage(timing, wire.Apply)
}

// HeartbeatAnswer is what the client says in the success that answers a
// heartbeat. Apply is the number that the heartbeat carried. LoginWorked says
// whether a new login made for that apply has worked: false is "not yet".
type HeartbeatAnswer struct {
	Apply       uint64
	LoginWorked bool
}

// Payload encodes a for the success that answers a heartbeat.
func (a HeartbeatAnswer) Payload() []byte { return ssh.Marshal(a) }

// ParseHeartbeatAnswer decodes the payload of a success that answers a
// heartbeat. The router MUST compare Apply with the number it sent: an answer
// for an earlier apply says nothing about the login of this one.
func ParseHeartbeatAnswer(payload []byte) (HeartbeatAnswer, error) {
	if err := checkPayloadLength(payload, heartbeatAnswerOctets); err != nil {
		return HeartbeatAnswer{}, err
	}
	var answer HeartbeatAnswer
	if err := ssh.Unmarshal(payload, &answer); err != nil {
		return HeartbeatAnswer{}, err
	}
	if answer.Apply == 0 {
		return HeartbeatAnswer{}, errHeartbeatApplyMissing
	}
	return answer, nil
}
