package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
)

type receipt struct {
	ProjectID int64  `json:"project_id"`
	IssueID   int64  `json:"issue_id"`
	EventID   string `json:"event_id"`
	Path      string `json:"path"`
}

var mu sync.Mutex
var attempts []receipt

func main() {
	http.HandleFunc("/inspect", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(attempts)
	})
	for _, path := range []string{"/success", "/failure"} {
		http.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			var body receipt
			if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.ProjectID <= 0 || body.IssueID <= 0 || body.EventID == "" {
				http.Error(w, "invalid request", 400)
				return
			}
			body.Path = r.URL.Path
			mu.Lock()
			attempts = append(attempts, body)
			mu.Unlock()
			if r.URL.Path == "/failure" {
				w.WriteHeader(http.StatusServiceUnavailable)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		})
	}
	log.Fatal(http.ListenAndServe(":8090", nil))
}
