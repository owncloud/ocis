package config

import "time"

// App defines the available app configuration.
type App struct {
	Name           string `yaml:"name" env:"COLLABORATION_APP_NAME" desc:"The name of the app which is shown to the user. You can chose freely but you are limited to a single word without special characters or whitespaces. We recommend to use pascalCase like 'CollaboraOnline'." introductionVersion:"6.0.0"`
	Product        string `yaml:"product" env:"COLLABORATION_APP_PRODUCT" desc:"The WebOffice app, either Collabora, OnlyOffice, Microsoft365 or MicrosoftOfficeOnline." introductionVersion:"7.0.0"`
	ProductEdition string `yaml:"productedition" env:"COLLABORATION_APP_PRODUCT_EDITION" desc:"The WebOffice app edition defines the capabilities specific to the product such as CE - Community Edition, EE - Enterprise Edition DE - Developer Edition, etc. Currently supported values are limited to OnlyOffice and are: 'ce', 'ee' or 'de' and  default to empty which is equal to ce). See the documentation for more details." introductionVersion:"7.3.0"`
	Description    string `yaml:"description" env:"COLLABORATION_APP_DESCRIPTION" desc:"App description" introductionVersion:"6.0.0"`
	Icon           string `yaml:"icon" env:"COLLABORATION_APP_ICON" desc:"Icon for the app" introductionVersion:"6.0.0"`

	Addr     string `yaml:"addr" env:"COLLABORATION_APP_ADDR" desc:"The URL where the WOPI app is located, such as https://127.0.0.1:8080." introductionVersion:"6.0.0"`
	Insecure bool   `yaml:"insecure" env:"COLLABORATION_APP_INSECURE" desc:"Skip TLS certificate verification when connecting to the WOPI app" introductionVersion:"6.0.0"`

	DiscoveryRetryMaxElapsed time.Duration `yaml:"discovery_retry_max_elapsed" env:"COLLABORATION_APP_DISCOVERY_RETRY_MAX_ELAPSED" desc:"Maximum total time to wait for the WOPI app's /hosting/discovery endpoint to respond successfully when the collaboration service starts. The discovery request is retried with exponential backoff until this budget is exhausted. Set to 0 to disable retries and fail on the first error (e.g. '2m')." introductionVersion:"9.0.0"`
	DiscoveryRetryBaseDelay  time.Duration `yaml:"discovery_retry_base_delay" env:"COLLABORATION_APP_DISCOVERY_RETRY_BASE_DELAY" desc:"Base delay for exponential backoff between /hosting/discovery retries at startup (e.g. '500ms'). 0 uses the library default." introductionVersion:"9.0.0"`
	DiscoveryRetryMaxDelay   time.Duration `yaml:"discovery_retry_max_delay" env:"COLLABORATION_APP_DISCOVERY_RETRY_MAX_DELAY" desc:"Maximum delay cap for exponential backoff between /hosting/discovery retries at startup (e.g. '5s'). 0 uses the library default." introductionVersion:"9.0.0"`

	ProofKeys          ProofKeys `yaml:"proofkeys"`
	LicenseCheckEnable bool      `yaml:"licensecheckenable" env:"COLLABORATION_APP_LICENSE_CHECK_ENABLE" desc:"Enable license checking to edit files. Needs to be enabled when using Microsoft365 with the business flow." introductionVersion:"7.0.0"`
}

type ProofKeys struct {
	Disable  bool   `yaml:"disable" env:"COLLABORATION_APP_PROOF_DISABLE" desc:"Disable the proof keys verification" introductionVersion:"6.0.0"`
	Duration string `yaml:"duration" env:"COLLABORATION_APP_PROOF_DURATION" desc:"Duration for the proof keys to be cached in memory, using time.ParseDuration format. If the duration can't be parsed, we'll use the default 12h as duration" introductionVersion:"6.0.0"`
}
