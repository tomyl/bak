# bak

`bak` copies files and directories to your desktop trash for backup, leaving the originals in place.

## Features

- Copies items to XDG trash (`$XDG_DATA_HOME/Trash` or `~/.local/share/Trash`).
- Custom trash location via config file.
- Uses reflink (copy-on-write) when the filesystem supports it, falling back to a regular copy.
- Supports recursive directory backup.
- Prints a final summary with file count and total bytes copied.

## Build

```bash
go install
```

## Usage

```bash
bak [OPTION]... [FILE]...
```

### Common examples

```bash
# Copy a file to trash
bak file.txt

# Copy a directory recursively
bak -r mydir

# Verbose output
bak -v file.txt

# List backups across the configured trash, newest first
bak --log

# List backups for a file, newest first
bak --log file.txt

# Compare a file with its latest backup
bak --diff file.txt

# Compare with the older backup whose ID is file.txt
bak --diff=file.txt file.txt
```

## Options

- `-r`, `-R`, `--recursive`: copy directories and their contents recursively
- `--one-file-system`: skip directories that cross filesystems when recursive
- `-v`, `--verbose`: explain what is being done
- `--log [FILE]` lists backups newest first with each ID, backup time, stored modification time, and size in bytes. Times use local `YYYY-MM-DD HH:MM:SS` format. With no file, it shows the original path for each entry in the configured trash and lists each directory backup as one entry. With a file, it includes copies of that file inside directory backups. It also works after the original file is gone.
- `--diff[=ID] FILE` uses `diff -u` to compare a stored copy with the current file. Omit `ID` to compare against the latest backup, or use an ID from `--log`. Both copies must be regular files. Exit status is `0` for identical files, `1` for differences, and `2` for errors.
- `--help`: show help
- `--version`: show version

## Configuration

Config file location: `$XDG_CONFIG_HOME/bak/config` (`~/.config/bak/config` by default).

The file is optional JSON. Currently supported keys:

```json
{
  "trash_dir": "/path/to/custom/trash"
}
```

- `trash_dir` — override the trash root directory. If unset or missing, defaults to the XDG trash (`$XDG_DATA_HOME/Trash`).

## Notes

- The final summary reports file count and size in human-readable units.
- Trash follows the FreeDesktop.org Trash specification.
