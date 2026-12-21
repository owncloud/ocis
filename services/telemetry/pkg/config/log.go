package config

// Log defines the available log configuration.
type Log struct {
	Level  string `yaml:"level" env:"OCIS_LOG_LEVEL;TELEMETRY_LOG_LEVEL" desc:"The log level. Valid values are: 'panic', 'fatal', 'error', 'warn', 'info', 'debug', 'trace'." introductionVersion:"9.1.0"`
	Pretty bool   `yaml:"pretty" env:"OCIS_LOG_PRETTY;TELEMETRY_LOG_PRETTY" desc:"Activates pretty log output." introductionVersion:"9.1.0"`
	Color  bool   `yaml:"color" env:"OCIS_LOG_COLOR;TELEMETRY_LOG_COLOR" desc:"Activates colorized log output." introductionVersion:"9.1.0"`
	File   string `yaml:"file" env:"OCIS_LOG_FILE;TELEMETRY_LOG_FILE" desc:"The path to the log file. Activates logging to this file if set." introductionVersion:"9.1.0"`
}
