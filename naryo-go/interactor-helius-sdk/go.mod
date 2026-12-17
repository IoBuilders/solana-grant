module gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/interactor-helius-sdk

go 1.26.1

require (
	github.com/google/uuid v1.6.0
	github.com/helius-labs/laserstream-sdk/go v0.5.0
	github.com/mr-tron/base58 v1.3.0
	github.com/stretchr/testify v1.12.1
	gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core v0.0.0
	google.golang.org/grpc v1.75.0
)

require (
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/net v0.43.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20250826171959-ef028d996bc1 // indirect
	google.golang.org/protobuf v1.36.9 // indirect
)

replace gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core => ../core
