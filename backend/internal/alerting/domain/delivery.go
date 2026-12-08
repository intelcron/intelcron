package domain

import "time"

// DeliveryStatus is where a delivery stands: queued (also while retrying), sent or failed.
type DeliveryStatus string

// The DeliveryStatus values.
const (
	DeliveryQueued DeliveryStatus = "queued"
	DeliverySent   DeliveryStatus = "sent"
	DeliveryFailed DeliveryStatus = "failed"
)

// Delivery is one message to a Channel: the Alerts of one Alert rule for one Run, grouped (ADR-0014). It keeps the
// message as it is sent, so a retry sends the same message.
type Delivery struct {
	ID, OrgID, RuleID, RunID, ChannelID string
	// Alerts is how many Alerts the message reports.
	Alerts       int
	Notification Notification
	Status       DeliveryStatus
	Attempts     int
	LastError    string
}

// LastDelivery is a Channel's latest delivery, for Settings → Channels.
type LastDelivery struct {
	Status DeliveryStatus
	At     time.Time
	Error  string
}
