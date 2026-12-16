package portal

import (
	"net/url"
	"testing"
	"time"
)

func TestProjectStatsWindow(t *testing.T) {
	q := url.Values{"category": {"error"}, "field": {"sum(quantity)"}, "start": {"2026-12-15T05:30:00+05:30"}, "end": {"2026-12-15T06:40:00+05:30"}}
	got, ok := parseProjectStats(q)
	if !ok || got.step != time.Hour || got.start.Format(time.RFC3339) != "2026-12-14T23:30:00Z" || got.end.Sub(got.start) != 2*time.Hour {
		t.Fatalf("unexpected ticks %+v", got)
	}
	for key, v := range map[string]string{"field": "count()", "interval": "10m", "project": "-2", "category": "unknown", "start": "2025-12-01T00:00:00Z", "end": "invalid"} {
		bad := url.Values{}
		for k, values := range q {
			bad[k] = values
		}
		bad.Set(key, v)
		if _, ok := parseProjectStats(bad); ok {
			t.Errorf("accepted %s=%s", key, v)
		}
	}
}

func TestProjectTrendUTC(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	row := organizationProjectRow{Hours: []projectHour{
		{start.Add(-time.Hour), 100}, {start, 2}, {start.Add(23 * time.Hour), 1}, {start.Add(24 * time.Hour), 1},
		{start.Add(335 * time.Hour), 6}, {start.Add(336 * time.Hour), 100},
	}}
	trend := row.Trend(start)
	if trend.Total != 10 || trend.Days[0].Count != 3 || trend.Days[1].Count != 1 || trend.Days[2].Height != 0 || trend.Days[13].Height != 34 {
		t.Fatalf("unexpected trend %+v", trend)
	}
}

func TestProjectStatsCompleteDayLimits(t *testing.T) {
	end := time.Date(2026, 12, 16, 21, 35, 0, 0, time.UTC)
	for interval, days := range map[string]int{"1m": 1, "1h": 42, "1d": 1001} {
		start := end.AddDate(0, 0, -days)
		q := url.Values{"category": {"transaction"}, "field": {"sum(times_seen)"}, "interval": {interval}, "end": {end.Format(time.RFC3339)}}
		q.Set("start", start.Format(time.RFC3339))
		if _, ok := parseProjectStats(q); ok {
			t.Errorf("%s accepted %d complete days", interval, days)
		}
		q.Set("start", start.Add(time.Second).Format(time.RFC3339))
		if _, ok := parseProjectStats(q); !ok {
			t.Errorf("%s rejected a range one second below %d days", interval, days)
		}
	}
}
