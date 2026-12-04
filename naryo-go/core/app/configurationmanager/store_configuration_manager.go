package configurationmanager

import (
	"context"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/store/feature"
)

type StoreConfigurationManager interface {
	CollectionConfigurationManager[store.Configuration]
}

// StoreFeature returns the node's active store feature, or the zero T if none.
func StoreFeature[T feature.Configuration](ctx context.Context, m StoreConfigurationManager, featureType feature.Type, nodeID uuid.UUID) (T, error) {
	var emptyConfig T
	storeConfigs, err := m.Load(ctx)
	if err != nil {
		return emptyConfig, err
	}
	var activeConfig *store.ActiveConfiguration
	for _, storeConfig := range storeConfigs {
		if storeConfig.NodeID() == nodeID && storeConfig.State() == store.StateActive {
			activeConfig = storeConfig.(*store.ActiveConfiguration)
			break
		}
	}
	if activeConfig == nil {
		return emptyConfig, nil
	}
	featureConfig, ok := activeConfig.Feature(featureType)
	if !ok {
		return emptyConfig, nil
	}
	return featureConfig.(T), nil
}
