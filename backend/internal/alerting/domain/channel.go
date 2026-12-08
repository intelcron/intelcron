package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ChannelKind is where a Channel sends Alerts.
type ChannelKind string

// The ChannelKind values.
const (
	Email      ChannelKind = "email"
	Slack      ChannelKind = "slack"
	Mattermost ChannelKind = "mattermost"
)

// Channel is a named notification destination of the Organization (docs/PRODUCT.md: Channel).
type Channel struct {
	ID, OrgID, Name      string
	Kind                 ChannelKind
	Target               string
	CreatedAt, UpdatedAt time.Time
	// LastDelivery is its latest delivery, if any (listings only).
	LastDelivery *LastDelivery
	// Rules counts the Alert rules that use the Channel (listings only).
	Rules int
}

// ChannelChange holds the fields to change; nil fields stay as they are.
type ChannelChange struct {
	Name, Target *string
	Kind         *ChannelKind
}

// MaxChannelNameLength is the longest Channel name, in characters.
const MaxChannelNameLength = 100

// Errors of the alerting context.
var (
	ErrNotFound         = errors.New("not found")
	ErrChannelNameTaken = errors.New("a Channel with this name already exists")
)

// ChannelInUseError reports that a Channel cannot be deleted while Alert rules use it.
type ChannelInUseError struct{ Rules int }

func (e ChannelInUseError) Error() string {
	if e.Rules == 1 {
		return "1 Alert rule uses this Channel. Point it to another Channel or remove it first."
	}
	return fmt.Sprintf("%d Alert rules use this Channel. Point them to another Channel or remove them first.", e.Rules)
}

// InvalidFieldError says which input field is not accepted (Field is a JSON Pointer, e.g. "/target").
type InvalidFieldError struct{ Field, Reason string }

func (e InvalidFieldError) Error() string { return e.Reason }

var (
	emailPattern      = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	slackPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)
	mattermostPattern = regexp.MustCompile(`^[a-z0-9]{26}$`)
)

// CheckChannel trims and checks a Channel: a name, and a target that fits its kind (one email address; a
// Slack channel name, stored as #name; a Mattermost channel id of 26 lowercase letters and digits).
func CheckChannel(c Channel) (Channel, error) {
	c.Name = strings.TrimSpace(c.Name)
	c.Target = strings.TrimSpace(c.Target)
	switch {
	case c.Name == "":
		return c, InvalidFieldError{Field: "/name", Reason: "Enter a name."}
	case utf8.RuneCountInString(c.Name) > MaxChannelNameLength:
		return c, InvalidFieldError{
			Field:  "/name",
			Reason: fmt.Sprintf("A name has at most %d characters.", MaxChannelNameLength),
		}
	}
	switch c.Kind {
	case Email:
		if c.Target == "" {
			return c, InvalidFieldError{Field: "/target", Reason: "Enter an email address."}
		}
		if len(c.Target) > 320 || !emailPattern.MatchString(c.Target) {
			return c, InvalidFieldError{Field: "/target", Reason: "Enter a valid email address."}
		}
	case Slack:
		name := strings.TrimPrefix(c.Target, "#")
		if name == "" {
			return c, InvalidFieldError{Field: "/target", Reason: "Enter a Slack channel name."}
		}
		if !slackPattern.MatchString(name) {
			return c, InvalidFieldError{
				Field:  "/target",
				Reason: "Slack channel names use lowercase letters, digits, - _ and . (no spaces).",
			}
		}
		c.Target = "#" + name
	case Mattermost:
		if c.Target == "" {
			return c, InvalidFieldError{Field: "/target", Reason: "Enter a Mattermost channel id."}
		}
		if !mattermostPattern.MatchString(c.Target) {
			return c, InvalidFieldError{
				Field: "/target",
				Reason: fmt.Sprintf(
					"A Mattermost channel id has 26 lowercase letters and digits; this one has %d characters.",
					utf8.RuneCountInString(c.Target),
				),
			}
		}
	default:
		return c, InvalidFieldError{Field: "/kind", Reason: "Choose email, slack or mattermost."}
	}
	return c, nil
}

// ApplyChannelChange returns c with the change applied and checked.
func ApplyChannelChange(c Channel, ch ChannelChange) (Channel, error) {
	if ch.Name != nil {
		c.Name = *ch.Name
	}
	if ch.Kind != nil {
		c.Kind = *ch.Kind
	}
	if ch.Target != nil {
		c.Target = *ch.Target
	}
	return CheckChannel(c)
}
