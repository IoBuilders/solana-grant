package descriptor

import "gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/httpclient"

type HttpClient interface {
	Descriptor[*httpclient.HttpClient]
}
