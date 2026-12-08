// Package notify sends Notifications to Channels: email over the instance's SMTP server, Slack (chat.postMessage)
// and Mattermost (POST /api/v4/posts) with the Organization's bot token (ADR-0014). Observable values can be
// malicious URLs: messages show them as code, never as links. Links in a message point to IntelCron or to the
// Observable's page on its platform; Slack's link previews are turned off, Mattermost shows a preview only when its
// server enables link previews. Errors carry a reason that is safe to show; never a token or password.
package notify

import (
	"fmt"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// Limits that keep a message readable and within the platforms' sizes (Slack: 3,000 characters per section).
const (
	maxRows       = 20
	maxCellLength = 200
	sendTimeout   = 15 * time.Second
)

// rows returns the table rows to show (at most maxRows, each cell shortened) and how many more there are.
func rows(n domain.Notification) ([][]domain.Cell, int) {
	if n.Table == nil {
		return nil, 0
	}
	shown := n.Table.Rows
	more := n.More
	if len(shown) > maxRows {
		more += len(shown) - maxRows
		shown = shown[:maxRows]
	}
	out := make([][]domain.Cell, len(shown))
	for i, r := range shown {
		out[i] = make([]domain.Cell, len(r))
		for j, c := range r {
			c.Text = truncate(strings.ReplaceAll(c.Text, "\n", " "), maxCellLength)
			out[i][j] = c
		}
	}
	return out, more
}

// code puts a value in an inline code span; a backtick in it cannot be escaped there, so it becomes a quote.
func code(v string) string { return "`" + strings.ReplaceAll(v, "`", "'") + "`" }

// moreText is "And 12 more…" or "".
func moreText(more int) string {
	if more <= 0 {
		return ""
	}
	return fmt.Sprintf("And %d more…", more)
}

// segment is a piece of a Notification's Text, bold or not (Text marks bold with ** pairs).
type segment struct {
	Text string
	Bold bool
}

func segments(text string) []segment {
	parts := strings.Split(text, "**")
	out := make([]segment, 0, len(parts))
	for i, p := range parts {
		if p != "" {
			out = append(out, segment{Text: p, Bold: i%2 == 1})
		}
	}
	return out
}

// styled writes Text with bold as open and closed by mark (e.g. "*" for Slack), after escape.
func styled(text, mark string, escape func(string) string) string {
	var b strings.Builder
	for _, s := range segments(text) {
		if s.Bold {
			b.WriteString(mark + escape(s.Text) + mark)
		} else {
			b.WriteString(escape(s.Text))
		}
	}
	return b.String()
}

func same(s string) string { return s }

// plain renders a Notification as plain text (email, and the fallback text of chat messages).
func plain(n domain.Notification) string {
	var b strings.Builder
	b.WriteString(n.Heading + "\n")
	if n.Meta != "" {
		b.WriteString(n.Meta + "\n")
	}
	b.WriteString("\n" + styled(n.Text, "", same) + "\n")
	shown, more := rows(n)
	if len(shown) > 0 {
		b.WriteString("\n")
		for i, r := range shown {
			cells := make([]string, len(r))
			for j, c := range r {
				cells[j] = c.Text
				if c.Link != "" {
					cells[j] = c.Text + ": " + c.Link
				}
			}
			fmt.Fprintf(&b, "%d. %s\n", i+1, strings.Join(cells, " · "))
		}
		if m := moreText(more); m != "" {
			b.WriteString(m + "\n")
		}
	}
	if n.Link != "" {
		b.WriteString("\n" + n.LinkText + ": " + n.Link + "\n")
	}
	return b.String()
}

// mdEscapeCell keeps a cell from ending its Markdown table cell early.
func mdEscapeCell(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

// markdown renders a Notification for Mattermost (docs/alerts/*.md): a heading, the meta line in italics, the
// summary, a numbered table with values as code, and the link back.
func markdown(n domain.Notification) string {
	var b strings.Builder
	b.WriteString("#### " + strings.ReplaceAll(n.Heading, "\n", " ") + "\n")
	if n.Meta != "" {
		b.WriteString("*" + n.Meta + "*\n")
	}
	b.WriteString("\n" + n.Text + "\n")
	shown, more := rows(n)
	if len(shown) > 0 {
		b.WriteString("\n| Nr. | " + strings.Join(n.Table.Columns, " | ") + " |\n|")
		b.WriteString(strings.Repeat(" --- |", len(n.Table.Columns)+1) + "\n")
		for i, r := range shown {
			fmt.Fprintf(&b, "| %d. |", i+1)
			for _, c := range r {
				switch {
				case c.Code:
					b.WriteString(" " + mdEscapeCell(code(c.Text)) + " |")
				case c.Link != "":
					b.WriteString(" [" + mdEscapeCell(c.Text) + "](" + mdEscapeCell(c.Link) + ") |")
				default:
					b.WriteString(" " + mdEscapeCell(c.Text) + " |")
				}
			}
			b.WriteString("\n")
		}
		if m := moreText(more); m != "" {
			b.WriteString(m + "\n")
		}
	}
	if n.Link != "" {
		b.WriteString("\n[" + n.LinkText + "](" + n.Link + ")\n")
	}
	return b.String()
}

// slackEscape escapes the three characters Slack's mrkdwn treats as control characters.
func slackEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// slackBlocks renders a Notification as Slack Block Kit blocks. Slack has no tables in messages, so each row is one
// line: "1. IP · `192.0.2.1` · 4 Dec 2026 10:42 · View".
func slackBlocks(n domain.Notification) []map[string]any {
	blocks := []map[string]any{
		{"type": "header", "text": map[string]any{"type": "plain_text", "text": truncate(n.Heading, 150)}},
	}
	if n.Meta != "" {
		blocks = append(blocks, map[string]any{"type": "context", "elements": []map[string]any{
			{"type": "mrkdwn", "text": "_" + slackEscape(n.Meta) + "_"},
		}})
	}
	blocks = append(blocks, map[string]any{
		"type": "section", "text": map[string]any{"type": "mrkdwn", "text": styled(n.Text, "*", slackEscape)},
	})
	shown, more := rows(n)
	if len(shown) > 0 {
		var b strings.Builder
		for i, r := range shown {
			cells := make([]string, len(r))
			for j, c := range r {
				switch {
				case c.Code:
					cells[j] = code(slackEscape(c.Text))
				case c.Link != "":
					cells[j] = "<" + slackEscape(c.Link) + "|" + slackEscape(c.Text) + ">"
				default:
					cells[j] = slackEscape(c.Text)
				}
			}
			fmt.Fprintf(&b, "%d. %s\n", i+1, strings.Join(cells, " · "))
		}
		if m := moreText(more); m != "" {
			b.WriteString(m)
		}
		blocks = append(blocks, map[string]any{
			"type": "section", "text": map[string]any{"type": "mrkdwn", "text": truncate(b.String(), 3000)},
		})
	}
	if n.Link != "" {
		blocks = append(blocks, map[string]any{"type": "section", "text": map[string]any{
			"type": "mrkdwn", "text": "<" + slackEscape(n.Link) + "|" + slackEscape(n.LinkText) + ">",
		}})
	}
	return blocks
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

var (
	_ command.Sender = Email{}
	_ command.Sender = Slack{}
	_ command.Sender = Mattermost{}
)
