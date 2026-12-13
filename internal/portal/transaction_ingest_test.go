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
	if err != nil || captured.Task == nil || captured.Task.Name != "example" || captured.Task.End.Sub(captured.Task.Start).Milliseconds() != 80 {
		t.Fatal("missing task")
	}
	if _, err := parseTask([]byte(body), "00000000000000000000000000000000"); err == nil {
		t.Fatal("accepted mismatched ID")
	}
	if _, err := parseEnvelope([]byte(header + body + "\n{\"type\":\"transaction\"}\n" + body)); err == nil {
		t.Fatal("accepted duplicate task")
	}
	other, err := parseEnvelope([]byte(header + `{"contexts":{"trace":{"op":"navigation"}},"timestamp":1797177600.01}`))
	if err != nil || other.Task != nil {
		t.Fatal("unrelated SDK item should remain ignored")
	}
}
