package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	trashInfoSuffix     = ".trashinfo"
	trashInfoTimeLayout = "2006-01-02T15:04:05"
)

type backup struct {
	id         string
	path       string
	original   string
	file       fs.FileInfo
	backupTime time.Time
	infoMtime  time.Time
}

func (m *trashManager) inspect(path string, opts options) (int, error) {
	var abs string
	if path != "" {
		var err error
		abs, err = filepath.Abs(path)
		if err != nil {
			return 0, err
		}
	}
	backups, err := m.backupsFor(abs)
	if err != nil {
		return 0, err
	}
	if opts.log {
		return 0, printBackupLog(os.Stdout, path, backups)
	}
	for _, b := range backups {
		if opts.backupID == "" || opts.backupID == b.id {
			return diffBackup(b, abs)
		}
	}
	if opts.backupID != "" {
		return 0, fmt.Errorf("backup %q not found for %q", opts.backupID, path)
	}
	return 0, fmt.Errorf("no backups found for %q", path)
}

// An empty path lists all backups, with one entry per top-level item in the trash.
func (m *trashManager) backupsFor(abs string) ([]backup, error) {
	entries, err := os.ReadDir(m.infoDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(filepath.Dir(m.root))
	if err != nil {
		return nil, err
	}

	var backups []backup
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), trashInfoSuffix)
		if !ok || !entry.Type().IsRegular() || id == "" || id == "." || id == ".." {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.infoDir, entry.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		original, backupTime := parseTrashInfo(string(data), base)
		if original == "" {
			continue
		}
		rel := "."
		if abs != "" {
			rel, err = filepath.Rel(original, abs)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
		}
		stored, file, err := backupPath(filepath.Join(m.filesDir, id), rel)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		infoMtime := info.ModTime()
		if backupTime.IsZero() {
			backupTime = infoMtime
		}
		backups = append(backups, backup{
			id:         id,
			path:       stored,
			original:   original,
			file:       file,
			backupTime: backupTime,
			infoMtime:  infoMtime,
		})
	}

	sort.SliceStable(backups, func(i, j int) bool {
		a, b := backups[i], backups[j]
		if !a.backupTime.Equal(b.backupTime) {
			return a.backupTime.After(b.backupTime)
		}
		return a.infoMtime.After(b.infoMtime)
	})
	return backups, nil
}

func parseTrashInfo(data, base string) (string, time.Time) {
	header, body, _ := strings.Cut(data, "\n")
	if strings.TrimSuffix(header, "\r") != "[Trash Info]" {
		return "", time.Time{}
	}
	fields := make(map[string]string, 2)
	for _, line := range strings.Split(body, "\n") {
		key, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if ok && (key == "Path" || key == "DeletionDate") {
			if _, exists := fields[key]; !exists {
				fields[key] = value
			}
		}
	}
	path, err := url.PathUnescape(fields["Path"])
	if err != nil || path == "" {
		return "", time.Time{}
	}
	if !filepath.IsAbs(path) {
		if strings.Contains("/"+path+"/", "/../") {
			return "", time.Time{}
		}
		path = filepath.Join(base, path)
	}
	date, _ := time.ParseInLocation(trashInfoTimeLayout, fields["DeletionDate"], time.Local)
	return filepath.Clean(path), date
}

func backupPath(path, rel string) (string, fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if rel == "." {
		return path, info, err
	}
	// The snapshot stores symlinks without copying their targets through the link.
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if err != nil {
			break
		}
		if !info.IsDir() {
			return "", nil, fs.ErrNotExist
		}
		path = filepath.Join(path, part)
		info, err = os.Lstat(path)
	}
	return path, info, err
}

func printBackupLog(w io.Writer, path string, backups []backup) error {
	if len(backups) == 0 {
		if path == "" {
			_, err := fmt.Fprintln(w, "No backups found.")
			return err
		}
		_, err := fmt.Fprintf(w, "No backups found for %q.\n", path)
		return err
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	header := "ID\tBACKUP TIME\tMTIME\tSIZE (BYTES)"
	if path == "" {
		header += "\tORIGINAL PATH"
	}
	fmt.Fprintln(table, header)
	for _, b := range backups {
		fmt.Fprintf(table, "%q\t%s\t%s\t%d", b.id, b.backupTime.Local().Format(time.DateTime),
			b.file.ModTime().Local().Format(time.DateTime), b.file.Size())
		if path == "" {
			fmt.Fprintf(table, "\t%q", b.original)
		}
		fmt.Fprintln(table)
	}
	return table.Flush()
}

func diffBackup(b backup, path string) (int, error) {
	if !b.file.Mode().IsRegular() {
		return 0, fmt.Errorf("backup %q is not a regular file", b.id)
	}
	current, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if !current.Mode().IsRegular() {
		return 0, fmt.Errorf("%q is not a regular file", path)
	}
	cmd := exec.Command("diff", "-u", "--", b.path, path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return 1, nil
		}
		return 0, fmt.Errorf("diff failed: %w", err)
	}
	return 0, nil
}
