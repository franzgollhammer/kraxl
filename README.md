# kraxl

A keyboard-driven tree file explorer for the terminal, in the spirit of
[nvim-tree](https://github.com/nvim-tree/nvim-tree.lua) but without Neovim.
*Kraxeln* is Austrian for climbing.

![kraxl showing a project with icons, Git marks and one file cut](docs/kraxl.png)

- One binary of about 3 MB for macOS and Linux, no configuration file.
- Arrow keys and Vim keys.
- `a/b/c.txt` creates the folders on the way.
- Never replaces a file: a taken name asks for another one.
- `d` moves to the trash, from where files can be restored.
- Shows Git status and picks up changes other programs make.
- Uses the 16 colours of your terminal, so it follows your theme.

## Install

With [Homebrew](https://brew.sh) on macOS or Linux:

```sh
brew install franzgollhammer/tap/kraxl
```

Without it, download the archive for your system from the
[releases](https://github.com/franzgollhammer/kraxl/releases), check it against
`checksums.txt` and put `kraxl` in your `PATH`. Or with Go:

```sh
go install github.com/franzgollhammer/kraxl@latest
```

The icons need a [Nerd Font](https://www.nerdfonts.com) or a terminal that brings
the symbols, such as Ghostty. `kraxl --no-icons` does without them.

### Change the folder of your shell

A program cannot change the folder of the shell that started it. `Q` therefore
prints the folder under the cursor, and this function for zsh or bash goes there:

```sh
k() { local dir; dir=$(command kraxl "$@") || return; [ -z "$dir" ] || cd "$dir"; }
```

## Keys

`kraxl [folder or file]` starts in that folder, by default the current one.

| Move | |
| --- | --- |
| `j` `k` or `↓` `↑` | Down, up |
| `l` or `→` | Open the folder, then step into it |
| `h` or `←` | Close the folder, then go to its parent |
| `Enter` | Open or close a folder, edit a file in `$VISUAL` or `$EDITOR` |
| `gg` `G` | First, last row |
| `Ctrl+d` `Ctrl+u` | Half a page down, up |
| `-` `+` | Make the parent, or the folder under the cursor, the root |
| `E` `W` | Open all folders below the cursor, close all |
| `/` then `n` `N` | Search names in the open folders, next, previous |

| Files | |
| --- | --- |
| `a` | New file. `a/b/c.txt` also creates the folders, `a/b/` creates a folder |
| `r` | Rename. A name with `/` moves the file into that folder |
| `c` `x` `p` | Copy, cut, paste |
| `d` | Move to the trash |
| `D` | Delete permanently |
| `Space` | Mark several for `c`, `x`, `d` and `D` |
| `Esc` | Clear marks, clipboard and search |
| `y` `Y` | Copy the path from the root, or the full path, to the clipboard |
| `o` | Open with the default application |

| View | |
| --- | --- |
| `H` `I` | Hide or show dotfiles, files ignored by Git |
| `R` | Read everything again |
| `?` | Help |
| `q` `Q` | Quit; `Q` prints the folder under the cursor |

New and pasted files go into the folder under the cursor, or next to the file
under the cursor. The first row is the root itself.

On the right, letters show the status Git reports: green is staged, yellow is
not, `?` is untracked, and a dot marks a folder with changes inside.

## Good to know

- Copies keep permissions, times and symbolic links. Extended attributes are not
  copied. Sockets, pipes and devices are left out, and kraxl says so.
- The trash is the one of the Finder on macOS and the
  [freedesktop.org](https://specifications.freedesktop.org/trash-spec/latest/)
  trash in the home directory on Linux.
- Copying the path uses the OSC 52 sequence, so it also works over SSH and in tmux
  with `set -g set-clipboard on`.

## Development

Go 1.26 or later. The terminal handling comes from
[tcell](https://github.com/gdamore/tcell); everything else is the standard library.

```sh
go run . ~/some/folder
go vet ./...
go test -race ./...
```

### Release

A tag such as `v0.1.0` on `main` builds the binaries and publishes the release. It
also contains the formula `kraxl.rb`, which belongs into `Formula/` of
[franzgollhammer/homebrew-tap](https://github.com/franzgollhammer/homebrew-tap):

```sh
gh release download v0.1.0 -R franzgollhammer/kraxl -p kraxl.rb -D Formula --clobber
```
