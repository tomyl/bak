package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const version = "0.1.0"

type options struct {
	recursive     bool
	verbose       bool
	oneFileSystem bool
	showHelp      bool
	showVersion   bool
	log           bool
	diff          bool
	backupID      string
}

func main() {
	opts, paths, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	if opts.showHelp {
		printHelp()
		return
	}
	if opts.showVersion {
		fmt.Printf("bak %s\n", version)
		return
	}

	history := opts.log || opts.diff
	var path string
	if len(paths) == 1 {
		path = paths[0]
	}
	if opts.log && len(paths) > 0 && path == "" {
		fmt.Fprintln(os.Stderr, "--log accepts at most one file")
		os.Exit(2)
	}
	errorStatus := 1
	if opts.diff {
		if path == "" {
			fmt.Fprintln(os.Stderr, "--diff requires exactly one file")
			os.Exit(2)
		}
		errorStatus = 2
	}

	trash, err := newTrashManager(!history)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize trash: %v\n", err)
		os.Exit(errorStatus)
	}

	if history {
		status, err := trash.inspect(path, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			status = errorStatus
		}
		os.Exit(status)
	}

	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "missing operand")
		fmt.Fprintln(os.Stderr, "Try 'bak --help' for more information.")
		os.Exit(1)
	}

	tasks, err := plan(paths, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	hadErr := false
	trashedFiles := int64(0)
	trashedBytes := int64(0)
	for _, t := range tasks {
		files, bytes, statErr := pathStats(t.path)
		if statErr != nil {
			fmt.Fprintf(os.Stderr, "cannot back up %q: %v\n", t.path, statErr)
			hadErr = true
			continue
		}

		dst, err := trash.Move(t.path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot back up %q: %v\n", t.path, err)
			hadErr = true
			continue
		}
		if opts.verbose {
			fmt.Printf("backed up %q -> %q\n", t.path, dst)
		}
		trashedFiles += files
		trashedBytes += bytes
	}

	fmt.Printf("copied %d file(s) %s\n", trashedFiles, humanizeBytes(trashedBytes))

	if hadErr {
		os.Exit(1)
	}
}

type removalTask struct {
	path string
}

func plan(paths []string, opts options) ([]removalTask, error) {
	seen := map[string]struct{}{}
	out := make([]removalTask, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if p == "/" {
			return nil, fmt.Errorf("it is dangerous to operate recursively on '/'")
		}
		info, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			if !opts.recursive {
				return nil, fmt.Errorf("cannot back up %q: Is a directory", p)
			}
			if opts.oneFileSystem {
				ok, err := onSingleFilesystem(p)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, fmt.Errorf("cannot back up %q: crosses filesystem boundaries", p)
				}
			}
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[abs]; exists {
			continue
		}
		seen[abs] = struct{}{}
		out = append(out, removalTask{path: p})
	}
	return out, nil
}

func onSingleFilesystem(root string) (bool, error) {
	rootDev, err := deviceID(root)
	if err != nil {
		return false, err
	}
	ok := true
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dev, err := deviceID(path)
		if err != nil {
			return err
		}
		if dev != rootDev {
			ok = false
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return ok, nil
}

func deviceID(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil
}

func parseArgs(args []string) (options, []string, error) {
	opts := options{}
	paths := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			paths = append(paths, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			paths = append(paths, a)
			continue
		}
		if strings.HasPrefix(a, "--") {
			name := strings.TrimPrefix(a, "--")
			if id, ok := strings.CutPrefix(name, "diff="); ok {
				if id == "" {
					return options{}, nil, fmt.Errorf("--diff= requires a backup ID")
				}
				opts.diff = true
				opts.backupID = id
				continue
			}
			switch name {
			case "recursive", "directory":
				opts.recursive = true
			case "verbose":
				opts.verbose = true
			case "help":
				opts.showHelp = true
			case "version":
				opts.showVersion = true
			case "one-file-system":
				opts.oneFileSystem = true
			case "log":
				opts.log = true
			case "diff":
				opts.diff = true
			default:
				return options{}, nil, fmt.Errorf("unrecognized option %q", a)
			}
			continue
		}
		for _, c := range strings.TrimPrefix(a, "-") {
			switch c {
			case 'r', 'R':
				opts.recursive = true
			case 'v':
				opts.verbose = true
			default:
				return options{}, nil, fmt.Errorf("invalid option -- %q", string(c))
			}
		}
	}
	if opts.log && opts.diff {
		return options{}, nil, fmt.Errorf("--log and --diff cannot be combined")
	}
	return opts, paths, nil
}

type config struct {
	TrashDir string `json:"trash_dir,omitempty"`
}

func loadConfig() (config, error) {
	var cfg config
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return cfg, err
		}
		xdg = filepath.Join(home, ".config")
	}
	p := filepath.Join(xdg, "bak", "config")
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	defer f.Close()
	if err := json.NewDecoder(f).Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func expandHomeDir(path string) string {
	if path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return home
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

func defaultTrashRoot() (string, error) {
	xdg := os.Getenv("XDG_DATA_HOME")
	if xdg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		xdg = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(xdg, "Trash"), nil
}

type trashManager struct {
	root     string
	filesDir string
	infoDir  string
}

func newTrashManager(create bool) (*trashManager, error) {
	root, err := defaultTrashRoot()
	if err != nil {
		return nil, err
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: failed to load config: %v\n", err)
	} else if cfg.TrashDir != "" {
		root = expandHomeDir(cfg.TrashDir)
	}

	m := &trashManager{
		root:     root,
		filesDir: filepath.Join(root, "files"),
		infoDir:  filepath.Join(root, "info"),
	}
	if !create {
		return m, nil
	}
	if err := os.MkdirAll(m.filesDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(m.infoDir, 0o700); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *trashManager) Move(path string) (string, error) {
	origAbs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(origAbs); err != nil {
		return "", err
	}

	name := filepath.Base(origAbs)
	dstName, err := m.uniqueName(name)
	if err != nil {
		return "", err
	}
	dstPath := filepath.Join(m.filesDir, dstName)

	if err := copyPath(origAbs, dstPath); err != nil {
		return "", err
	}

	if err := m.writeInfo(dstName, origAbs); err != nil {
		_ = os.RemoveAll(dstPath)
		return "", err
	}
	return dstPath, nil
}

func (m *trashManager) uniqueName(base string) (string, error) {
	candidate := base
	for i := 0; i < 10000; i++ {
		f := filepath.Join(m.filesDir, candidate)
		inf := filepath.Join(m.infoDir, candidate+trashInfoSuffix)
		_, ferr := os.Lstat(f)
		_, ierr := os.Lstat(inf)
		if errors.Is(ferr, fs.ErrNotExist) && errors.Is(ierr, fs.ErrNotExist) {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s.%d", base, i+1)
	}
	return "", fmt.Errorf("too many name conflicts for %q", base)
}

func (m *trashManager) writeInfo(name, originalPath string) error {
	encoded := encodeTrashPath(originalPath)
	ts := time.Now().Local().Format(trashInfoTimeLayout)
	content := "[Trash Info]\nPath=" + encoded + "\nDeletionDate=" + ts + "\n"
	infoPath := filepath.Join(m.infoDir, name+trashInfoSuffix)
	return os.WriteFile(infoPath, []byte(content), 0o600)
}

func encodeTrashPath(p string) string {
	esc := url.PathEscape(p)
	return strings.ReplaceAll(esc, "%2F", "/")
}

func copyPath(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}

	switch mode := info.Mode(); {
	case mode&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	case mode.IsDir():
		if err := os.Mkdir(dst, mode.Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	case mode.IsRegular():
		if err := copyFile(src, dst, mode.Perm()); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("unsupported file type: %s", src)
	}
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer out.Close()

	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, out.Fd(), FICLONE, in.Fd())
	if e == 0 {
		return nil
	}

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

const FICLONE = 0x40049409

func pathStats(path string) (int64, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, err
	}
	mode := info.Mode()
	if mode.IsRegular() {
		return 1, info.Size(), nil
	}
	if mode.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return 0, 0, err
		}
		files := int64(0)
		bytes := int64(0)
		for _, e := range entries {
			fc, bc, err := pathStats(filepath.Join(path, e.Name()))
			if err != nil {
				return 0, 0, err
			}
			files += fc
			bytes += bc
		}
		return files, bytes, nil
	}
	return 1, 0, nil
}

func humanizeBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	f := float64(n)
	exp := int(math.Log(f) / math.Log(1024))
	if exp > len(units) {
		exp = len(units)
	}
	divisor := math.Pow(1024, float64(exp))
	value := f / divisor
	return fmt.Sprintf("%.1f %s", value, units[exp-1])
}

func printHelp() {
	fmt.Println(`Usage: bak [OPTION]... [FILE]...
       bak --log [FILE]
       bak --diff[=ID] FILE
Copy FILE(s) to desktop trash for backup.

  -r, -R, --recursive         copy directories and their contents recursively
      --one-file-system       skip directories that would cross filesystems when recursive
  -v, --verbose               explain what is being done
      --log                   list backups newest first, optionally for one file
      --diff[=ID]             show a unified diff from the latest backup or the given ID
      --help                  display this help and exit
      --version               output version information and exit`)

	fmt.Printf("\nTrash location: %s\n", trashRootHint())
	fmt.Printf("Config file: %s\n", configHint())
}

func configHint() string {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "<unknown>"
		}
		xdg = filepath.Join(home, ".config")
	}
	return filepath.Join(xdg, "bak", "config")
}

func trashRootHint() string {
	root, err := defaultTrashRoot()
	if err != nil {
		return "<unknown>"
	}
	cfg, err := loadConfig()
	if err == nil && cfg.TrashDir != "" {
		root = expandHomeDir(cfg.TrashDir)
	}
	return root
}
