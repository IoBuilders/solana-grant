package broadcaster

import (
	"fmt"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/google/uuid"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

// HTTPConfiguration is where an HTTP broadcaster posts its events. It has no
// retry settings: the producer sends each request once and leaves retries to
// the subscriber and RetryablePermanentTrigger.
type HTTPConfiguration struct {
	id       uuid.UUID
	Endpoint *common.ConnectionEndpoint
}

type httpConfigurationAdditionalProps struct {
	Endpoint struct {
		URL string `mapstructure:"url"`
	} `mapstructure:"endpoint"`
}

// NewHTTPConfiguration builds an HTTP Configuration, parsing its endpoint out
// of domain.AdditionalProperties() (the "endpoint" key carried through from the
// raw broadcaster configuration).
func NewHTTPConfiguration(domain corebroadcaster.Configuration) (*HTTPConfiguration, error) {
	rawAdditionalProps := domain.AdditionalProperties()

	var additionalProps httpConfigurationAdditionalProps
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		DecodeHook: mapstructure.StringToTimeDurationHookFunc(),
		Result:     &additionalProps,
	})
	if err != nil {
		return nil, err
	}
	if err := decoder.Decode(rawAdditionalProps); err != nil {
		return nil, err
	}

	endpoint, err := common.NewConnectionEndpointFromURL(additionalProps.Endpoint.URL)
	if err != nil {
		return nil, err
	}

	c := &HTTPConfiguration{
		id:       domain.ID(),
		Endpoint: endpoint,
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c HTTPConfiguration) ID() uuid.UUID {
	return c.id
}

func (c HTTPConfiguration) Type() corebroadcaster.Type {
	return TypeHTTP
}

func (c HTTPConfiguration) Validate() error {
	if c.id == uuid.Nil {
		return domainerrors.NewEmptyFieldError("ID", "HTTPConfiguration")
	}
	if c.Endpoint == nil || strings.TrimSpace(c.Endpoint.URL()) == "" {
		return domainerrors.NewEmptyFieldError("Endpoint", "HTTPConfiguration")
	}
	switch scheme := c.Endpoint.Scheme(); scheme {
	case "http", "https":
		return nil
	default:
		return domainerrors.NewInvalidFieldError(
			"Endpoint", "HTTPConfiguration",
			fmt.Sprintf("invalid scheme %q for an HTTP broadcaster, must be http or https", scheme),
		)
	}
}

func (c HTTPConfiguration) AdditionalProperties() map[string]interface{} {
	var props httpConfigurationAdditionalProps
	props.Endpoint.URL = c.Endpoint.URL()

	additionalProperties := make(map[string]interface{})
	if err := mapstructure.Decode(props, &additionalProperties); err != nil {
		return nil
	}
	return additionalProperties
}

var _ corebroadcaster.Configuration = (*HTTPConfiguration)(nil)
