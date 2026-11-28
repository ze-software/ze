package fixture

func recordTranscript(mode string) bool {
	// enumeration: yang ze-hub-conf/environment/cli/transcript
	switch mode {
	case "enabled", "stale-mode":
		return true
	}
	return false
}
