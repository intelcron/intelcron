package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckToken(t *testing.T) {
	stored, token, err := CheckToken(Slack, "  xoxb-1234-abcd  ", "")
	if err != nil || token != "xoxb-1234-abcd" || stored.Last4 != "abcd" || stored.ServerURL != "" {
		t.Fatalf("Slack: %+v %q %v", stored, token, err)
	}
	stored, _, err = CheckToken(Mattermost, "abc123def", " https://chat.example.org/ ")
	if err != nil || stored.ServerURL != "https://chat.example.org" {
		t.Fatalf("Mattermost: %+v %v", stored, err)
	}
	s, _, err := CheckToken(Mattermost, "abc", "https://example.org/mattermost")
	if err != nil || s.ServerURL != "https://example.org/mattermost" {
		t.Errorf("a server under a subpath: %+v %v", s, err)
	}
	for _, c := range []struct {
		kind          IntegrationKind
		token, server string
		field         string
	}{
		{Email, "x", "", "/kind"},
		{Slack, " ", "", "/token"},
		{Slack, "xoxp-user-token", "", "/token"},
		{Slack, "xoxb-with space", "", "/token"},
		{Slack, "xoxb-" + strings.Repeat("a", MaxTokenLength), "", "/token"},
		{Mattermost, "abc", "", "/serverUrl"},
		{Mattermost, "abc", "ftp://chat.example.org", "/serverUrl"},
		{Mattermost, "abc", "https://user:pw@chat.example.org", "/serverUrl"},
		{Mattermost, "abc", "https://chat.example.org/?x=1", "/serverUrl"},
	} {
		var invalid InvalidFieldError
		if _, _, err := CheckToken(c.kind, c.token, c.server); !errors.As(err, &invalid) || invalid.Field != c.field {
			t.Errorf("%s %q %q: %v, want %s", c.kind, c.token, c.server, err, c.field)
		}
	}
	if Last4("ab") != "ab" || TokenEnvVar(Slack) != "SLACK_BOT_TOKEN" ||
		TokenEnvVar(Mattermost) != "MATTERMOST_BOT_TOKEN" {
		t.Error("Last4 or env var names")
	}
	if string(TokenAssociatedData("org", Slack)) == string(TokenAssociatedData("org", Mattermost)) {
		t.Error("associated data must differ per kind")
	}
	if !strings.Contains(NotSetUpError{Kind: Email}.Error(), "INTELCRON_SMTP_HOST") {
		t.Error("email not set up names the variable")
	}
}
