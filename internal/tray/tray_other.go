//go:build !windows

package tray

import (
	"fmt"
	"os"
)

// Start does nothing on this system.
func Start(Menu) (stop func()) { return func() {} }

// Ask is only used from the menu, which this system does not have.
func Ask(string) bool { return true }

// Print shows text the user asked for on the command line.
func Print(text string) { fmt.Print(text) }

// Fail shows why the app could not run.
func Fail(text string) { fmt.Fprintln(os.Stderr, "sandbox-studio:", text) }
