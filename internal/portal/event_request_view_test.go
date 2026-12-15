package portal

import (
	"bytes"
	"strings"
	"testing"
)

func TestRequestViewRendersStoredData(t *testing.T) {
	for _, tc := range []struct{ raw, want, absent string }{
		{`{"url":"https://app.example.test/cart","data":{"item":"<pear>"}}`, `<dt>item</dt><dd>&lt;pear&gt;</dd>`, `<pear>`},
		{`{"data":["one","two",3]}`, `<dt>2</dt><dd>3</dd>`, `href=`},
		{`{"data":"plain text"}`, `data-request-json`, `data-request-modes`},
		{`{"url":"local/path"}`, `local/path`, `href=`},
		{`{"method":"HEAD"}`, `<strong>HEAD</strong>`, `data-request-body`},
	} {
		details := eventDetails{Request: readEventRequest([]byte(tc.raw))}
		var out bytes.Buffer
		if err := views.ExecuteTemplate(&out, "event-request", details.RequestView()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), tc.absent) {
			t.Fatalf("unexpected request view for %s: %s", tc.raw, out.String())
		}
	}
}
