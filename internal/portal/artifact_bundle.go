package portal

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/google/uuid"
)

const (
	artifactArchiveLimit  = 40 << 20
	artifactScriptLimit   = 8 << 20
	artifactChunkLimit    = 4 << 20
	artifactMaxChunks     = artifactArchiveLimit / artifactChunkLimit
	artifactExpandedLimit = 64 << 20
	artifactFileLimit     = 129
	artifactManifestLimit = 1 << 20
)

var errArtifactBundle = errors.New("expected a release artifact bundle with Debug-ID script/source-map pairs")

type artifactManifest struct {
	Organization string `json:"org"`
	Project      string `json:"project"`
	Release      string `json:"release"`
	Files        map[string]struct {
		Type    string            `json:"type"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	} `json:"files"`
}

type releaseArtifact struct {
	name, kind string
	headers    map[string]string
	data       []byte
}

type artifactPair struct {
	debugID           uuid.UUID
	script, sourceMap releaseArtifact
}

func artifactChecksum(data []byte) string {
	digest := sha1.Sum(data) // Blob and chunk keys use the SHA-1 digest.
	return hex.EncodeToString(digest[:])
}

func validArtifactChecksum(value string) bool {
	if len(value) != 40 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Only read named entries. The ZIP is never extracted to a filesystem.
func readArtifactBundle(data []byte, org, project, release string) ([]artifactPair, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(reader.File) > artifactFileLimit {
		return nil, errArtifactBundle
	}
	entries := make(map[string]*zip.File, len(reader.File))
	var expanded uint64
	for _, entry := range reader.File {
		if !fs.ValidPath(entry.Name) || !entry.Mode().IsRegular() || entries[entry.Name] != nil ||
			entry.UncompressedSize64 > artifactExpandedLimit-expanded {
			return nil, errArtifactBundle
		}
		expanded += entry.UncompressedSize64
		entries[entry.Name] = entry
	}

	var manifest artifactManifest
	raw, err := readArtifactEntry(entries["manifest.json"], artifactManifestLimit)
	if err != nil || json.Unmarshal(raw, &manifest) != nil || manifest.Organization != org ||
		manifest.Project != project || manifest.Release != release ||
		len(manifest.Files) == 0 || len(manifest.Files) != len(entries)-1 {
		return nil, errArtifactBundle
	}

	byID := make(map[uuid.UUID]*artifactPair)
	for name, meta := range manifest.Files {
		id, err := uuid.Parse(meta.Headers["debug-id"])
		if id == uuid.Nil || err != nil || name == "manifest.json" || !strings.HasPrefix(name, "files/") {
			return nil, errArtifactBundle
		}
		fileName := path.Base(meta.URL)
		if fileName == "." || fileName == "/" || len(fileName) > 255 || strings.ContainsRune(fileName, 0) {
			return nil, errArtifactBundle
		}
		pair := byID[id]
		if pair == nil {
			pair = &artifactPair{debugID: id}
			byID[id] = pair
		}
		file := releaseArtifact{name: fileName, kind: meta.Type, headers: meta.Headers}
		switch meta.Type {
		case "minified_source":
			if pair.script.name != "" {
				return nil, errArtifactBundle
			}
			file.data, err = readArtifactEntry(entries[name], artifactScriptLimit)
			pair.script = file
		case "source_map":
			if pair.sourceMap.name != "" {
				return nil, errArtifactBundle
			}
			file.data, err = readArtifactEntry(entries[name], maxBrowserSourceMapBytes)
			pair.sourceMap = file
		default:
			return nil, errArtifactBundle
		}
		if err != nil {
			return nil, err
		}
	}

	pairs := make([]artifactPair, 0, len(byID))
	for _, pair := range byID {
		if pair.script.name == "" || pair.sourceMap.name == "" {
			return nil, errArtifactBundle
		}
		pairs = append(pairs, *pair)
	}
	return pairs, nil
}

func readArtifactEntry(entry *zip.File, limit int64) ([]byte, error) {
	if entry == nil || entry.UncompressedSize64 > uint64(limit) {
		return nil, errArtifactBundle
	}
	reader, err := entry.Open()
	if err != nil {
		return nil, errArtifactBundle
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || len(data) > int(limit) {
		return nil, errArtifactBundle
	}
	return data, nil
}
