package broadcasterproducer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rabbitmq/amqp091-go"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/broadcast"
	coremapping "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/mapping"
	corebroadcaster "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/broadcaster/target"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/event_mapper"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-rabbitmq/domain/broadcaster"
)

const contentType = "application/json"

type publisher interface {
	PublishWithContext(ctx context.Context, exchange, key string, mandatory, immediate bool, msg amqp091.Publishing) error
	Close() error
}

// connection is the part of *amqp091.Connection the producer needs once its channel is open:
// closing it, with or without a deadline.
type connection interface {
	Close() error
	CloseDeadline(deadline time.Time) error
}

type RabbitMQBroadcasterProducer struct {
	channel    publisher
	connection connection
	mapper     coremapping.Mapper[eventmapper.BlockchainEventSource, []byte]
	closeOnce  sync.Once
}

func NewRabbitMQBroadcasterProducer(rabbitMQBroadcaster *broadcaster.RabbitMQBroadcaster, mapper coremapping.Mapper[eventmapper.BlockchainEventSource, []byte]) (*RabbitMQBroadcasterProducer, error) {
	conn, err := dial(rabbitMQBroadcaster)
	if err != nil {
		return nil, fmt.Errorf("connecting to rabbitmq: %w", err)
	}

	channel, err := conn.Channel()
	if err != nil {
		err = fmt.Errorf("opening rabbitmq channel: %w", err)
		if cerr := ignoreClosed(conn.Close()); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing rabbitmq connection: %w", cerr))
		}
		return nil, err
	}

	return &RabbitMQBroadcasterProducer{channel: channel, connection: conn, mapper: mapper}, nil
}

// Close closes the producer's channel and then its connection, returning both errors joined.
// If ctx has a deadline it bounds the connection's close handshake (amqp091's CloseDeadline);
// closing the channel does not observe ctx. A channel or connection the broker has already closed
// is not reported as an error.
//
// Call it only after nothing can call Produce any more: a publish racing Close fails. Close is safe
// to call more than once; later calls are no-ops returning nil.
func (p *RabbitMQBroadcasterProducer) Close(ctx context.Context) error {
	var err error
	p.closeOnce.Do(func() {
		var errs []error
		if p.channel != nil {
			if cerr := ignoreClosed(p.channel.Close()); cerr != nil {
				errs = append(errs, fmt.Errorf("closing rabbitmq channel: %w", cerr))
			}
		}
		if p.connection != nil {
			if cerr := ignoreClosed(closeConnection(ctx, p.connection)); cerr != nil {
				errs = append(errs, fmt.Errorf("closing rabbitmq connection: %w", cerr))
			}
		}
		err = errors.Join(errs...)
	})
	return err
}

func closeConnection(ctx context.Context, c connection) error {
	if deadline, ok := ctx.Deadline(); ok {
		return c.CloseDeadline(deadline)
	}
	return c.Close()
}

// ignoreClosed drops amqp091.ErrClosed: the channel or connection is already closed, which is
// what Close wants.
func ignoreClosed(err error) error {
	if errors.Is(err, amqp091.ErrClosed) {
		return nil
	}
	return err
}

func (p *RabbitMQBroadcasterProducer) Produce(ctx context.Context, b corebroadcaster.Broadcaster, configuration corebroadcaster.Configuration, e event.Event) error {
	rabbitMQConfiguration, ok := configuration.(*broadcaster.RabbitMQConfiguration)
	if !ok {
		return fmt.Errorf("unsupported configuration %T for the rabbitmq producer", configuration)
	}

	payload, err := p.mapper.Map(eventmapper.BlockchainEventSource{Event: e, Broadcaster: b})
	if err != nil {
		return err
	}

	var errs []error
	for _, destination := range b.Target.Destinations() {
		routingKey, err := routingKeyFor(e, destination, b.Target.Type())
		if err != nil {
			errs = append(errs, fmt.Errorf("destination %s: %w", destination, err))
			continue
		}
		if err := p.publish(ctx, payload, rabbitMQConfiguration.Exchange, routingKey); err != nil {
			errs = append(errs, fmt.Errorf("exchange %s, routing key %s: %w", rabbitMQConfiguration.Exchange, routingKey, err))
		}
	}

	return errors.Join(errs...)
}

func (p *RabbitMQBroadcasterProducer) publish(ctx context.Context, payload []byte, exchange broadcaster.Exchange, routingKey broadcaster.RoutingKey) error {
	return p.channel.PublishWithContext(ctx, exchange.String(), routingKey.String(), false, false, amqp091.Publishing{
		ContentType: contentType,
		Body:        payload,
	})
}

// routingKeyFor builds "<destination>.<key>", where key identifies e: the slot
// for a block, the signature for a transaction, and "<eventName>.<programId>"
// for a contract event, or just "<programId>" when routed through a FILTER target.
func routingKeyFor(e event.Event, destination target.Destination, targetType target.Type) (broadcaster.RoutingKey, error) {
	var key string
	switch ev := e.(type) {
	case event.SolanaContractEvent:
		if targetType == target.TypeFilter {
			key = ev.ProgramID()
		} else {
			key = ev.EventName() + "." + ev.ProgramID()
		}
	case event.SolanaBlockEvent:
		key = strconv.FormatUint(ev.Slot(), 10)
	case event.SolanaTransactionEvent:
		key = ev.Signature()
	default:
		return "", fmt.Errorf("unsupported event type %T", e)
	}
	return broadcaster.NewRoutingKey(destination.String() + "." + key)
}

func (p *RabbitMQBroadcasterProducer) Supports(t corebroadcaster.Type) bool {
	return t == broadcaster.TypeRabbitMQ
}

func dial(b *broadcaster.RabbitMQBroadcaster) (*amqp091.Connection, error) {
	if !b.TLSEnabled {
		return amqp091.Dial(amqpURI(b, "amqp"))
	}

	minVersion, err := tlsMinVersion(b.TLSAlgorithm)
	if err != nil {
		return nil, err
	}

	return amqp091.DialTLS(amqpURI(b, "amqps"), &tls.Config{
		ServerName: b.Host,
		MinVersion: minVersion,
	})
}

func amqpURI(b *broadcaster.RabbitMQBroadcaster, scheme string) string {
	u := url.URL{
		Scheme: scheme,
		User:   url.UserPassword(b.Username, b.Password),
		Host:   b.Host + ":" + strconv.Itoa(b.Port),
	}
	if vhost := strings.TrimPrefix(b.VirtualHost, "/"); vhost != "" {
		u.Path = "/" + vhost
	}
	return u.String()
}

func tlsMinVersion(algorithm broadcaster.TLSAlgorithm) (uint16, error) {
	switch algorithm {
	case broadcaster.TLSAlgorithmTLS12:
		return tls.VersionTLS12, nil
	case broadcaster.TLSAlgorithmTLS13:
		return tls.VersionTLS13, nil
	default:
		return 0, fmt.Errorf("unsupported TLS algorithm %q", algorithm)
	}
}

var (
	_ broadcast.Producer = (*RabbitMQBroadcasterProducer)(nil)
	_ publisher          = (*amqp091.Channel)(nil)
	_ connection         = (*amqp091.Connection)(nil)
)
