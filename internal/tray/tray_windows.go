package tray

import (
	_ "embed"
	"fmt"
	"os"
	"runtime"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

const title = "Sandbox Studio"

//go:embed icon.ico
var icon []byte

// Start shows the icon. Call stop before the app exits, or the icon stays
// until the mouse passes over it.
func Start(m Menu) (stop func()) {
	ready := make(chan struct{})
	go func() {
		// Windows sends the events of a window to the thread that made it.
		runtime.LockOSThread()
		systray.Run(func() {
			systray.SetIcon(icon)
			systray.SetTooltip(title)
			// This runs in the event loop, which must not wait.
			systray.SetOnTapped(func() { go m.Open() })
			open := systray.AddMenuItem("Open", "")
			openLog := systray.AddMenuItem("Open log", "")
			systray.AddSeparator()
			quit := systray.AddMenuItem("Quit", "")
			go func() {
				for {
					select {
					case <-open.ClickedCh:
						m.Open()
					case <-openLog.ClickedCh:
						m.OpenLog()
					case <-quit.ClickedCh:
						m.Quit()
					}
				}
			}()
			close(ready)
		}, m.End)
	}()
	return func() {
		select {
		case <-ready:
			systray.Quit()
		case <-time.After(2 * time.Second): // there never was an icon
		}
	}
}

// Ask shows a question with the buttons Yes and No.
func Ask(question string) bool {
	const yes = 6 // IDYES
	return box(question, windows.MB_YESNO|windows.MB_ICONQUESTION) == yes
}

// Print shows text the user asked for on the command line. A program without a
// console has to borrow the one of the terminal it was started from.
func Print(text string) {
	if usable(windows.STD_OUTPUT_HANDLE) {
		fmt.Print(text)
		return
	}
	const parent = ^uintptr(0) // ATTACH_PARENT_PROCESS
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if ok, _, _ := attach.Call(parent); ok != 0 {
		if out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			defer func() { _ = out.Close() }()
			// The terminal has already written its next prompt.
			_, _ = fmt.Fprint(out, "\n"+text)
			return
		}
	}
	box(text, windows.MB_OK|windows.MB_ICONINFORMATION)
}

// Fail shows why the app could not run.
func Fail(text string) {
	if usable(windows.STD_ERROR_HANDLE) {
		fmt.Fprintln(os.Stderr, "sandbox-studio:", text)
		return
	}
	box(text, windows.MB_OK|windows.MB_ICONERROR)
}

// usable reports whether output goes to a console, a file or a pipe.
func usable(std uint32) bool {
	h, err := windows.GetStdHandle(std)
	if err != nil || h == 0 {
		return false
	}
	kind, err := windows.GetFileType(h)
	return err == nil && kind != windows.FILE_TYPE_UNKNOWN
}

func box(text string, style uint32) int32 {
	t, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return 0
	}
	caption, _ := windows.UTF16PtrFromString(title)
	answer, _ := windows.MessageBox(0, t, caption, style|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
	return answer
}
