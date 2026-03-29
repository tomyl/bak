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
```

## Options

- `-r`, `-R`, `--recursive`: copy directories and their contents recursively
- `--one-file-system`: skip directories that cross filesystems when recursive
- `-v`, `--verbose`: explain what is being done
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
