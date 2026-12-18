// A leaf of codes two packages share. The owner registers the first block from
// another package, and nothing registers the second one or the table.
package codes

const (
	First  = "doctor-probe-first"
	Second = "doctor-probe-second"
)

const (
	copyFirst  = "doctor-probe-first"
	copySecond = "doctor-probe-second"
)

var unrelatedCopy = []string{"doctor-probe-first", "doctor-probe-second"}
