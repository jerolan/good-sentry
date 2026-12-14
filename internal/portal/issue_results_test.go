package portal

import "testing"

func TestCanResolveIssueResults(t *testing.T) {
	for _, query := range []string{"", "pears", "red pears", "pear*"} {
		if raw, ok := issueResultsQuery(query, issueTagFilter{}); !ok || raw != query {
			t.Errorf("rejected plain search %q", query)
		}
	}
	for _, query := range []string{"is:ignored", "color:red pears", "has:color", "level:error", "red  pear*", "unfinished\""} {
		if _, ok := issueResultsQuery(query, issueTagFilter{}); ok {
			t.Errorf("accepted a different API search %q", query)
		}
	}
}

func TestIssueResultsTag(t *testing.T) {
	for _, test := range []struct{ key, value, text, expected string }{
		{"color", "green", "pears", `color:"green" pears`},
		{"color", "dark green", "", `color:"dark green"`},
		{"color", `a"b`, "pears", ""},
		{"level", "error", "pears", ""},
		{"is", "unresolved", "pears", ""},
		{"has", "fruit", "pears", ""},
		{"color type", "red", "pears", ""},
		{"color", "red", "has:fruit", ""},
		{"a:b", "c", "pears", ""},
	} {
		query, ok := issueResultsQuery(test.text, issueTagFilter{Key: test.key, Value: test.value})
		if ok != (test.expected != "") || query != test.expected {
			t.Errorf("%+v gave %q, %v", test, query, ok)
		}
	}
}
