package portal

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

type cspReport struct {
	BlockedURI         string  `json:"blocked_uri"`
	DocumentURI        string  `json:"document_uri"`
	EffectiveDirective string  `json:"effective_directive"`
	Disposition        string  `json:"disposition"`
	OriginalPolicy     *string `json:"original_policy"`
	ScriptSample       *string `json:"script_sample"`
	StatusCode         *int    `json:"status_code"`
	LineNumber         *int    `json:"line_number"`
	ColumnNumber       *int    `json:"column_number"`
}

func (p *portal) captureCSP(w http.ResponseWriter, r *http.Request) {
	projectID := positiveID(r.PathValue("project"))
	key := r.URL.Query().Get("glitchtip_key")
	if key == "" {
		key = ingestKey(r)
	}
	if projectID == 0 || key == "" {
		http.Error(w, "Invalid project key", http.StatusUnauthorized)
		return
	}
	project, err := p.authenticateProject(r.Context(), projectID, key)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Invalid project key", http.StatusUnauthorized)
		return
	}
	if err != nil {
		readError(w, r, "authenticate CSP report", err)
		return
	}

	payload, err := readIngestPayload(w, r)
	switch {
	case errors.Is(err, errContentEncoding):
		http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
		return
	case errors.Is(err, errEnvelopeTooBig):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		http.Error(w, "Invalid CSP report body", http.StatusBadRequest)
		return
	}
	item, err := parseCSPReport(payload)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	issueID, err := p.saveEvent(r.Context(), projectID, item)
	if err != nil {
		readError(w, r, "save CSP report", err)
		return
	}
	if issueID != 0 && project.WebhookURL != "" {
		sendWebhook(project.WebhookURL, projectID, issueID, item.ID)
	}
	w.WriteHeader(http.StatusCreated)
}

func parseCSPReport(payload []byte) (event, error) {
	var body struct {
		Report struct {
			BlockedURI         *string `json:"blocked-uri"`
			DocumentURI        *string `json:"document-uri"`
			EffectiveDirective string  `json:"effective-directive"`
			Disposition        string  `json:"disposition"`
			OriginalPolicy     *string `json:"original-policy"`
			ScriptSample       *string `json:"script-sample"`
			StatusCode         *int    `json:"status-code"`
			LineNumber         *int    `json:"line-number"`
			ColumnNumber       *int    `json:"column-number"`
		} `json:"csp-report"`
	}
	err := json.Unmarshal(payload, &body)
	report := body.Report
	if err != nil || report.BlockedURI == nil || report.DocumentURI == nil || report.EffectiveDirective == "" ||
		(report.Disposition != "report" && report.Disposition != "enforce") {
		return event{}, errors.New("Invalid CSP report")
	}

	origin := ""
	blockedURL, err := url.Parse(*report.BlockedURI)
	if err == nil {
		origin = blockedURL.Host
	}
	directive := strings.Replace(report.EffectiveDirective, "-src", "", 1)
	id := randomBytes(16)
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return event{
		ID:      hex.EncodeToString(id),
		Type:    "csp",
		Message: fmt.Sprintf("Blocked '%s' from '%s'", directive, origin),
		CSP: &cspReport{
			BlockedURI:         *report.BlockedURI,
			DocumentURI:        *report.DocumentURI,
			EffectiveDirective: report.EffectiveDirective,
			Disposition:        report.Disposition,
			OriginalPolicy:     report.OriginalPolicy,
			ScriptSample:       report.ScriptSample,
			StatusCode:         report.StatusCode,
			LineNumber:         report.LineNumber,
			ColumnNumber:       report.ColumnNumber,
		},
	}, nil
}
