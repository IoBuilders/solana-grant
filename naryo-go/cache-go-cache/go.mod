module gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/cache-go-cache

go 1.26.1

require (
	github.com/patrickmn/go-cache v2.1.0+incompatible
	github.com/stretchr/testify v1.12.1
	gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core v0.0.0
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

replace gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core => ../core
