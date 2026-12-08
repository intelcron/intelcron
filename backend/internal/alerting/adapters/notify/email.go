package notify

import (
	"context"
	"errors"
	"html/template"
	"strconv"
	"strings"

	mail "github.com/wneessen/go-mail"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// SMTPServer is the instance's mail server (INTELCRON_SMTP_*). Password is a secret: never log it.
type SMTPServer struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	TLS      string // starttls, tls or none
}

// Email sends Notifications as email (plain text with an HTML alternative) to one address per Channel.
type Email struct{ Server SMTPServer }

var emailHTML = template.Must(template.New("email").Funcs(template.FuncMap{
	"inc": func(i int) int { return i + 1 },
}).Parse(`<!doctype html>
<html><body style="font-family: system-ui, sans-serif; font-size: 14px; line-height: 1.5;">
<h3 style="margin: 0;">{{.Heading}}</h3>
{{if .Meta}}<p style="margin: 0; color: #555;"><em>{{.Meta}}</em></p>{{end}}
<p>{{range .Text}}{{if .Bold}}<strong>{{.Text}}</strong>{{else}}{{.Text}}{{end}}{{end}}</p>
{{if .Rows}}<table style="border-collapse: collapse;">
<tr><th style="{{$.Head}}">Nr.</th>{{range .Columns}}<th style="{{$.Head}}">{{.}}</th>{{end}}</tr>
{{range $i, $row := .Rows}}<tr><td style="{{$.Cell}}">{{inc $i}}.</td>
{{- range $row}}<td style="{{$.Cell}}">
{{- if .Code}}<code>{{.Text}}</code>{{else if .Link}}<a href="{{.Link}}">{{.Text}}</a>{{else}}{{.Text}}{{end -}}
</td>{{end}}</tr>
{{end}}</table>{{end}}
{{if .More}}<p>{{.More}}</p>{{end}}
{{if .Link}}<p><a href="{{.Link}}">{{.LinkText}}</a></p>{{end}}
</body></html>`))

// Send implements command.Sender.
func (e Email) Send(ctx context.Context, to string, _ domain.Credentials, n domain.Notification) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	m := mail.NewMsg()
	if err := m.From(e.Server.From); err != nil {
		return domain.DeliveryError{Reason: "The sender address (INTELCRON_SMTP_FROM) is not valid."}
	}
	if err := m.To(to); err != nil {
		return domain.DeliveryError{Reason: "The Channel's email address is not valid."}
	}
	subject := n.Title
	if n.TLP != "" {
		subject = "[" + n.TLP + "] " + n.Title
	}
	m.Subject(subject)
	m.SetDate()
	m.SetMessageID()
	m.SetBodyString(mail.TypeTextPlain, plain(n))
	shown, more := rows(n)
	var columns []string
	if n.Table != nil {
		columns = n.Table.Columns
	}
	var html strings.Builder
	_ = emailHTML.Execute(&html, map[string]any{
		"Heading": n.Heading, "Meta": n.Meta, "Text": segments(n.Text), "Columns": columns, "Rows": shown,
		"More": moreText(more), "Link": n.Link, "LinkText": n.LinkText,
		"Head": template.CSS("text-align: left; padding: 4px 8px; border-bottom: 1px solid #ccc;"),
		"Cell": template.CSS("padding: 4px 8px;"),
	})
	m.AddAlternativeString(mail.TypeTextHTML, html.String())

	opts := []mail.Option{mail.WithPort(e.Server.Port), mail.WithTimeout(sendTimeout)}
	switch e.Server.TLS {
	case "tls":
		opts = append(opts, mail.WithSSL())
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	if e.Server.Username != "" {
		opts = append(
			opts,
			mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
			mail.WithUsername(e.Server.Username),
			mail.WithPassword(e.Server.Password),
		)
	}
	c, err := mail.NewClient(e.Server.Host, opts...)
	if err != nil {
		return domain.DeliveryError{Reason: "The mail server settings are not valid (INTELCRON_SMTP_*)."}
	}
	if err := c.DialAndSendWithContext(ctx, m); err != nil {
		return emailError(ctx, err)
	}
	return nil
}

// emailError turns a go-mail error into a reason that is safe to show (no password; the server's own words only
// as a status code).
func emailError(ctx context.Context, err error) error {
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	var send *mail.SendError
	if errors.As(err, &send) {
		reason := "The mail server refused the message"
		if code := send.ErrorCode(); code > 0 {
			reason += " (SMTP " + strconv.Itoa(code) + ")"
		}
		return domain.DeliveryError{Reason: reason + ".", Temporary: send.IsTemp()}
	}
	low := strings.ToLower(err.Error())
	switch {
	case strings.Contains(low, "auth"):
		return domain.DeliveryError{
			Reason: "The mail server refused the sign-in (INTELCRON_SMTP_USERNAME and _PASSWORD).",
		}
	case strings.Contains(low, "tls") || strings.Contains(low, "certificate"):
		return domain.DeliveryError{Reason: "No secure connection to the mail server (INTELCRON_SMTP_TLS)."}
	}
	return domain.DeliveryError{Reason: "The mail server could not be reached.", Temporary: true}
}
