package portal

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-sourcemap/sourcemap"
	"github.com/google/uuid"
)

const (
	maxBrowserSourceMapBytes = 1 << 20
	maxBrowserSourceMaps     = 4
)

type browserDebugImage struct {
	Type     string    `json:"type"`
	CodeFile string    `json:"code_file"`
	DebugID  uuid.UUID `json:"debug_id"`
}

type browserSourceMaps struct {
	blobDir string
	slots   chan struct{}
}

func browserDebugIDs(raw json.RawMessage) map[string]uuid.UUID {
	var meta struct {
		Images []json.RawMessage `json:"images"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return nil
	}
	ids := make(map[string]uuid.UUID, maxBrowserSourceMaps)
	for _, value := range meta.Images {
		var image browserDebugImage
		if json.Unmarshal(value, &image) == nil && image.Type == "sourcemap" &&
			image.CodeFile != "" && image.DebugID != uuid.Nil {
			ids[image.CodeFile] = image.DebugID
			if len(ids) == maxBrowserSourceMaps {
				break
			}
		}
	}
	return ids
}

// Resolve only maps already registered for the project's organization. The request
// provides a Debug ID and a matching code location, never a filesystem or network target.
func (s *postgresStore) resolveBrowserSourceMaps(ctx context.Context, projectID int64, item event) []frame {
	if s.browserSourceMaps == nil || len(item.debugImages) == 0 || len(item.Frames) == 0 {
		return nil
	}
	select {
	case s.browserSourceMaps.slots <- struct{}{}:
		defer func() { <-s.browserSourceMaps.slots }()
	default:
		return nil
	}

	root, err := os.OpenRoot(s.browserSourceMaps.blobDir)
	if err != nil {
		return nil
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	maps := make(map[uuid.UUID]*sourcemap.Consumer, maxBrowserSourceMaps)
	var resolved []frame
	remainingExcerpts := 8
	for i, generated := range item.Frames {
		if ctx.Err() != nil {
			break
		}
		codeFile := generated.AbsPath
		if codeFile == "" {
			codeFile = generated.Filename
		}
		debugID, found := item.debugImages[codeFile]
		if !found || generated.Line < 1 || generated.Column < 1 {
			continue
		}
		consumer, loaded := maps[debugID]
		if !loaded {
			consumer = s.loadBrowserSourceMap(ctx, root, projectID, debugID)
			maps[debugID] = consumer
		}
		if consumer == nil {
			continue
		}
		file, function, line, column, ok := sourceMapPosition(consumer, generated.Line, generated.Column)
		if !ok {
			continue
		}
		if resolved == nil {
			resolved = slices.Clone(item.Frames)
		}
		resolved[i].Filename, resolved[i].Line, resolved[i].Column = file, line, column
		resolved[i].AbsPath = codeFile
		if remainingExcerpts > 0 {
			resolved[i].source = sourceContext(consumer.SourceContent(file), line)
			remainingExcerpts--
		}
		if function != "" {
			resolved[i].Function = function
		}
	}
	return resolved
}

const browserSourceMapBlob = `
	SELECT blob.blob, blob.checksum
	FROM projects_project p
	JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
	JOIN sourcecode_debugsymbolbundle bundle ON bundle.organization_id = p.organization_id
	JOIN files_file script ON script.id = bundle.file_id AND script.blob_id IS NOT NULL
	JOIN files_file map ON map.id = bundle.sourcemap_file_id
	JOIN files_fileblob blob ON blob.id = map.blob_id
	WHERE p.id = $1 AND NOT p.is_deleted AND bundle.debug_id = $2
`

func (s *postgresStore) loadBrowserSourceMap(ctx context.Context, root *os.Root, projectID int64, debugID uuid.UUID) *sourcemap.Consumer {
	var storageName, checksum string
	if err := s.db.QueryRow(ctx, browserSourceMapBlob, projectID, debugID.String()).Scan(&storageName, &checksum); err != nil {
		return nil
	}
	blobName, found := strings.CutPrefix(storageName, "uploads/file_blobs/")
	if !found || !filepath.IsLocal(blobName) || filepath.Base(blobName) != blobName {
		return nil
	}
	f, err := root.Open(blobName)
	if err != nil {
		return nil
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxBrowserSourceMapBytes {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBrowserSourceMapBytes+1))
	if err != nil || len(data) > maxBrowserSourceMapBytes {
		return nil
	}
	hash := sha1.Sum(data) // The pinned file table identifies blobs by their SHA-1 digest.
	if hex.EncodeToString(hash[:]) != checksum {
		return nil
	}
	return parseBrowserSourceMap(data)
}

func parseBrowserSourceMap(data []byte) (consumer *sourcemap.Consumer) {
	defer func() {
		if recover() != nil {
			consumer = nil
		}
	}()
	consumer, err := sourcemap.Parse("", data)
	if err != nil {
		return nil
	}
	return consumer
}

func sourceMapPosition(consumer *sourcemap.Consumer, line, column int) (file, function string, originalLine, originalColumn int, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	file, _, originalLine, originalColumn, ok = consumer.Source(line, column-1)
	if !ok || file == "" || originalLine < 1 || originalColumn < 0 {
		return "", "", 0, 0, false
	}
	function = originalFunctionName(consumer.SourceContent(file), originalLine)
	return file, function, originalLine, originalColumn + 1, true
}

func clearSourceMapPositions(frames []frame) {
	for i := range frames {
		frames[i].Column = 0
		frames[i].AbsPath = ""
	}
}

var namedFunctionDeclaration = regexp.MustCompile(`^[ \t]*(?:export[ \t]+(?:default[ \t]+)?)?(?:async[ \t]+)?function[ \t]+([A-Za-z_$][A-Za-z0-9_$]*)[ \t]*\([^(){}]*\)[ \t]*(?::[ \t]*[A-Za-z_$][A-Za-z0-9_$]*)?[ \t]*$`)

// The name at a throw site may describe a local variable. Only use a
// simple enclosing declaration from embedded source, never a nearby token.
func originalFunctionName(source string, line int) string {
	if line < 1 || source == "" || line > len(source) {
		return ""
	}
	start := 0
	for n := 1; n < line; n++ {
		next := strings.IndexByte(source[start:], '\n')
		if next < 0 {
			return ""
		}
		start += next + 1
	}
	current, _, _ := strings.Cut(source[start:], "\n")
	prefix := source[:start]
	open := strings.LastIndexAny(prefix, "{}")
	if open < 0 || prefix[open] != '{' || strings.ContainsAny(current, "{}") {
		return ""
	}
	body := source[open+1 : start+len(current)]
	if strings.Contains(body, "=>") || strings.Contains(body, "/*") || strings.ContainsRune(body, '`') {
		return ""
	}
	header := prefix[strings.LastIndexByte(prefix[:open], '\n')+1 : open]
	match := namedFunctionDeclaration.FindStringSubmatch(header)
	if match == nil {
		return ""
	}
	return match[1]
}
