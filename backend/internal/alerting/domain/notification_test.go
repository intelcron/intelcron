package domain

import "testing"

func TestTestNotificationName(t *testing.T) {
	n := TestNotification("CTI alerts", "https://cti.example.org", "")
	if n.Title != "IntelCron test message" || n.LinkText != "Open Channels in IntelCron" ||
		n.Link != "https://cti.example.org/settings/channels" {
		t.Errorf("default name: %+v", n)
	}
	n = TestNotification("CTI alerts", "https://cti.example.org", "Acme Exposure Watch")
	if n.Title != "Acme Exposure Watch test message" || n.Heading != n.Title ||
		n.LinkText != "Open Channels in Acme Exposure Watch" {
		t.Errorf("own name: %+v", n)
	}
}
