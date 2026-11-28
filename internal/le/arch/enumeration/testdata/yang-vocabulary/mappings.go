package fixture

// enumeration: yang model/three
// The keys are the vocabulary. Payload strings and nested tables carry metadata.
var labels = map[string]map[string]string{alpha: {"id": "one"}, betaAlias: {"id": "two"}, gamma: {}}

// enumeration: yang model/three
var counts = map[string]int{"alpha": 1, "beta": 2, "gamma": 3}

// enumeration: yang model/two
var wrongKeys = map[string]string{alpha: "beta", gamma: "alpha"}

// enumeration: yang model/two
var indexed = [...]string{1: alpha, 2: betaAlias}

// enumeration: yang model/two
var missing = []string{alpha, ""}

// enumeration: yang model/two
var extra = []string{"alpha", beta, "zulu", "delta"}

// enumeration: yang model/three
const (
	first  = alpha
	second = betaAlias
	last   = "extra"
)

func action(input string) string {
	// enumeration: yang model/two
	switch input {
	case alpha, betaAlias:
		return "metadata"
	default:
		return "other"
	}
}

func enclosed(input string) {
	switch input {
	case "alpha":
		// enumeration: yang model/two
	case "beta":
	}
}

func shadow(input string) {
	const alpha = "local"
	// enumeration: yang model/two
	switch input {
	case alpha, beta:
	}
}

// enumeration: yang model/removed
var removed = []string{alpha}

// enumeration: yang model/container
var container = []string{beta}

// enumeration: yang model/two
var detached = 42

// enumeration: yang model/two
var opaque = []string{alpha, beta, runtimeValue()}

func runtimeValue() string { return "dynamic" }

// enumeration: yang model/one
var only = []string{"alpha"}

// enumeration: yang model/two
var converted = []mode{mode(convertedAlpha), convertedBeta}

// enumeration: yang model/two
var platform = map[mode]bool{commonPlatformMode: true, convertedBeta: true}

// enumeration: yang model/two
var divergent = []string{alpha, beta, divergentPlatformMode}

// enumeration: yang model/one
var words = []string{platformWord}

// enumeration: yang model/letters
const (
	letterA = string('a' + iota)
	letterB
	_ = "placeholder"
)

// enumeration: yang model/letters
const (
	firstLetter = string('a' + iota)
	_
	thirdLetter
)

func repeatedLocalInitializer() {
	const word = "a"
	{
		// enumeration: yang model/repeated
		const (
			word = word + "b"
			next
		)
	}
}
