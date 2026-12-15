package portal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	"github.com/google/uuid"
)

type eventStore interface {
	projects(context.Context) ([]project, error)
	project(context.Context, int64) (project, error)
	projectKeys(context.Context, int64) ([]projectKey, error)
	projectReleases(context.Context, int64, string) ([]projectRelease, error)
	releaseDeployments(context.Context, int64, string) ([]releaseDeployment, error)
	releaseCommits(context.Context, int64, string) (releaseCommitList, error)
	repositories(context.Context, int64) ([]repository, error)
	projectEnvironments(context.Context, int64, environmentVisibility) ([]projectEnvironment, error)
	issueOrganizations(context.Context) ([]issueOrganization, error)
	lookupIssue(context.Context, string, string, int64) (issueLocation, error)
	authenticateProject(context.Context, int64, string) (project, error)
	issues(context.Context, int64, issueListOptions) ([]issue, error)
	issue(context.Context, int64, int64) (issue, error)
	issueAssignment(context.Context, int64, int64, bool) (issueAssignment, error)
	issueComments(context.Context, int64, int64, bool) ([]issueComment, error)
	issueTags(context.Context, int64, int64) ([]issueTagGroup, error)
	events(context.Context, int64, int64) ([]event, error)
	event(context.Context, int64, int64, string) (event, error)
	saveEvent(context.Context, int64, event) (int64, error)
	userReports(context.Context, int64, int64) ([]userReport, error)
	saveUserReport(context.Context, int64, userReport) error
}

type project struct {
	ID                       int64
	Name                     string
	OrganizationIngestPaused bool
	OrganizationDropRate     int
	IngestDropRate           int
	Organization             string
	OrganizationID           int64
	TeamNames                string
	Slug                     string
	Platform                 string
}

type issueListOptions struct {
	environment string
	status      *issueStatus
	sort        issueSort
	query       string
	tagKey      string
	tagValue    string
}

const issueTitleWildcard = `strpos($4, '*') > 0 AND i.title ILIKE '%' || replace($4, '*', '%') || '%'`

type issue struct {
	ID                int64
	Title             string
	Count             int64
	ShortNumber       int64
	ShortID           string
	Status            issueStatus
	ResolvedInRelease string
}

type event struct {
	clientAddress   netip.Addr
	ArchivedID      string
	ID              string
	Type            string
	Message         string
	ReceivedAt      time.Time
	Frames          []frame
	CSP             *cspReport
	Details         *eventDetails
	MessageOnly     bool
	LogMessage      string
	sdkMessage      sdkMessageSource
	browserEnvelope bool
	causes          []sentryException
	searchURL       string
	Level           string
	Environment     string
	Release         string
	ReleaseLink     bool
	Tags            map[string]string
	Grouping        issueGroupingHints
	debugImages     map[string]uuid.UUID
}

func (item event) Causes() []sentryException {
	return item.causes
}

type frame struct {
	Variables json.RawMessage `json:"vars,omitempty"`
	source    *sourceExcerpt
	Function  string `json:"function"`
	Filename  string `json:"filename"`
	Line      int    `json:"lineno"`
	Column    int    `json:"colno,omitempty"`
	AbsPath   string `json:"abs_path,omitempty"`
	Module    string `json:"module,omitempty"`
	InApp     bool   `json:"in_app,omitempty"`
}

// The optional JavaScript coordinates do not affect normal SDK ingestion.
func (f *frame) UnmarshalJSON(data []byte) error {
	type frameFields frame
	body := struct {
		*frameFields
		Variables json.RawMessage `json:"vars"`
		Column    json.RawMessage `json:"colno"`
		AbsPath   json.RawMessage `json:"abs_path"`
	}{frameFields: (*frameFields)(f)}
	if err := json.Unmarshal(data, &body); err != nil {
		return err
	}
	f.Variables = readFrameVariables(body.Variables)
	_ = json.Unmarshal(body.Column, &f.Column)
	_ = json.Unmarshal(body.AbsPath, &f.AbsPath)
	return nil
}

func randomBytes(size int) []byte {
	key := make([]byte, size)
	rand.Read(key)
	return key
}

func randomEventID() string {
	id := randomBytes(16)
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return hex.EncodeToString(id)
}

var errDuplicateEvent = errors.New("duplicate event")

func eventFingerprint(item event) [32]byte {
	var top frame
	if len(item.Frames) > 0 {
		top = item.Frames[len(item.Frames)-1]
	}
	identity, _ := json.Marshal([4]string{item.Type, item.Message, top.Function, top.Filename})
	return sha256.Sum256(identity)
}
