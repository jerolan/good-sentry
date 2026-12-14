package portal

import "testing"

func TestListOnlyIssueSearchText(t *testing.T) {
	for _, raw := range []string{"is:unresolved 'distinct syn*'", `is:unresolved distinct\ syn*`} {
		search, _, ok := parseIssueListSearch(raw)
		if !ok || search.status == nil || search.text != "distinct syn*" {
			t.Errorf("list lost status or text for %q: %+v", raw, search)
		}
		if _, ok := parseIssueListQuery(raw); ok {
			t.Errorf("expanded bulk edit syntax for %q", raw)
		}
	}
	for _, raw := range []string{"''", "is:unresolved '   '", "'missing", `dangling\`, `bad\escape`} {
		if _, _, ok := parseIssueListSearch(raw); ok {
			t.Errorf("accepted empty or incomplete search %q", raw)
		}
	}
}
