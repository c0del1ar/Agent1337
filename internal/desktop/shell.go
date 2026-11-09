package desktop

import "time"

type Preferences struct {
	Notifications bool `json:"notifications"`
	CloseToTray   bool `json:"closeToTray"`
	StartAtLogin  bool `json:"startAtLogin"`
}

type Status struct {
	Available  bool   `json:"available"`
	Permission string `json:"permission"`
	Platform   string `json:"platform"`
	DevMode    bool   `json:"devMode"`
}

type Event struct {
	Kind    string
	TaskID  string
	Tool    string
	Project string
	At      time.Time
}

func NotificationText(e Event) (title, body string) {
	switch e.Kind {
	case "finished":
		return "Task finished", safeContext(e)
	case "failed":
		return "Task failed", safeContext(e)
	case "approval":
		return "Approval needed", safeContext(e)
	case "interrupted":
		return "Work interrupted", "Some work was interrupted and needs review."
	default:
		return "", ""
	}
}

func safeContext(e Event) string {
	if e.Tool != "" {
		return e.Tool
	}
	if e.Project != "" {
		return e.Project
	}
	return "Open Agent1337 to review."
}

func ShouldNotify(enabled, focused, visible bool) bool {
	return enabled && (!focused || !visible)
}

func GroupEvents(events []Event, within time.Duration) [][]Event {
	var groups [][]Event
	for _, e := range events {
		if len(groups) == 0 || e.At.Sub(groups[len(groups)-1][len(groups[len(groups)-1])-1].At) > within {
			groups = append(groups, []Event{e})
		} else {
			groups[len(groups)-1] = append(groups[len(groups)-1], e)
		}
	}
	return groups
}
