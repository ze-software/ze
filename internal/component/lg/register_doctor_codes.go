// Design: docs/architecture/api/birdwatcher-compat.md -- protocols/bmp leaves out the rows routes/bmp cannot answer for
// Related: handler_api.go -- handleAPIBMPProtocols, which logs and raises this code
//
// Like register.go, this file carries no build tag: the lg package is linked
// only through cmd/ze/hub/register_lg.go (//go:build ze_lg).

package lg

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeDoctorLGBMPPeerUnlisted is the doctor code of a protocols/bmp answer
// that left BMP-monitored peers out. It is raised on the report bus, so the
// recent-events check reports it in `ze show doctor`.
const codeDoctorLGBMPPeerUnlisted = "doctor-lg-bmp-peer-unlisted"

// fixShowBMPPeers is the command that lists the rows protocols/bmp reads,
// with the rib-peer of each.
const fixShowBMPPeers = "ze " + cmdShowBMPPeers

// lgDoctorCodes is the explanation metadata for the doctor codes this package owns.
var lgDoctorCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorLGBMPPeerUnlisted,
		Title: "Looking glass left BMP peers out of protocols/bmp",
		Description: "The looking glass could not list one or more BMP-monitored peers in protocols/bmp: " +
			"a row had no rib-peer, repeated the rib-peer of an earlier row, or carried a rib-peer that routes/bmp refuses. " +
			"A looking glass client cannot list those peers or query their routes. " +
			"A rib-peer is refused when its router address carries a zone with a character other than a letter, a digit, '-', '_' or '.'. " +
			"A missing or repeated rib-peer is a defect in Ze: report the rows ze show bmp | peers prints.",
		Examples: []string{"ze show doctor", "ze show warnings", fixShowBMPPeers, "ze show diagnostic " + codeDoctorLGBMPPeerUnlisted},
	},
}

// lgEventCodes declares the report-bus codes this package raises.
var lgEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorLGBMPPeerUnlisted},
}

func init() {
	for _, meta := range lgDoctorCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: lg: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range lgEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: lg: doctor event code registration refused: " + err.Error())
		}
	}
}
