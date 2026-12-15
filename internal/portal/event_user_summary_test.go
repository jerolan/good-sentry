package portal

import (
	"bytes"
	"strings"
	"testing"
)

func TestEventUserSummary(t *testing.T) {
	for _, test := range []struct{ user, title, detail string }{
		{`{"email":"[Filtered]","ip_address":"192.0.2.0","id":"42"}`, "[Filtered]", "ID: 42"},
		{`{"ip_address":"2001:db8::","username":"pear"}`, "2001:db8::", "Username: pear"},
		{`{"id":42,"username":"pear"}`, "42", "Username: pear"},
		{`{"id":"pear","username":"pear"}`, "pear", ""},
		{`{"username":"<pear>"}`, "&lt;pear&gt;", ""},
		{`{"data":{"email":"private"}}`, "Unknown User", ""},
		{`null`, "", ""},
	} {
		details := eventDetails{User: readEventUser([]byte(test.user))}
		var out bytes.Buffer
		if err := views.ExecuteTemplate(&out, "event-user", &details); err != nil {
			t.Fatal(err)
		}
		got := strings.TrimSpace(out.String())
		if test.title == "" {
			if got != "" {
				t.Errorf("unexpected summary %s", got)
			}
			continue
		}
		if !strings.Contains(got, "<strong>"+test.title+"</strong>") || strings.Contains(got, "private") ||
			strings.Contains(got, "<span>") != (test.detail != "") ||
			(test.detail != "" && !strings.Contains(got, "<span>"+test.detail+"</span>")) {
			t.Errorf("unexpected summary for %s: %s", test.user, got)
		}
	}
}
