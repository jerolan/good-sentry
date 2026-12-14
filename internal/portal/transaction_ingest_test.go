package portal

import (
	"math"
	"testing"
)

func TestTaskDistribution(t *testing.T) {
	bins := make([]int32, 50)
	for _, sample := range []struct {
		ms    float64
		index int
	}{{0, 0}, {40, 16}, {80, 19}, {120, 21}, {60000, 49}, {75000, 49}} {
		if got := durationBin(sample.ms); got != sample.index {
			t.Errorf("bin(%g)=%d", sample.ms, got)
		}
	}
	bins[19], bins[21] = 1, 1
	if math.Abs(durationQuantile(bins, 50)-73.46867149807107) > 1e-9 || math.Abs(durationQuantile(bins, 95)-114.08491857558582) > 1e-9 {
		t.Fatal("unexpected percentile for two samples")
	}
	bins[21]++
	if durationQuantile(bins, 50) != durationQuantile(bins, 95) {
		t.Fatal("median did not advance")
	}
}

func TestTaskEnvelope(t *testing.T) {
	const header = "{}\n{\"type\":\"transaction\"}\n"
	const body = `{"event_id":"1234567890abcdef1234567890abcdef","transaction":"example","contexts":{"trace":{"op":"task"}},"start_timestamp":"2026-12-13T00:00:00Z","timestamp":"2026-12-13T00:00:00.080Z"}`
	captured, err := parseEnvelope([]byte(header + body))
	if err != nil || captured.Transaction == nil || captured.Transaction.Name != "example" || captured.Transaction.End.Sub(captured.Transaction.Start.Time).Milliseconds() != 80 {
		t.Fatal("missing task")
	}
	if _, err := parseTransaction([]byte(body), "00000000000000000000000000000000"); err == nil {
		t.Fatal("accepted mismatched ID")
	}
	if _, err := parseEnvelope([]byte(header + body + "\n{\"type\":\"transaction\"}\n" + body)); err == nil {
		t.Fatal("accepted duplicate task")
	}
	other, err := parseEnvelope([]byte(header + `{"contexts":{"trace":{"op":"unrelated"}},"timestamp":1797177600.01}`))
	if err != nil || other.Transaction != nil {
		t.Fatal("unrelated SDK item should remain ignored")
	}
}

func TestHTTPTransactionEnvelope(t *testing.T) {
	const header = "{}\n{\"type\":\"transaction\"}\n"
	const body = `{"event_id":"1234567890abcdef1234567890abcdef","transaction":"/items/{id}","request":{"method":"GET"},"contexts":{"trace":{"op":"http.server"}},"start_timestamp":"2026-12-13T00:00:00Z","timestamp":"2026-12-13T00:00:00.080Z"}`
	captured, err := parseEnvelope([]byte(header + body))
	if err != nil || captured.Transaction == nil || captured.Transaction.Name != "/items/{id}" || captured.Transaction.Request.Method != "GET" || captured.Transaction.Contexts.Trace.Op != "http.server" {
		t.Fatal("missing HTTP transaction", err)
	}
}

func TestUnixTransactionEnvelope(t *testing.T) {
	const header = "{}\n{\"type\":\"transaction\"}\n"
	const body = `{"event_id":"1234567890abcdef1234567890abcdef","transaction":"/items/{id}","contexts":{"trace":{"op":"http.server"}},"start_timestamp":1797177600,"timestamp":1797177600.120,"spans":[{"start_timestamp":1797177600.125001,"timestamp":1797177600.133001}]}`
	captured, err := parseEnvelope([]byte(header + body))
	if err != nil || captured.Transaction == nil {
		t.Fatal("missing numeric transaction", err)
	}
	tx := captured.Transaction
	if tx.Start.Unix() != 1797177600 || tx.End.Sub(tx.Start.Time).Microseconds() != 120000 || len(tx.Spans) != 1 {
		t.Fatal("unexpected transaction timing")
	}
	span := tx.Spans[0]
	if span.Start.UnixMicro() != 1797177600125001 || span.End.Sub(span.Start.Time).Microseconds() != 8000 {
		t.Fatal("unexpected span timing")
	}
}

func TestSDKTransactionOperations(t *testing.T) {
	const header = "{}\n{\"type\":\"transaction\"}\n"
	for _, op := range []string{"navigation", "pageload", "queue.process", "catalog.refresh", "db", "worker.compact", "new.operation"} {
		body := `{"event_id":"1234567890abcdef1234567890abcdef","transaction":"/catalog","contexts":{"trace":{"op":"` + op + `"}},"start_timestamp":1797177600.01,"timestamp":1797177600.070}`
		captured, err := parseEnvelope([]byte(header + body))
		if err != nil || captured.Transaction == nil || captured.Transaction.Contexts.Trace.Op != op {
			t.Fatal("missing SDK transaction", op, err)
		}
	}
}

func TestHTTPSpanDescription(t *testing.T) {
	for input, want := range map[string]string{
		"/catalog/42/12/items?sort=id#items":                                    "/catalog/%s/%s/items",
		"GET https://api.example.test/v1/fe87f609-d912-4A52-86bf-ecc51a7cb62e/": "GET https://api.example.test/v1/%s/",
		"/project/abcdef0123456789ABCDEF0123456789#detail":                      "/project/%s",
		"/project/abc123/2026-12/42a":                                           "/project/abc123/2026-12/42a",
		"/items?sort=price":                                                     "/items",
	} {
		if got := spanDescription("http.client", input); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := spanDescription("cache.get", "item/42?key"); got != "item/42?key" {
		t.Fatal(got)
	}
}

func TestSQLSpanDescription(t *testing.T) {
	for input, want := range map[string]string{
		"SELECT t2.id FROM t2 WHERE amount > 57.50 AND kind = 'alpha'": "SELECT t2.id FROM t2 WHERE amount > %s AND kind = %s",
		"SELECT item FROM catalog WHERE category IN ('red', 'blue')":   "SELECT item FROM catalog WHERE category IN (%s)",
		"SELECT 'it''s', 42, 'catalog 22'":                             "SELECT %s, %s, %s",
		"SELECT count(*) FROM t WHERE id IN (12, 45, 91)":              "SELECT count(*) FROM t WHERE id IN (%s)",
		"SELECT id FROM t WHERE id = %s":                               "SELECT id FROM t WHERE id = %s",
		"product lookup":                                               "product lookup",
	} {
		if got := spanDescription("db.sql.query", input); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
