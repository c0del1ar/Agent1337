package desktop

import (
	"strings"
	"testing"
	"time"
)

func TestNotificationPolicyAndPrivacy(t *testing.T) {
	if ShouldNotify(false, false, false) || ShouldNotify(true, true, true) {
		t.Fatal("notifications must be disabled by default and suppressed while focused")
	}
	if !ShouldNotify(true, false, true) || !ShouldNotify(true, true, false) {
		t.Fatal("notifications should be allowed when hidden or unfocused")
	}
	title, body := NotificationText(Event{Kind: "failed", TaskID: "t1", Tool: "port_scan", Project: "client"})
	if title != "Task failed" || !strings.Contains(body, "port_scan") || strings.Contains(body, "client") {
		t.Fatalf("unexpected notification content: %q %q", title, body)
	}
	_, body = NotificationText(Event{Kind: "interrupted", Project: "sensitive-client"})
	if strings.Contains(body, "sensitive-client") {
		t.Fatalf("recovery notification leaked project: %q", body)
	}
}

func TestGroupEventsWithinFiveSeconds(t *testing.T) {
	start := time.Unix(100, 0)
	groups := GroupEvents([]Event{
		{At: start}, {At: start.Add(5 * time.Second)}, {At: start.Add(10*time.Second + time.Nanosecond)},
	}, 5*time.Second)
	if len(groups) != 2 || len(groups[0]) != 2 || len(groups[1]) != 1 {
		t.Fatalf("groups = %#v", groups)
	}
}
