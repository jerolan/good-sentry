package portal

import (
	"mime"
	"net/url"
	"strings"
	"testing"
)

func TestAlertEmailIncludesEveryIssue(t *testing.T) {
	origin := url.URL{Scheme: "https", Host: "example.test"}
	issues := []alertEmailIssue{{23, "Fallo en envío"}, {24, "Queue stopped"}, {25, "Bad format"}, {26, "No connection"}}
	subject, body := alertEmailMessage(origin, "orchard", "backend", 17, issues)
	if !strings.Contains(subject, "4 errors") || !strings.Contains(subject, "backend") {
		t.Fatal(subject)
	}
	for _, item := range issues {
		if !strings.Contains(body, item.Title) {
			t.Fatalf("missing issue %d", item.ID)
		}
	}
	if !strings.Contains(body, "https://example.test/orchard/issues/26") || !strings.Contains(body, "https://example.test/projects/17") {
		t.Fatal(body)
	}
}

func TestAlertEmailSingleSubject(t *testing.T) {
	origin := url.URL{Scheme: "https", Host: "example.test"}
	subject, _ := alertEmailMessage(origin, "orchard", "backend", 17, []alertEmailIssue{{23, "Fallo\r\nen envío"}})
	if strings.ContainsAny(subject, "\r\n") {
		t.Fatal("multiline mail subject")
	}
	decoded, err := new(mime.WordDecoder).DecodeHeader(subject)
	if err != nil || decoded != "Error in backend: Fallo en envío" {
		t.Fatalf("%q, %v", decoded, err)
	}
}
