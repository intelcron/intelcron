package domain

import "fmt"

// Notification is one message to a Channel, before it is rendered for email, Slack or Mattermost
// (docs/alerts/*.md in the code repository): a heading (the Query's name), a meta line (its TLP marking, Confidence
// and Connector; the marking is shown, not enforced: docs/PRODUCT.md: TLP marking), one summary sentence, an
// optional table (e.g. the Observables) with how many more rows there are, and a link back to IntelCron.
type Notification struct {
	// Title is the short subject: the email subject and the fallback text of chat messages.
	Title string
	// Heading is shown first, as a heading (the Query's name).
	Heading string
	// Meta is the line under the heading, e.g. "tlp:amber, confidence:low, shodan"; empty for none.
	Meta string
	// TLP is the TLP 2.0 label, e.g. "TLP:AMBER", put in the email subject; empty for a test message.
	TLP string
	// Text is the summary sentence; text between ** pairs is bold (the counts).
	Text string
	// Table lists the Observables; nil for none.
	Table *Table
	// More is how many rows the table leaves out.
	More     int
	Link     string
	LinkText string
}

// Table is a table in a Notification. Renderers number its rows; where a platform has no tables (Slack, plain
// text) each row becomes one line.
type Table struct {
	Columns []string `json:"columns"`
	Rows    [][]Cell `json:"rows"`
}

// Cell is one table cell: text, shown as code (an Observable value, never a link: it may be malicious) or as a link
// to Link.
type Cell struct {
	Text string `json:"text"`
	Code bool   `json:"code,omitempty"`
	Link string `json:"link,omitempty"`
}

// DefaultAppName is the name messages use when the instance has no name of its own (INTELCRON_APP_NAME).
const DefaultAppName = "IntelCron"

// TestNotification is the message an Admin sends to check a Channel, named after the instance (appName; empty:
// IntelCron).
func TestNotification(channelName, publicURL, appName string) Notification {
	if appName == "" {
		appName = DefaultAppName
	}
	return Notification{
		Title:    appName + " test message",
		Heading:  appName + " test message",
		Text:     fmt.Sprintf("The Channel “%s” works: Alerts of rules that use it will arrive here.", channelName),
		Link:     publicURL + "/settings/channels",
		LinkText: "Open Channels in " + appName,
	}
}
