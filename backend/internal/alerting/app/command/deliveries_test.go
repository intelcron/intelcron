package command_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

type fakeDeliveries struct {
	d        domain.Delivery
	found    bool
	sent     bool
	attempts []string
	failed   string
}

func (f *fakeDeliveries) QueueDelivery(context.Context, domain.Delivery) (bool, error) {
	return true, nil
}
func (f *fakeDeliveries) Delivery(context.Context, string) (domain.Delivery, error) {
	if !f.found {
		return domain.Delivery{}, domain.ErrNotFound
	}
	return f.d, nil
}
func (f *fakeDeliveries) MarkSent(context.Context, string) error { f.sent = true; return nil }
func (f *fakeDeliveries) RecordAttempt(_ context.Context, _, reason string) error {
	f.attempts = append(f.attempts, reason)
	return nil
}
func (f *fakeDeliveries) MarkFailed(_ context.Context, _, reason string) error {
	f.failed = reason
	return nil
}

type fakeChannels struct{ ch domain.Channel }

func (f fakeChannels) Channel(context.Context, string, string) (domain.Channel, error) {
	return f.ch, nil
}
func (f fakeChannels) CreateChannel(context.Context, domain.Channel, string) (domain.Channel, error) {
	return domain.Channel{}, nil
}
func (f fakeChannels) UpdateChannel(context.Context, domain.Channel) (domain.Channel, error) {
	return domain.Channel{}, nil
}
func (f fakeChannels) DeleteChannel(context.Context, string, string) error { return nil }

type noTokens struct{}

func (noTokens) StoredTokens(context.Context, string) ([]domain.StoredToken, error)   { return nil, nil }
func (noTokens) StoreToken(context.Context, string, string, domain.StoredToken) error { return nil }
func (noTokens) RemoveToken(context.Context, string, domain.IntegrationKind) error    { return nil }

type fakeSender struct {
	err   error
	calls int
	got   domain.Notification
}

func (f *fakeSender) Send(_ context.Context, _ string, _ domain.Credentials, n domain.Notification) error {
	f.calls++
	f.got = n
	return f.err
}

const fakeToken = "xoxb-env" //nolint:gosec // G101: a fake token for tests

func TestSendDelivery(t *testing.T) {
	setup := func(kind domain.ChannelKind, sendErr error) (*fakeDeliveries, *fakeSender, command.SendDelivery) {
		d := &fakeDeliveries{found: true, d: domain.Delivery{
			ID:           "d1",
			OrgID:        "org",
			ChannelID:    "c1",
			Status:       domain.DeliveryQueued,
			Notification: domain.Notification{Title: "New hit"},
		}}
		s := &fakeSender{err: sendErr}
		return d, s, command.SendDelivery{
			Deliveries: d, Channels: fakeChannels{domain.Channel{ID: "c1", Kind: kind, Target: "#cti"}},
			Integrations: command.IntegrationResolver{
				Store: noTokens{}, Email: domain.EmailState{Configured: true},
				Env: func(k string) string { return map[string]string{"SLACK_BOT_TOKEN": fakeToken}[k] },
			},
			Senders: map[domain.ChannelKind]command.Sender{domain.Slack: s, domain.Email: s, domain.Mattermost: s},
		}
	}
	ctx := t.Context()

	d, s, send := setup(domain.Slack, nil)
	res, err := send.Handle(ctx, "d1", false)
	if err != nil || !d.sent || s.got.Title != "New hit" || res.Status != domain.DeliverySent ||
		res.Kind != domain.Slack || res.Attempts != 1 {
		t.Errorf("sent: %v %+v %+v", err, d, res)
	}

	d, _, send = setup(
		domain.Slack,
		domain.DeliveryError{Reason: "Slack is rate limiting", Temporary: true, RetryAfter: 30 * time.Second},
	)
	var retry command.RetryError
	res, err = send.Handle(ctx, "d1", false)
	if !errors.As(err, &retry) || retry.After != 30*time.Second || len(d.attempts) != 1 || d.failed != "" ||
		res.Status != domain.DeliveryQueued || res.Reason != "Slack is rate limiting" {
		t.Errorf("temporary: %v %+v %+v", err, d, res)
	}
	// A platform that keeps asking to wait snoozes the job, which does not count as a job attempt: the delivery's
	// own count still ends it.
	send.MaxAttempts = 8
	d.d.Attempts = 7
	res, err = send.Handle(ctx, "d1", false)
	if err != nil || d.failed != "Slack is rate limiting" || res.Status != domain.DeliveryFailed || res.Attempts != 8 {
		t.Errorf("temporary, out of attempts: %v %+v %+v", err, d, res)
	}
	d, _, send = setup(domain.Slack, domain.DeliveryError{Reason: "Slack answered HTTP 502.", Temporary: true})
	if _, err := send.Handle(ctx, "d1", true); err != nil || d.failed != "Slack answered HTTP 502." {
		t.Errorf("temporary on the last attempt: %v %+v", err, d)
	}
	d, _, send = setup(domain.Slack, domain.DeliveryError{Reason: "Slack rejected the bot token."})
	_, err = send.Handle(ctx, "d1", false)
	if err != nil || d.failed != "Slack rejected the bot token." || len(d.attempts) != 0 {
		t.Errorf("permanent: %v %+v", err, d)
	}
	// A failure the sender does not explain is recorded as an attempt, and retried by the job.
	unexplained := errors.New("connection reset")
	d, _, send = setup(domain.Slack, unexplained)
	res, err = send.Handle(ctx, "d1", false)
	if !errors.Is(err, unexplained) || len(d.attempts) != 1 || d.attempts[0] != "The message could not be sent." ||
		res.Status != domain.DeliveryQueued {
		t.Errorf("unexplained: %v %+v %+v", err, d, res)
	}

	// Mattermost without a token: failed at once, nothing sent.
	d, s, send = setup(domain.Mattermost, nil)
	_, err = send.Handle(ctx, "d1", false)
	if err != nil || s.calls != 0 || d.failed != (domain.NotSetUpError{Kind: domain.Mattermost}).Error() {
		t.Errorf("not set up: %v %+v", err, d)
	}
	// Its token from MATTERMOST_BOT_TOKEN but no MATTERMOST_URL: the reason names the variable.
	d, _, send = setup(domain.Mattermost, nil)
	send.Integrations.Env = func(k string) string { return map[string]string{"MATTERMOST_BOT_TOKEN": "mm"}[k] }
	if _, err := send.Handle(ctx, "d1", false); err != nil || !strings.Contains(d.failed, "MATTERMOST_URL") {
		t.Errorf("no server address: %v %q", err, d.failed)
	}

	// Gone or done: nothing to do.
	d, s, send = setup(domain.Slack, nil)
	d.found = false
	if res, err := send.Handle(ctx, "d1", false); err != nil || s.calls != 0 || res.Status != "" {
		t.Errorf("gone: %v", err)
	}
	d, s, send = setup(domain.Slack, nil)
	d.d.Status = domain.DeliverySent
	if _, err := send.Handle(ctx, "d1", false); err != nil || s.calls != 0 {
		t.Errorf("already sent: %v", err)
	}
}
