package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathStatsRecursive(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("abc"), 0o644); err != nil {
		t.Fatalf("WriteFile a.txt failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatalf("WriteFile b.txt failed: %v", err)
	}

	files, bytes, err := pathStats(dir)
	if err != nil {
		t.Fatalf("pathStats returned error: %v", err)
	}
	if files != 2 {
		t.Fatalf("files=%d, want 2", files)
	}
	if bytes != 8 {
		t.Fatalf("bytes=%d, want 8", bytes)
	}
}

func TestHumanizeBytes(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
	}
	for _, tc := range cases {
		got := humanizeBytes(tc.in)
		if got != tc.want {
			t.Fatalf("humanizeBytes(%d)=%q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMoveCopiesToTrash(t *testing.T) {
	root := t.TempDir()
	m := &trashManager{
		root:     root,
		filesDir: filepath.Join(root, "files"),
		infoDir:  filepath.Join(root, "info"),
	}
	if err := os.MkdirAll(m.filesDir, 0o700); err != nil {
		t.Fatalf("MkdirAll filesDir failed: %v", err)
	}
	if err := os.MkdirAll(m.infoDir, 0o700); err != nil {
		t.Fatalf("MkdirAll infoDir failed: %v", err)
	}

	src := filepath.Join(root, "example.txt")
	content := []byte("hello")
	if err := os.WriteFile(src, content, 0o644); err != nil {
		t.Fatalf("WriteFile source failed: %v", err)
	}

	dst, err := m.Move(src)
	if err != nil {
		t.Fatalf("Move failed: %v", err)
	}
	if dst != filepath.Join(m.filesDir, "example.txt") {
		t.Fatalf("Move returned unexpected destination: %q", dst)
	}

	if _, err := os.Lstat(src); err != nil {
		t.Fatalf("original was removed after copy to trash: %v", err)
	}

	entries, err := os.ReadDir(m.filesDir)
	if err != nil {
		t.Fatalf("ReadDir trash failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry in trash, got %d", len(entries))
	}

	got, err := os.ReadFile(filepath.Join(m.filesDir, entries[0].Name()))
	if err != nil {
		t.Fatalf("ReadFile trash entry failed: %v", err)
	}
	if string(got) != string(content) {
		t.Fatalf("trash content=%q, want %q", got, content)
	}

	infos, err := os.ReadDir(m.infoDir)
	if err != nil {
		t.Fatalf("ReadDir info failed: %v", err)
	}
	if len(infos) != 1 {
		t.Fatalf("expected 1 info entry, got %d", len(infos))
	}
}
