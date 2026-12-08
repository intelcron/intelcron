package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// Mattermost posts Notifications with POST /api/v4/posts and the Organization's bot token on its server; the
// Channel's target is the channel id.
type Mattermost struct{ HTTP *http.Client }

// NewMattermost returns a Mattermost sender.
func NewMattermost() Mattermost { return Mattermost{HTTP: &http.Client{Timeout: sendTimeout}} }

// Send implements command.Sender.
func (m Mattermost) Send(ctx context.Context, channelID string, creds domain.Credentials, n domain.Notification) error {
	body, err := json.Marshal(map[string]any{"channel_id": channelID, "message": markdown(n)})
	if err != nil {
		return fmt.Errorf("mattermost: encode the message: %w", err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(creds.ServerURL, "/")+"/api/v4/posts",
		bytes.NewReader(body),
	)
	if err != nil {
		return domain.DeliveryError{Reason: "The Mattermost server address is not valid."}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+creds.Token)
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return unreachable(ctx, "Mattermost")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK {
		return nil
	}
	var answer struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&answer)
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return domain.DeliveryError{Reason: "Mattermost rejected the bot token."}
	case resp.StatusCode == http.StatusForbidden:
		return domain.DeliveryError{
			Reason: "The Mattermost bot cannot post in this channel: add it to the channel first.",
		}
	case resp.StatusCode == http.StatusNotFound:
		return domain.DeliveryError{Reason: "Mattermost has no channel with this id (or the server address is wrong)."}
	case resp.StatusCode == http.StatusTooManyRequests:
		return domain.DeliveryError{
			Reason:     "Mattermost is rate limiting; it will be tried again.",
			Temporary:  true,
			RetryAfter: retryAfter(resp.Header),
		}
	case resp.StatusCode >= 500:
		return domain.DeliveryError{
			Reason:    "Mattermost answered HTTP " + strconv.Itoa(resp.StatusCode) + ".",
			Temporary: true,
		}
	}
	if msg := strings.TrimSpace(answer.Message); msg != "" {
		return domain.DeliveryError{Reason: "Mattermost refused the message: " + truncate(msg, 200)}
	}
	return domain.DeliveryError{Reason: "Mattermost refused the message (HTTP " + strconv.Itoa(resp.StatusCode) + ")."}
}
