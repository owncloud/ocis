module sbomgen

go 1.27.3

require (
	github.com/google/licensecheck v0.3.1
	github.com/pelletier/go-toml/v2 v2.4.3
	// pseudo-version after v0.6.0-rc3: the SPDX 3 API is not in a tagged release yet. Move to a tag once one has it.
	github.com/spdx/tools-golang v0.6.0-rc3.0.20261124154500-802d16bf13c3
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/anchore/go-struct-converter v0.2.1 // indirect
	github.com/cayleygraph/quad v1.3.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/piprate/json-gold v0.9.1 // indirect
	github.com/pquerna/cachecontrol v0.2.0 // indirect
)
