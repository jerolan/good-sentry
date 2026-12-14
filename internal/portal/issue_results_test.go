package portal

import "testing"

func TestCanResolveIssueResults(t *testing.T) {
	for _, query := range []string{"", "pears", "red pears", "pear*"} {
		if !canResolveIssueResults(query) {
			t.Errorf("rejected plain search %q", query)
		}
	}
	for _, query := range []string{"is:ignored", "color:red pears", "has:color", "level:error", "red  pear*", "unfinished\""} {
		if canResolveIssueResults(query) {
			t.Errorf("accepted a different API search %q", query)
		}
	}
}
