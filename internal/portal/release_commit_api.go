package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const glitchTipReleaseCommitDocumentSQL = `COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', item.value->'id',
			'message', COALESCE(item.value->'message', '""'::jsonb),
			'dateCreated', COALESCE(item.value->'dateCreated', item.value->'date_created'),
			'authorName', COALESCE(item.value->'authorName', item.value->'author_name'),
			'authorEmail', COALESCE(item.value->'authorEmail', item.value->'author_email')
		) ORDER BY item.position)
		FROM jsonb_array_elements(
			CASE WHEN jsonb_typeof(r.data->'commits') = 'array' THEN r.data->'commits' ELSE '[]'::jsonb END
		) WITH ORDINALITY AS item(value, position)
	), '[]'::jsonb)`

const glitchTipCommitAPIRead = glitchTipReleaseChildTarget + `
, result AS (
	SELECT ` + glitchTipReleaseCommitDocumentSQL + ` AS document
	FROM releases_release r JOIN visible_release v ON v.id = r.id
)
` + glitchTipReleaseChildResult

const glitchTipCommitAPIWrite = glitchTipReleaseChildTarget + `
, updated AS (
	UPDATE releases_release r SET data = jsonb_set(r.data, '{commits}', $7::jsonb, true), commit_count = $8
	FROM visible_release v WHERE r.id = v.id AND $9::boolean
	RETURNING r.*
), result AS (
	SELECT ` + glitchTipReleaseAPIJSON + ` AS document
	FROM updated r
	LEFT JOIN sourcecode_repository src ON src.id = r.repository_id AND src.organization_id = r.organization_id
)
` + glitchTipReleaseChildResult

func (s *glitchTipV7Store) releaseCommitAPI(w http.ResponseWriter, r *http.Request) {
	s.releaseChildAPI(w, r, glitchTipCommitAPIRead, glitchTipCommitAPIWrite, http.StatusOK,
		"Expected an array of commits with IDs and optional message and author strings.", func() ([]any, bool) {
			commits, valid := readReleaseCommitAPI(w, r)
			return []any{commits.Items, commits.Count}, valid
		})
}

func readReleaseCommitAPI(w http.ResponseWriter, r *http.Request) (releaseCommitList, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		return releaseCommitList{}, false
	}
	var raw []map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil || raw == nil || len(raw) > 32767 {
		return releaseCommitList{}, false
	}
	list := releaseCommitList{Count: len(raw), Items: make([]releaseCommit, 0, min(1000, len(raw)))}
	for index, item := range raw {
		var commit releaseCommit
		for _, field := range []struct {
			name string
			out  *string
		}{{"id", &commit.ID}, {"message", &commit.Message}, {"authorName", &commit.AuthorName}, {"authorEmail", &commit.AuthorEmail}} {
			input, present := item[field.name]
			if !present && field.name != "id" {
				continue
			}
			var value *string
			if json.Unmarshal(input, &value) != nil || value == nil || strings.ContainsRune(*value, 0) {
				return releaseCommitList{}, false
			}
			*field.out = *value
		}
		if index < 1000 {
			list.Items = append(list.Items, commit)
		}
	}
	return list, true
}
