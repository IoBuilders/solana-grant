package broadcasterhttpsetup

import (
	"context"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-http/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-http/infrastructure/http_broadcaster_producer"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/configurationmanager"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/event_mapper"
)

type BroadcasterHttpModule struct {
	HttpBroadcasterProducer *httpbroadcasterproducer.HttpProducer
}

// Close releases the HTTP producer's idle keep-alive connections. Requests still in flight are not
// interrupted, but call it only after Naryo has stopped processing (every node runner has
// returned) so no new connection is opened afterwards. This ordering is the caller's
// responsibility and is not enforced here.
//
// Close is safe to call more than once (later calls are no-ops returning nil) and on a nil module,
// so it can be registered as a shutdown hook even when Setup failed.
func (m *BroadcasterHttpModule) Close(ctx context.Context) error {
	if m == nil || m.HttpBroadcasterProducer == nil {
		return nil
	}
	return m.HttpBroadcasterProducer.Close(ctx)
}

func Setup(
	ctx context.Context,
	httpConfigManager configurationmanager.HttpClientConfigurationManager,
	broadcasterConfigConfigManager configurationmanager.BroadcasterConfigurationConfigurationManager,
) (*BroadcasterHttpModule, error) {
	httpClient, err := httpConfigManager.Load(ctx)
	if err != nil {
		return nil, err
	}

	if err := broadcasterConfigConfigManager.RegisterMapper(
		ctx,
		broadcaster.TypeHTTP.String(),
		func(ctx context.Context, source corebroadcaster.Configuration) (corebroadcaster.Configuration, error) {
			return broadcaster.NewHTTPConfiguration(source)
		}); err != nil {
		return nil, err
	}

	httpProducer := httpbroadcasterproducer.NewHttpProducer(httpClient, eventmapper.NewEventToJsonMapper())

	return &BroadcasterHttpModule{
		HttpBroadcasterProducer: httpProducer,
	}, nil
}
