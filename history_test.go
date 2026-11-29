package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupsFor(t *testing.T) {
	root := t.TempDir()
	trash := &trashManager{
		root:     filepath.Join(root, "Trash"),
		filesDir: filepath.Join(root, "Trash", "files"),
		infoDir:  filepath.Join(root, "Trash", "info"),
	}
	if err := os.MkdirAll(trash.infoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setMtime := func(path string, mtime time.Time) {
		t.Helper()
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	name := "notes +%.txt"
	original := filepath.Join(root, "project", name)
	older := time.Unix(1700000000, 0)
	newer := older.Add(2 * time.Second)
	for _, id := range []string{"z-latest", "a-previous", "orphan"} {
		write(filepath.Join(trash.infoDir, id+trashInfoSuffix),
			"[Trash Info]\nPath="+encodeTrashPath(original)+"\nDeletionDate=2024-01-02T15:04:05\n")
	}
	latest := filepath.Join(trash.filesDir, "z-latest")
	write(latest, "new")
	write(filepath.Join(trash.filesDir, "a-previous"), "older")
	setMtime(latest, older)
	setMtime(filepath.Join(trash.filesDir, "a-previous"), newer)
	setMtime(filepath.Join(trash.infoDir, "z-latest"+trashInfoSuffix), newer)
	setMtime(filepath.Join(trash.infoDir, "a-previous"+trashInfoSuffix), older)

	write(filepath.Join(trash.infoDir, "snapshot"+trashInfoSuffix),
		"[Trash Info]\r\nPath=project\r\nDeletionDate=2024-01-01T15:04:05\r\n")
	write(filepath.Join(trash.filesDir, "snapshot", name), "directory copy")
	other := filepath.Join(root, "other", name)
	write(filepath.Join(trash.infoDir, name+trashInfoSuffix),
		"[Trash Info]\nPath="+encodeTrashPath(other)+"\nDeletionDate=2024-01-03T15:04:05\n")
	write(filepath.Join(trash.filesDir, name), "same basename")
	write(filepath.Join(trash.infoDir, "link"+trashInfoSuffix),
		"[Trash Info]\nPath=project\nDeletionDate=2023-12-31T15:04:05\n")
	if err := os.Symlink("snapshot", filepath.Join(trash.filesDir, "link")); err != nil {
		t.Fatal(err)
	}

	backups, err := trash.backupsFor(original)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"z-latest", "a-previous", "snapshot"}
	if len(backups) != len(want) {
		t.Fatalf("got %d backups, want %d: %v", len(backups), len(want), backups)
	}
	for i, id := range want {
		if backups[i].id != id {
			t.Errorf("backup %d = %q, want %q", i, backups[i].id, id)
		}
	}
	if file := backups[0].file; file.Size() != 3 || !file.ModTime().Equal(older) {
		t.Errorf("latest backup size = %d and mtime = %s, want 3 and %s", file.Size(), file.ModTime(), older)
	}
	var log strings.Builder
	if err := printBackupLog(&log, original, backups[:1]); err != nil {
		t.Fatal(err)
	}
	_, row, _ := strings.Cut(log.String(), "\n")
	fields := strings.Fields(row)
	if len(fields) != 6 || strings.Join(fields[1:3], " ") != "2024-01-02 15:04:05" ||
		strings.Join(fields[3:5], " ") != older.Local().Format(time.DateTime) {
		t.Errorf("unexpected log timestamps: %q", row)
	}

	t.Run("all backups", func(t *testing.T) {
		backups, err := trash.backupsFor("")
		if err != nil {
			t.Fatal(err)
		}
		project := filepath.Dir(original)
		want := []struct{ id, original string }{
			{name, other},
			{"z-latest", original},
			{"a-previous", original},
			{"snapshot", project},
			{"link", project},
		}
		if len(backups) != len(want) {
			t.Fatalf("got %d backups, want %d: %v", len(backups), len(want), backups)
		}
		for i, expected := range want {
			got := backups[i]
			if got.id != expected.id || got.original != expected.original {
				t.Errorf("backup %d = (%q, %q), want (%q, %q)", i, got.id, got.original, expected.id, expected.original)
			}
		}
	})
}
