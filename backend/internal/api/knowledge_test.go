package api

import (
	"path/filepath"
	"testing"
)

func TestNormalizeKnowledgeDirs(t *testing.T) {
	dir := t.TempDir()
	dirs, err := normalizeKnowledgeDirs([]string{" " + dir + " ", dir, ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) != 1 || dirs[0] != filepath.Clean(dir) {
		t.Fatalf("unexpected normalized dirs: %+v", dirs)
	}
	if _, err := normalizeKnowledgeDirs([]string{"relative/path"}); err == nil {
		t.Fatal("relative knowledge dir should be rejected")
	}
}
