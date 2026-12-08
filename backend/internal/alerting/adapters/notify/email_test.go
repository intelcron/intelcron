package notify

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// TestEmail sends through a real Mailpit (the dev mail server of compose.dev.yaml) and reads the message back.
func TestEmail(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx := t.Context()
	mailpit, err := testcontainers.Run(ctx, "axllent/mailpit:v1.34.0",
		testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp")),
	)
	testcontainers.CleanupContainer(t, mailpit)
	if err != nil {
		t.Fatal(err)
	}
	host, err := mailpit.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	smtpPort, _ := mailpit.MappedPort(ctx, "1025/tcp")
	apiPort, _ := mailpit.MappedPort(ctx, "8025/tcp")
	port, _ := strconv.Atoi(smtpPort.Port())

	e := Email{Server: SMTPServer{Host: host, Port: port, From: "intelcron@example.org", TLS: "none"}}
	if err := e.Send(ctx, "cti@example.org", domain.Credentials{}, alert()); err != nil {
		t.Fatal(err)
	}
	messages := "http://" + host + ":" + apiPort.Port() + "/api/v1/messages"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, messages, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var list struct {
		Messages []struct {
			Subject string `json:"Subject"`
			Snippet string `json:"Snippet"`
			From    struct {
				Address string `json:"Address"`
			} `json:"From"`
			To []struct {
				Address string `json:"Address"`
			} `json:"To"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil || len(list.Messages) != 1 {
		t.Fatalf("messages: %+v %v", list, err)
	}
	m := list.Messages[0]
	if m.Subject != "[TLP:AMBER] New hit on S7 (NL)" || m.From.Address != "intelcron@example.org" || len(m.To) != 1 ||
		m.To[0].Address != "cti@example.org" || !strings.Contains(m.Snippet, "tlp:amber") {
		t.Errorf("message: %+v", m)
	}

	// A mail server that requires TLS it does not offer fails with a reason, not a hang.
	e.Server.TLS = "starttls"
	var d domain.DeliveryError
	err = e.Send(ctx, "cti@example.org", domain.Credentials{}, alert())
	if !errors.As(err, &d) || !strings.Contains(d.Reason, "INTELCRON_SMTP_TLS") {
		t.Errorf("no STARTTLS: %v", err)
	}
	e.Server = SMTPServer{Host: "127.0.0.1", Port: 1, From: "intelcron@example.org", TLS: "none"}
	if err := e.Send(ctx, "cti@example.org", domain.Credentials{}, alert()); !errors.As(err, &d) || !d.Temporary {
		t.Errorf("unreachable: %v", err)
	}
}
