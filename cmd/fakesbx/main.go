// Command fakesbx stands in for both sbx and gh. Copy or link it under those
// names, put them first on PATH, and point FAKE_STATE at a state file. Then the
// whole app can be tried without an account.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/fake"
)

func main() {
	w := fake.New()
	w.Path = os.Getenv("FAKE_STATE")
	if d, err := time.ParseDuration(os.Getenv("FAKE_DELAY")); err == nil {
		w.Delay = d
	}
	if len(os.Args) == 2 && os.Args[1] == "init" {
		if err := w.Save(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	args := os.Args[1:]
	if slices.Contains(args, "-it") || slices.Contains(args, "attach") || slices.Contains(args, "--oauth") || slices.Contains(args, "login") || slices.Contains(args, "refresh") {
		interactive(strings.Join(args, " "))
		return
	}
	os.Exit(w.Main(append([]string{name}, args...), os.Stdin, os.Stdout, os.Stderr))
}

// interactive is a tiny program for trying out terminals.
func interactive(command string) {
	fmt.Printf("\x1b[1mPretend terminal\x1b[0m for: %s\r\n> ", command)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		if in.Text() == "exit" {
			fmt.Print("bye\r\n")
			os.Exit(3)
		}
		fmt.Printf("you said: %s\r\n> ", in.Text())
	}
}
