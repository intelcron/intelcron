package command

import (
	"context"
	"errors"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// DeliveryStore is the persistence of deliveries (adapters/postgres).
type DeliveryStore interface {
	// QueueDelivery stores a delivery and its send job in one transaction; a second one for the same rule and Run
	// is ignored (false).
	QueueDelivery(ctx context.Context, d domain.Delivery) (bool, error)
	// Delivery returns one delivery; domain.ErrNotFound when it is gone (its rule or Run was deleted).
	Delivery(ctx context.Context, id string) (domain.Delivery, error)
	MarkSent(ctx context.Context, id string) error
	// RecordAttempt counts a failed attempt that will be retried.
	RecordAttempt(ctx context.Context, id, reason string) error
	MarkFailed(ctx context.Context, id, reason string) error
}

// RetryError asks the job to try again: after After when the platform said how long, else with River's backoff.
type RetryError struct {
	Reason string
	After  time.Duration
}

func (e RetryError) Error() string { return e.Reason }

// SendDelivery sends one queued delivery (the send_alert job): with the Channel's kind and the Organization's
// credentials. A temporary failure is retried until the last attempt; any other failure, or the last attempt,
// marks it failed with the reason. Safe to repeat: a delivery that is sent or failed is not sent again.
type SendDelivery struct {
	Deliveries   DeliveryStore
	Channels     ChannelStore
	Integrations IntegrationResolver
	Senders      map[domain.ChannelKind]Sender
	// MaxAttempts ends the retries after this many attempts, counted on the delivery: a platform that keeps asking
	// to wait (a snoozed job does not count as an attempt of the job) still ends as failed (ADR-0014). 0: the
	// job's own count only.
	MaxAttempts int
}

// SendResult is what an attempt did, for the log line: the delivery's new Status (empty when there was nothing to
// send: it is gone or done), its Channel kind, the attempts so far and, unless sent, the Reason (safe to show).
type SendResult struct {
	Status   domain.DeliveryStatus
	Kind     domain.ChannelKind
	RunID    string
	RuleID   string
	Attempts int
	Reason   string
}

// couldNotSend is the reason recorded when a send failed without a reason that is safe to show.
const couldNotSend = "The message could not be sent."

// Handle returns RetryError for another attempt, nil otherwise (also when the delivery is gone or done); other
// errors are infrastructure failures, retried by the job. lastAttempt is the job's own last attempt.
func (s SendDelivery) Handle(ctx context.Context, id string, lastAttempt bool) (SendResult, error) {
	d, err := s.Deliveries.Delivery(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return SendResult{}, nil
	}
	if err != nil {
		return SendResult{}, err
	}
	if d.Status != domain.DeliveryQueued {
		return SendResult{}, nil
	}
	ch, err := s.Channels.Channel(ctx, d.OrgID, d.ChannelID)
	if errors.Is(err, domain.ErrNotFound) {
		return SendResult{}, nil
	}
	if err != nil {
		return SendResult{}, err
	}
	res := SendResult{Kind: ch.Kind, RunID: d.RunID, RuleID: d.RuleID, Attempts: d.Attempts + 1}
	lastAttempt = lastAttempt || (s.MaxAttempts > 0 && res.Attempts >= s.MaxAttempts)
	fail := func(reason string) (SendResult, error) {
		res.Status, res.Reason = domain.DeliveryFailed, reason
		return res, s.Deliveries.MarkFailed(ctx, id, reason)
	}
	sender, ok := s.Senders[ch.Kind]
	if !ok {
		return fail(domain.NotSetUpError{Kind: ch.Kind}.Error())
	}
	creds, err := s.Integrations.Credentials(ctx, d.OrgID, ch.Kind)
	var notSetUp domain.NotSetUpError
	switch {
	case errors.As(err, &notSetUp), errors.Is(err, domain.ErrCannotDecrypt):
		return fail(err.Error())
	case err != nil:
		return SendResult{}, err
	}
	err = sender.Send(ctx, ch.Target, creds, d.Notification)
	var delivery domain.DeliveryError
	refused := errors.As(err, &delivery)
	switch {
	case err == nil:
		res.Status = domain.DeliverySent
		return res, s.Deliveries.MarkSent(ctx, id)
	case refused && (!delivery.Temporary || lastAttempt):
		return fail(delivery.Reason)
	case refused:
		res.Status, res.Reason = domain.DeliveryQueued, delivery.Reason
		if err := s.Deliveries.RecordAttempt(ctx, id, delivery.Reason); err != nil {
			return SendResult{}, err
		}
		return res, RetryError{Reason: delivery.Reason, After: delivery.RetryAfter}
	case ctx.Err() != nil:
		return SendResult{}, ctx.Err()
	case lastAttempt:
		return fail(couldNotSend)
	}
	// Not explained by the sender: recorded like a temporary failure, and retried by the job with err.
	res.Status, res.Reason = domain.DeliveryQueued, couldNotSend
	if rerr := s.Deliveries.RecordAttempt(ctx, id, couldNotSend); rerr != nil {
		return SendResult{}, rerr
	}
	return res, err
}
