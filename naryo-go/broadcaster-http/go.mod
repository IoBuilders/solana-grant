module gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-http

go 1.26.1

require (
	github.com/go-viper/mapstructure/v2 v2.5.0
	github.com/google/uuid v1.6.0
	github.com/stretchr/testify v1.12.1
	gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core v0.0.0
)

require (
	github.com/stretchr/objx v0.5.3 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
)

replace gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core => ../core
