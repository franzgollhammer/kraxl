// Kraxl is a keyboard-driven tree file explorer for the terminal.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/gdamore/tcell/v3"
)

// version is set by the release build.
var version = ""

const usage = `Usage: kraxl [options] [folder or file]

Keyboard-driven tree file explorer. Press ? inside for all keys.

Options:
  --no-icons   Do not use Nerd Font icons.
  --version    Print the version.
  --help       Print this help.

q quits. Q quits and prints the folder under the cursor, so that a shell
function can change into it:

  k() { local dir; dir=$(command kraxl "$@") || return; [ -z "$dir" ] || cd "$dir"; }
`

func main() {
	flags := flag.NewFlagSet("kraxl", flag.ContinueOnError)
	flags.Usage = func() {}
	flags.SetOutput(os.Stderr)
	noIcons := flags.Bool("no-icons", false, "")
	showVersion := flags.Bool("version", false, "")
	switch err := flags.Parse(os.Args[1:]); {
	case err == flag.ErrHelp:
		fmt.Print(usage)
		return
	case err != nil || flags.NArg() > 1:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("kraxl", versionText())
		return
	}
	chosen, err := explore(flags.Arg(0), !*noIcons)
	if err != nil {
		fmt.Fprintln(os.Stderr, "kraxl:", err)
		os.Exit(1)
	}
	if chosen != "" {
		fmt.Println(chosen)
	}
}

func versionText() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}

// explore runs the program for start and returns the folder chosen with Q.
func explore(start string, icons bool) (string, error) {
	root, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	focus := ""
	if !info.IsDir() {
		root, focus = filepath.Dir(root), root
	}

	screen, err := tcell.NewScreen()
	if err != nil {
		return "", err
	}
	if err := screen.Init(); err != nil {
		return "", err
	}
	defer screen.Fini()
	screen.EnablePaste()
	a := newApp(screen, root, focus, icons)
	a.run()
	return a.chosen, nil
}
