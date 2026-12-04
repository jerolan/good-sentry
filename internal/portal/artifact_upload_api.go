package portal

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

type artifactUploads struct {
	blobDir   string
	publicURL url.URL
	slot      chan struct{}
}

const artifactUploadAccess = glitchTipAPICredential + `,
membership AS (
	SELECT o.id, o.slug, c.user_id,
		(c.scopes & CASE WHEN m.role = 0 THEN $5::bigint ELSE $2::bigint END) <> 0 AS permitted
	FROM organizations_ext_organization o
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN credential c ON c.user_id = m.user_id
	WHERE NOT o.is_deleted AND m.role IN (0, 1, 2, 3)
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership WHERE NOT permitted),
	COALESCE((SELECT id FROM membership WHERE permitted), 0),
	COALESCE((SELECT slug FROM membership WHERE permitted), ''),
	COALESCE((SELECT user_id FROM membership WHERE permitted), 0)
`

type artifactUploadOwner struct {
	orgID, userID int64
	orgSlug       string
}

func (s *glitchTipV7Store) artifactUploadCaller(w http.ResponseWriter, r *http.Request) (artifactUploadOwner, bool) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return artifactUploadOwner{}, false
	}
	id, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, allowed, denied bool
	var owner artifactUploadOwner
	err := s.db.QueryRow(r.Context(), artifactUploadAccess, token, glitchTipReleaseChildScope, id, slug, glitchTipReleaseScope).
		Scan(&authenticated, &allowed, &denied, &owner.orgID, &owner.orgSlug, &owner.userID)
	switch {
	case err != nil:
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Unable to check artifact upload permissions.")
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed || denied:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The token or organization role lacks permission to upload artifacts.")
	case owner.orgID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		return owner, true
	}
	return artifactUploadOwner{}, false
}

func (s *glitchTipV7Store) artifactUploadInfo(w http.ResponseWriter, r *http.Request) {
	owner, allowed := s.artifactUploadCaller(w, r)
	if !allowed {
		return
	}
	endpoint := s.artifactUploads.publicURL
	endpoint.Path = "/api/0/organizations/" + owner.orgSlug + "/chunk-upload/"
	_ = json.NewEncoder(w).Encode(map[string]any{
		"url": endpoint.String(), "chunkSize": artifactChunkLimit, "chunksPerRequest": 1,
		"maxFileSize": artifactArchiveLimit, "maxRequestSize": artifactChunkLimit, "concurrency": 1,
		"hashAlgorithm": "sha1", "compression": []string{"gzip"},
		// CLI 2.58.2 uses release_files to select its chunk uploader and then
		// artifact_bundles to select the actual assembly endpoint.
		"accept": []string{"release_files", "artifact_bundles"},
	})
}

func (a *artifactUploads) acquire(w http.ResponseWriter) bool {
	select {
	case a.slot <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "1")
		writeGlitchTipAPIError(w, http.StatusTooManyRequests, "Another artifact upload is in progress.")
		return false
	}
}

func (o artifactUploadOwner) pendingPrefix() string {
	return fmt.Sprintf(".goodsentry-pending-%d-%d-", o.orgID, o.userID)
}

func (s *glitchTipV7Store) uploadArtifactChunk(w http.ResponseWriter, r *http.Request) {
	owner, allowed := s.artifactUploadCaller(w, r)
	if !allowed || !s.artifactUploads.acquire(w) {
		return
	}
	defer func() { <-s.artifactUploads.slot }()

	data, checksum, err := readArtifactChunk(w, r)
	if err != nil {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Expected one gzip chunk with a matching checksum.")
		return
	}
	root, err := os.OpenRoot(s.artifactUploads.blobDir)
	if err != nil {
		writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Artifact storage is unavailable.")
		return
	}
	defer root.Close()
	pending, err := openPendingArtifacts(root, true)
	if err != nil {
		writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Artifact storage is unavailable.")
		return
	}
	defer pending.Close()
	if err := stageArtifactChunk(pending, owner.pendingPrefix(), checksum, data); err != nil {
		writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Artifact storage is unavailable.")
		return
	}
	_, _ = w.Write([]byte("null\n"))
}

func readArtifactChunk(w http.ResponseWriter, r *http.Request) ([]byte, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, artifactChunkLimit+(128<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, "", err
	}
	part, err := reader.NextPart()
	if err != nil {
		return nil, "", err
	}
	defer part.Close()
	if part.FormName() != "file_gzip" || !validArtifactChecksum(part.FileName()) {
		return nil, "", errArtifactBundle
	}
	gzipReader, err := gzip.NewReader(part)
	if err != nil {
		return nil, "", err
	}
	defer gzipReader.Close()
	data, err := io.ReadAll(io.LimitReader(gzipReader, artifactChunkLimit+1))
	if err != nil || len(data) > artifactChunkLimit || artifactChecksum(data) != part.FileName() {
		return nil, "", errArtifactBundle
	}
	_, err = reader.NextPart()
	if !errors.Is(err, io.EOF) {
		return nil, "", errArtifactBundle
	}
	return data, part.FileName(), nil
}

type artifactAssemblyRequest struct {
	Version  string   `json:"version"`
	Projects []string `json:"projects"`
	Checksum string   `json:"checksum"`
	Chunks   []string `json:"chunks"`
}

func (s *glitchTipV7Store) assembleArtifactBundle(w http.ResponseWriter, r *http.Request) {
	owner, allowed := s.artifactUploadCaller(w, r)
	if !allowed || !s.artifactUploads.acquire(w) {
		return
	}
	defer func() { <-s.artifactUploads.slot }()
	var payload artifactAssemblyRequest
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	if err := reader.Decode(&payload); err != nil || !validReleaseMetadata(payload.Version) ||
		payload.Version == "" || len(payload.Projects) != 1 || payload.Projects[0] == "" ||
		strings.ContainsAny(payload.Projects[0], "/\x00") || !validArtifactChecksum(payload.Checksum) ||
		!validArtifactChunks(payload.Chunks) {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Expected one project, a named release, and one or two artifact chunks.")
		return
	}

	root, err := os.OpenRoot(s.artifactUploads.blobDir)
	if err != nil {
		writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Artifact storage is unavailable.")
		return
	}
	defer root.Close()

	pending, err := openPendingArtifacts(root, false)
	if errors.Is(err, os.ErrNotExist) {
		writeArtifactAssembly(w, "not_found", payload.Chunks)
		return
	}
	if err != nil {
		writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Artifact storage is unavailable.")
		return
	}
	defer pending.Close()
	data, missing, err := loadArtifactArchive(pending, owner.pendingPrefix(), payload.Chunks)
	if err != nil {
		if errors.Is(err, errArtifactBundle) {
			writeGlitchTipAPIError(w, http.StatusBadRequest, "Artifact chunks exceed the bundle limit or do not match their checksums.")
		} else {
			writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Artifact storage is unavailable.")
		}
		return
	}
	if len(missing) != 0 {
		writeArtifactAssembly(w, "not_found", missing)
		return
	}
	if artifactChecksum(data) != payload.Checksum {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Assembled artifact checksum does not match.")
		return
	}
	pairs, err := readArtifactBundle(data, owner.orgSlug, payload.Projects[0], payload.Version)
	if err != nil {
		removeArtifactChunks(pending, owner.pendingPrefix(), payload.Chunks)
		writeGlitchTipAPIError(w, http.StatusBadRequest, errArtifactBundle.Error())
		return
	}
	err = s.publishArtifactPairs(r.Context(), root, owner, payload, pairs)
	if errors.Is(err, pgx.ErrNoRows) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Project not found.")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "artifact assembly failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Unable to store artifact bundle.")
		return
	}
	removeArtifactChunks(pending, owner.pendingPrefix(), payload.Chunks)
	slog.InfoContext(r.Context(), "artifact bundle assembled", "chunks", len(payload.Chunks), "archive_bytes", len(data))
	writeArtifactAssembly(w, "ok", []string{})
}

func validArtifactChunks(chunks []string) bool {
	if len(chunks) == 0 || len(chunks) > artifactMaxChunks {
		return false
	}
	for _, checksum := range chunks {
		if !validArtifactChecksum(checksum) {
			return false
		}
	}
	return true
}

func writeArtifactAssembly(w http.ResponseWriter, state string, missing []string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"state": state, "missingChunks": missing})
}
