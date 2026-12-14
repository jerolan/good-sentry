package portal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	pendingArtifactDir  = ".goodsentry-upload"
	pendingArtifactTTL  = 15 * time.Minute
	maxPendingArtifacts = 32
	maxPendingBytes     = 256 << 20
)

func openPendingArtifacts(root *os.Root, create bool) (*os.Root, error) {
	if create {
		if err := root.Mkdir(pendingArtifactDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return root.OpenRoot(pendingArtifactDir)
}

func stageArtifactChunk(root *os.Root, owner, checksum string, data []byte) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	const entryLimit = 2 * maxPendingArtifacts * artifactMaxChunks
	items, err := dir.ReadDir(entryLimit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(items) > entryLimit {
		return errors.New("artifact pending directory is over its entry limit")
	}

	name := owner + checksum
	owners := make(map[string]struct{})
	var previous []os.FileInfo
	pendingBytes := int64(len(data))
	for _, item := range items {
		if item.Name() == name {
			continue
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && time.Since(info.ModTime()) > pendingArtifactTTL {
			if err := root.Remove(item.Name()); err != nil {
				return err
			}
			continue
		}
		pendingBytes += info.Size()
		prefix := pendingArtifactOwner(info.Name())
		owners[prefix] = struct{}{}
		if prefix == owner {
			previous = append(previous, info)
		}
	}
	if _, present := owners[owner]; !present && len(owners) >= maxPendingArtifacts {
		return errors.New("artifact pending directory is full")
	}

	// The CLI sends chunks in serial order. If this caller starts a new upload
	// while an old one is pending, retain at most one bundle worth of chunks.
	slices.SortFunc(previous, func(a, b os.FileInfo) int {
		if order := a.ModTime().Compare(b.ModTime()); order != 0 {
			return order
		}
		return strings.Compare(a.Name(), b.Name())
	})
	staleFiles := previous[:max(0, len(previous)-artifactMaxChunks+1)]
	for _, stale := range staleFiles {
		pendingBytes -= stale.Size()
	}
	if pendingBytes > maxPendingBytes {
		return errors.New("artifact pending directory is full")
	}
	for _, stale := range staleFiles {
		if err := root.Remove(stale.Name()); err != nil {
			return err
		}
	}
	return placeArtifactBlob(root, name, data, true)
}

func pendingArtifactOwner(name string) string {
	if split := strings.LastIndexByte(name, '-'); split >= 0 && validArtifactChecksum(name[split+1:]) {
		return name[:split+1]
	}
	return name
}

func loadArtifactArchive(root *os.Root, owner string, checksums []string) ([]byte, []string, error) {
	archive := make([]byte, len(checksums)*artifactChunkLimit)
	var missing []string
	var size int
	for _, checksum := range checksums {
		n, err := readPendingArtifact(root, owner+checksum, archive[size:])
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, checksum)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if artifactChecksum(archive[size:size+n]) != checksum {
			return nil, nil, errArtifactBundle
		}
		size += n
	}
	return archive[:size], missing, nil
}

func readPendingArtifact(root *os.Root, name string, destination []byte) (int, error) {
	file, err := root.Open(name)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > artifactChunkLimit ||
		info.Size() > int64(len(destination)) {
		return 0, errArtifactBundle
	}
	if time.Since(info.ModTime()) > pendingArtifactTTL {
		if err := root.Remove(name); err != nil {
			return 0, err
		}
		return 0, os.ErrNotExist
	}
	return io.ReadFull(file, destination[:int(info.Size())])
}

func removeArtifactChunks(root *os.Root, owner string, checksums []string) {
	for _, checksum := range checksums {
		_ = root.Remove(owner + checksum)
	}
}

func placeArtifactBlob(root *os.Root, name string, data []byte, pending bool) error {
	tmp := ".goodsentry-tmp-" + uuid.NewString()
	mode := os.FileMode(0o644)
	if pending {
		mode = 0o600
	}
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if pending {
		return root.Rename(tmp, name)
	}
	err = root.Link(tmp, name)
	if errors.Is(err, os.ErrExist) {
		existing, openErr := root.Open(name)
		if openErr != nil {
			return openErr
		}
		defer existing.Close()
		info, infoErr := existing.Stat()
		if infoErr != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
			return errArtifactBundle
		}
		content, readErr := io.ReadAll(io.LimitReader(existing, int64(len(data)+1)))
		if readErr != nil || !bytes.Equal(content, data) {
			return errArtifactBundle
		}
		return nil
	}
	return err
}

func (s *postgresStore) publishArtifactPairs(ctx context.Context, root *os.Root, owner artifactUploadOwner,
	payload artifactAssemblyRequest, pairs []artifactPair,
) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var projectID int64
		err := tx.QueryRow(ctx, `
			SELECT p.id FROM projects_project p
			JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
			WHERE p.organization_id = $1 AND p.slug = $2 AND NOT p.is_deleted
			FOR UPDATE OF o`, owner.orgID, payload.Projects[0]).Scan(&projectID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		releaseID, err := ensureRelease(ctx, tx, owner.orgID, payload.Version, nil, nil, now)
		if err != nil {
			return err
		}
		if err := linkReleaseProjects(ctx, tx, releaseID, []int64{projectID}); err != nil {
			return err
		}
		for _, pair := range pairs {
			if err := persistArtifactPair(ctx, tx, root, now, owner.orgID, releaseID, pair); err != nil {
				return err
			}
		}
		dir, err := root.Open(".")
		if err != nil {
			return err
		}
		defer dir.Close()
		return dir.Sync()
	})
}

func persistArtifactPair(ctx context.Context, tx pgx.Tx, root *os.Root, now time.Time, orgID, releaseID int64, pair artifactPair) error {
	scriptHash, mapHash := artifactChecksum(pair.script.data), artifactChecksum(pair.sourceMap.data)
	var existing bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM sourcecode_debugsymbolbundle b
			JOIN files_file script ON script.id = b.file_id
			JOIN files_file source_map ON source_map.id = b.sourcemap_file_id
			WHERE b.organization_id = $1 AND b.release_id = $2 AND b.debug_id = $3
				AND script.checksum = $4 AND source_map.checksum = $5
		)`, orgID, releaseID, pair.debugID.String(), scriptHash, mapHash).Scan(&existing)
	if err != nil || existing {
		return err
	}
	script, err := persistReleaseArtifact(ctx, tx, root, now, pair.script, scriptHash)
	if err != nil {
		return err
	}
	sourceMap, err := persistReleaseArtifact(ctx, tx, root, now, pair.sourceMap, mapHash)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO sourcecode_debugsymbolbundle (organization_id, release_id, debug_id, file_id, sourcemap_file_id, created, last_used, data)
		VALUES ($1, $2, $3, $4, $5, $6, $6, '{}'::jsonb)
		ON CONFLICT (organization_id, debug_id) DO UPDATE
		SET release_id = EXCLUDED.release_id, file_id = EXCLUDED.file_id,
			sourcemap_file_id = EXCLUDED.sourcemap_file_id, last_used = EXCLUDED.last_used
	`, orgID, releaseID, pair.debugID.String(), script, sourceMap, now)
	return err
}

func persistReleaseArtifact(ctx context.Context, tx pgx.Tx, root *os.Root, now time.Time, artifact releaseArtifact, checksum string) (int64, error) {
	_, err := tx.Exec(ctx, `
		INSERT INTO files_fileblob (created, checksum, size, blob) VALUES ($1, $2, $3, $4)
		ON CONFLICT (checksum) DO NOTHING`, now, checksum, len(artifact.data), "uploads/file_blobs/"+checksum)
	if err != nil {
		return 0, err
	}
	var blobID int64
	var storageName string
	if err := tx.QueryRow(ctx, "SELECT id, blob FROM files_fileblob WHERE checksum = $1 FOR KEY SHARE", checksum).
		Scan(&blobID, &storageName); err != nil {
		return 0, err
	}
	name, found := strings.CutPrefix(storageName, "uploads/file_blobs/")
	if !found || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return 0, errArtifactBundle
	}
	if err := placeArtifactBlob(root, name, artifact.data, false); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO files_file (created, name, type, headers, size, checksum, blob_id)
		VALUES ($1, $2, $3, $4, 0, $5, $6) RETURNING id`,
		now, artifact.name, artifact.kind, artifact.headers, checksum, blobID).Scan(&id)
	return id, err
}
