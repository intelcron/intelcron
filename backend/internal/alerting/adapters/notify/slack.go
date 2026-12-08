package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// DefaultSlackURL is Slack's Web API; INTELCRON_SLACK_URL overrides it (tests, proxies).
const DefaultSlackURL = "https://slack.com/api"

// Slack posts Notifications with chat.postMessage and the Organization's bot token (scope chat:write); the
// Channel's target is the channel name (#name).
type Slack struct {
	BaseURL string
	HTTP    *http.Client
}

// NewSlack returns a Slack sender for baseURL (DefaultSlackURL when empty).
func NewSlack(baseURL string) Slack {
	if baseURL == "" {
		baseURL = DefaultSlackURL
	}
	return Slack{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: sendTimeout}}
}

// Send implements command.Sender.
func (s Slack) Send(ctx context.Context, channel string, creds domain.Credentials, n domain.Notification) error {
	body, err := json.Marshal(map[string]any{
		"channel": channel, "text": truncate(plain(n), 3000), "blocks": slackBlocks(n),
		"unfurl_links": false, "unfurl_media": false,
	})
	if err != nil {
		return fmt.Errorf("slack: encode the message: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL+"/chat.postMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("slack: cannot build the request")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+creds.Token)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return unreachable(ctx, "Slack")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		return domain.DeliveryError{
			Reason:     "Slack is rate limiting; it will be tried again.",
			Temporary:  true,
			RetryAfter: retryAfter(resp.Header),
		}
	}
	if resp.StatusCode >= 500 {
		return domain.DeliveryError{
			Reason:    "Slack answered HTTP " + strconv.Itoa(resp.StatusCode) + ".",
			Temporary: true,
		}
	}
	var answer struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil {
		return domain.DeliveryError{Reason: "Unexpected answer from Slack.", Temporary: true}
	}
	if answer.OK {
		return nil
	}
	return slackError(answer.Error, channel)
}

// slackError explains a chat.postMessage error code.
func slackError(code, channel string) error {
	switch code {
	case "not_in_channel":
		return domain.DeliveryError{Reason: "The Slack app is not in " + channel + ": invite it to the channel first."}
	case "channel_not_found":
		return domain.DeliveryError{Reason: "Slack has no channel " + channel + " that the app can see."}
	case "is_archived":
		return domain.DeliveryError{Reason: "The Slack channel " + channel + " is archived."}
	case "invalid_auth", "not_authed", "account_inactive", "token_revoked", "token_expired":
		return domain.DeliveryError{Reason: "Slack rejected the bot token."}
	case "missing_scope":
		return domain.DeliveryError{Reason: "The Slack app needs the chat:write scope."}
	case "ratelimited":
		return domain.DeliveryError{Reason: "Slack is rate limiting; it will be tried again.", Temporary: true}
	}
	return domain.DeliveryError{Reason: "Slack refused the message (" + code + ")."}
}

// unreachable is the error when a request did not get an answer (never the URL or token).
func unreachable(ctx context.Context, platform string) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	return domain.DeliveryError{Reason: platform + " could not be reached.", Temporary: true}
}

// retryAfter reads Retry-After in seconds.
func retryAfter(h http.Header) time.Duration {
	if secs, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return 0
}
