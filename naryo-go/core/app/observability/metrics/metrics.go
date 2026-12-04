package metrics

const EventsMetricCounter MetricName = "naryo.events"
const FailuresMetricCounter MetricName = "naryo.failures"
const LastSlotUpdateMetricGauge MetricName = "naryo.solana.subscription.last_slot_update.timestamp"

const (
	FailureTypeAttr = "failureType"
	EventNameAttr   = "eventName"
	SuccessAttr     = "success"
	NodeIDAttr      = "nodeId"
)
