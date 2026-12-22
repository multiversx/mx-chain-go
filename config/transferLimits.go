package config

// TransferLimitsConfig bounds REST transfers outside the throttler slots; zero fields use defaults.
type TransferLimitsConfig struct {
	BufferedRequestBodiesMaxBytes       uint64
	HeldResponsesMaxBytes               uint64
	SmallResponseMaxBytes               uint32
	ResponseWriteMinTimeoutMilliseconds uint32
	ResponseWriteMinBytesPerSecond      uint64
}

// WithDefaults supplies limits even when web antiflood is disabled.
func (cfg TransferLimitsConfig) WithDefaults() TransferLimitsConfig {
	if cfg.BufferedRequestBodiesMaxBytes == 0 {
		cfg.BufferedRequestBodiesMaxBytes = 64 * 1024 * 1024
	}
	if cfg.HeldResponsesMaxBytes == 0 {
		cfg.HeldResponsesMaxBytes = 256 * 1024 * 1024
	}
	if cfg.SmallResponseMaxBytes == 0 {
		cfg.SmallResponseMaxBytes = 16 * 1024
	}
	if cfg.ResponseWriteMinTimeoutMilliseconds == 0 {
		cfg.ResponseWriteMinTimeoutMilliseconds = 10000
	}
	if cfg.ResponseWriteMinBytesPerSecond == 0 {
		cfg.ResponseWriteMinBytesPerSecond = 1024 * 1024
	}
	return cfg
}
