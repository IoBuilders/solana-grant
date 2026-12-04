package broadcasterkafkasetup

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-kafka/app/configurationmanager"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-kafka/app/sourceprovider"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-kafka/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-kafka/infrastructure/broadcaster_producer"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-kafka/infrastructure/config"
	coreconfigurationmanager "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/event_mapper"

	coreconfig "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/config"
)

type BroadcasterKafkaModule struct {
	KafkaBroadcasterProducer *broadcasterproducer.KafkaBroadcasterProducer
}

// Close releases the Kafka producer and its broker connections.
//
// Call it only after Naryo has stopped processing (every node runner has returned): closing
// earlier makes in-flight broadcasts fail. This ordering is the caller's responsibility and is not
// enforced here.
//
// Close is safe to call more than once (later calls are no-ops returning nil) and on a nil module,
// so it can be registered as a shutdown hook even when Setup failed.
func (m *BroadcasterKafkaModule) Close(ctx context.Context) error {
	if m == nil || m.KafkaBroadcasterProducer == nil {
		return nil
	}
	return m.KafkaBroadcasterProducer.Close(ctx)
}

func Setup(ctx context.Context, applicationYml string, rootProperty string, broadcasterConfigConfigManager coreconfigurationmanager.BroadcasterConfigurationConfigurationManager) (*BroadcasterKafkaModule, error) {
	kafkaBroadcaster, err := loadKafkaBroadcaster(ctx, applicationYml, rootProperty)
	if err != nil {
		return nil, err
	}

	if err := broadcasterConfigConfigManager.RegisterMapper(
		ctx,
		broadcaster.TypeKafka.String(),
		func(ctx context.Context, source corebroadcaster.Configuration) (corebroadcaster.Configuration, error) {
			return source, nil
		}); err != nil {
		return nil, err
	}

	kafkaBroadcasterProducer, err := broadcasterproducer.NewKafkaBroadcasterProducer(kafkaBroadcaster, eventmapper.NewEventToJsonMapper())
	if err != nil {
		return nil, err
	}

	return &BroadcasterKafkaModule{
		KafkaBroadcasterProducer: kafkaBroadcasterProducer,
	}, nil
}

func loadKafkaBroadcaster(ctx context.Context, applicationYml string, rootProperty string) (*broadcaster.KafkaBroadcaster, error) {
	envProperties, err := coreconfig.LoadConfig[config.KafkaEnvironmentProperties](ctx, applicationYml, rootProperty)
	if err != nil {
		return nil, err
	}

	envKafkaBroadcasterSourceProvider := config.NewEnvKafkaBroadcasterSourceProvider(envProperties)
	kafkaBroadcasterConfigManager := configurationmanager.NewDefaultKafkaBroadcasterConfigurationManager([]sourceprovider.KafkaBroadcasterSourceProvider{envKafkaBroadcasterSourceProvider})

	return kafkaBroadcasterConfigManager.Load(ctx)
}
