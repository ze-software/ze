package fixture

const alpha = "alpha"
const beta = "b" + "eta"
const gamma = "gamma"
const (
	betaOriginal = beta
	betaAlias
)

type mode string
type modeAlias = mode

const convertedAlpha = string("alpha")
const convertedBeta = modeAlias("beta")
