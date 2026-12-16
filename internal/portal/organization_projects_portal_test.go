package portal

import (
	"testing"
	"time"
)

func TestProjectEventAge(t *testing.T) {
	for elapsed, want := range map[time.Duration]string{
		-time.Second:              "0 seconds ago",
		time.Second:               "1 second ago",
		59 * time.Second:          "59 seconds ago",
		time.Minute:               "1 minute ago",
		2*time.Hour + time.Minute: "2 hours ago",
		24 * time.Hour:            "1 day ago",
	} {
		if got := projectEventAge(elapsed); got != want {
			t.Errorf("projectEventAge(%s) = %q, want %q", elapsed, got, want)
		}
	}
}
