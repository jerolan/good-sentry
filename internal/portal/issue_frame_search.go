package portal

import "strings"

// GlitchTip v7 indexes up to three nonempty filenames from a single stack.
func eventFrameSearchText(title string, frames []frame) string {
	parts := make([]string, 1, 4)
	parts[0] = title
	for i := len(frames) - 1; i >= 0 && len(parts) < 4; i-- {
		filename := frames[i].Filename
		filename = filename[strings.LastIndexByte(filename, '/')+1:]
		if filename == "" {
			continue
		}
		if chars := []rune(filename); len(chars) > 100 {
			filename = string(chars[:100])
		}
		parts = append(parts, filename)
	}
	return strings.Join(parts, " ")
}

const nativeIssueFrameSearch = `
EXISTS (
	SELECT 1 FROM events occurrence
	CROSS JOIN LATERAL (
		SELECT string_agg(name, ' ') AS names
		FROM (
			SELECT left(regexp_replace(fields->>'filename', '^.*/', ''), 100) AS name
			FROM jsonb_array_elements(occurrence.frames) WITH ORDINALITY AS stack(fields, position)
			WHERE regexp_replace(fields->>'filename', '^.*/', '') <> ''
			ORDER BY position DESC LIMIT 3
		) filenames
	) terms
	WHERE occurrence.project_id = i.project_id AND occurrence.issue_id = i.id
		AND terms.names IS NOT NULL
		AND to_tsvector('english', i.title || ' ' || terms.names) @@ plainto_tsquery('english', $4)
)
`
