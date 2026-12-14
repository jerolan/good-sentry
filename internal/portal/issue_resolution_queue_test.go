package portal

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestProjectResolutionScope(t *testing.T) {
	makeJob := func() queuedProjectResolution {
		task := queuedProjectResolution{Organization: "sample", UserID: 2, MaxID: 51}
		task.Filters.Projects = []int64{1}
		task.Filters.Query = "is:unresolved"
		task.Update.Status = "resolved"
		for i := 1; i <= 50; i++ {
			task.Excluded = append(task.Excluded, int64(i))
		}
		return task
	}
	encode := func(task queuedProjectResolution) []byte {
		data, err := json.Marshal(map[string]any{"func": issueMergeTaskFunction, "args": []any{}, "kwargs": task})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if _, ok := readProjectResolution(encode(makeJob())); !ok {
		t.Fatal("valid status continuation declined")
	}
	org := makeJob()
	org.Filters.Projects = nil
	if got, ok := readProjectResolution(encode(org)); !ok || got.Filters.Projects != nil {
		t.Fatal("lost explicit organization scope")
	}
	missing := bytes.Replace(encode(org), []byte(`"project":null,`), nil, 1)
	if _, ok := readProjectResolution(missing); ok {
		t.Fatal("missing project field expanded to the whole organization")
	}
	ignore := makeJob()
	ignore.Update.Status = "ignored"
	ignore.Update.Release = json.RawMessage("null")
	if got, ok := readProjectResolution(encode(ignore)); !ok || got.target != issueIgnored {
		t.Fatal("lost ignore continuation")
	}
	for _, prior := range []issueStatus{issueResolved, issueIgnored} {
		reopen := makeJob()
		reopen.Filters.Query = "is:" + prior.Code()
		reopen.Update.Status = "unresolved"
		reopen.Update.Release = json.RawMessage("null")
		got, ok := readProjectResolution(encode(reopen))
		if !ok || got.target != issueUnresolved || got.search.status == nil || *got.search.status != prior {
			t.Fatalf("lost prior status %v when reopening", prior)
		}
	}
	textJob := makeJob()
	textJob.Filters.Query = "is:unresolved pears"
	if got, ok := readProjectResolution(encode(textJob)); !ok || got.Filters.Query != textJob.Filters.Query {
		t.Fatal("lost text selection")
	}
	structured := makeJob()
	structured.Filters.Query = "is:unresolved level:error has:fruit color:green pears"
	if got, ok := readProjectResolution(encode(structured)); !ok || got.Filters.Query != structured.Filters.Query {
		t.Fatal("lost structured selection")
	}
	dated := encode(makeJob())
	dated = bytes.Replace(dated, []byte(`"start":null`), []byte(`"start":"2026-12-10T04:00:00.123456Z"`), 1)
	if got, ok := readProjectResolution(dated); !ok || got.Filters.Start == nil || got.Filters.Start.Nanosecond() != 123456000 || got.Filters.End != nil {
		t.Fatal("lost start date")
	}
	invalid := bytes.Replace(dated, []byte("2026-12-10T04:00:00.123456Z"), []byte("invalid"), 1)
	if _, ok := readProjectResolution(invalid); ok {
		t.Fatal("accepted invalid date")
	}
	structured.Filters.Projects = []int64{1, 2}
	if got, ok := readProjectResolution(encode(structured)); !ok || len(got.Filters.Projects) != 2 || got.search.text != "pears" {
		t.Fatal("lost filters across projects")
	}
	multi := makeJob()
	multi.Filters.Projects = []int64{2, 1, 2}
	if got, ok := readProjectResolution(encode(multi)); !ok || len(got.Filters.Projects) != 2 ||
		got.Filters.Projects[0] != 1 || got.Filters.Projects[1] != 2 {
		t.Fatal("lost the explicit project selection")
	}
	cases := map[string]func(*queuedProjectResolution){
		"release binding": func(j *queuedProjectResolution) { j.Update.Status = "ignored"; j.Update.Release = json.RawMessage("3") },
		"other action":    func(j *queuedProjectResolution) { j.Update.Status = "unresolved" },
		"release": func(j *queuedProjectResolution) {
			d := json.RawMessage(`{"in_release":"future"}`)
			j.Update.Details = &d
		},
		"IDs":                 func(j *queuedProjectResolution) { j.Filters.IDs = []int64{1, 2} },
		"empty projects":      func(j *queuedProjectResolution) { j.Filters.Projects = []int64{} },
		"invalid project":     func(j *queuedProjectResolution) { j.Filters.Projects = []int64{1, 0} },
		"empty environments":  func(j *queuedProjectResolution) { j.Filters.Environments = []string{} },
		"invalid environment": func(j *queuedProjectResolution) { j.Filters.Environments = []string{"qa\x00"} },
		"wrong source":        func(j *queuedProjectResolution) { j.Filters.Query = "is:ignored pears" },
		"ambiguous":           func(j *queuedProjectResolution) { j.Filters.Query = "is:unresolved is:ignored pears" },
		"no source":           func(j *queuedProjectResolution) { j.Filters.Query = "pears" },
		"duplicate severity":  func(j *queuedProjectResolution) { j.Filters.Query = "is:unresolved level:error level:warning pears" },
		"query":               func(j *queuedProjectResolution) { j.Filters.Query = "is:unresolved color:\"unfinished" },
		"repeated ID":         func(j *queuedProjectResolution) { j.Excluded[0] = 2 },
		"invalid upper bound": func(j *queuedProjectResolution) { j.MaxID = 40 },
	}
	for name, change := range cases {
		task := makeJob()
		change(&task)
		if _, ok := readProjectResolution(encode(task)); ok {
			t.Errorf("accepted unsupported job: %s", name)
		}
	}
}
