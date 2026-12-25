// Package tray shows the app in the system tray on Windows, where it runs
// without a terminal, and gives messages a place to go there. On other systems
// there is no icon and messages go to the terminal.
package tray

// Menu is what the icon in the system tray can do. The functions may be called
// from any goroutine.
type Menu struct {
	Open    func()
	OpenLog func()
	Quit    func()
	// End is called when the icon goes away, also because the user signs out
	// of the computer. It must return quickly.
	End func()
}
