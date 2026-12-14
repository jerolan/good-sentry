package portal

import (
	"os"
	"strings"
	"testing"
)

func TestLargeArtifactAssembly(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var ids []string
	for _, part := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"} {
		data := []byte(part)
		id := artifactChecksum(data)
		if err := stageArtifactChunk(root, "local-", id, data); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if !validArtifactChunks(ids) {
		t.Fatal("declined nine chunks")
	}
	data, missing, err := loadArtifactArchive(root, "local-", ids)
	if err != nil || len(missing) > 0 || string(data) != "onetwothreefourfivesixseveneightnine" {
		t.Fatalf("lost ordered chunks: %v %v", missing, err)
	}
	if validArtifactChunks(append(ids, strings.Repeat("a", 40), strings.Repeat("b", 40))) {
		t.Fatal("accepted eleven chunks")
	}
}

func TestArtifactPendingByteBudget(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	other, err := root.Create("other-upload")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Truncate(maxPendingBytes); err != nil {
		t.Fatal(err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	data := []byte("next")
	if err := stageArtifactChunk(root, "local-", artifactChecksum(data), data); err == nil {
		t.Fatal("exceeded the shared byte budget")
	}
}
