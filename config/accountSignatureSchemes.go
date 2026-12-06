package config

import "math"

const (
	// This sentinel never activates account authentication, even at the maximum epoch.
	AccountAuthenticationDisabledEpoch uint32 = math.MaxUint32
	MaxAccountSignatureSchedules              = 1024
	MaxAccountSchemesPerEpoch                 = 32
)
