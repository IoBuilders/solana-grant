package descriptor

import (
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/broadcaster-kafka/domain/broadcaster"
)
import coredescriptor "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/descriptor"

type KafkaBroadcaster interface {
	coredescriptor.Descriptor[*broadcaster.KafkaBroadcaster]
}
