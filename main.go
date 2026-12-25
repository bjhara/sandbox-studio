// Sandbox Studio launches Docker cloud sandboxes for Claude Code from a local
// web page.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/gh"
	"github.com/bjhara/sandbox-studio/internal/launch"
	"github.com/bjhara/sandbox-studio/internal/logs"
	"github.com/bjhara/sandbox-studio/internal/run"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/script"
	"github.com/bjhara/sandbox-studio/internal/server"
	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/store"
	"github.com/bjhara/sandbox-studio/internal/term"
	"github.com/bjhara/sandbox-studio/internal/tray"
	"github.com/bjhara/sandbox-studio/internal/watch"
	"github.com/bjhara/sandbox-studio/web"
)

var version = "dev"

// startTray is replaced in tests.
var startTray = tray.Start

func main() {
	// On Windows there is no terminal to write to, so problems are collected.
	var problems bytes.Buffer
	flag.CommandLine.Init("sandbox-studio", flag.ContinueOnError)
	flag.CommandLine.SetOutput(&problems)
	port := flag.Int("port", 7391, "port to listen on")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser")
	showVersion := flag.Bool("version", false, "print the version and exit")
	dir := flag.String("data", "", "folder for settings and templates (default: your configuration folder)")
	if err := flag.CommandLine.Parse(os.Args[1:]); errors.Is(err, flag.ErrHelp) {
		tray.Print(problems.String())
		return
	} else if err != nil {
		tray.Fail(problems.String())
		os.Exit(2)
	}
	if *showVersion {
		tray.Print("sandbox-studio " + version + "\n")
		return
	}
	if *dir == "" {
		d, err := store.DefaultDir()
		if err != nil {
			tray.Fail(err.Error())
			os.Exit(1)
		}
		*dir = d
	}
	if err := serve(*port, *dir, !*noBrowser); err != nil {
		tray.Fail(err.Error())
		os.Exit(1)
	}
}

func serve(port int, dir string, open bool) error {
	data, err := store.Open(dir)
	if err != nil {
		return err
	}
	token, err := data.Token()
	if err != nil {
		return err
	}
	link := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, token)

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		if alreadyRunning(port, token) {
			fmt.Println("Sandbox Studio is already running:", link)
			if open {
				openBrowser(link)
			}
			return nil
		}
		return fmt.Errorf("port %d is taken by another program; choose one with --port: %w", port, err)
	}

	log, logFile, err := logs.Open(dir)
	if err != nil {
		return fmt.Errorf("could not open the log file: %w", err)
	}
	defer func() { _ = logFile.Close() }()
	slog.SetDefault(log) // for libraries that write to the standard log
	log.Info("started", "version", version, "system", runtime.GOOS+"/"+runtime.GOARCH, "port", port)
	defer log.Info("stopped")
	programs := logs.Runner{Next: run.OS{}, Log: log}
	go logVersions(programs, log)

	cloud := &sbx.Client{Run: programs}
	github := &gh.Client{Run: programs}
	engine := &launch.Engine{Sbx: cloud, GH: github, Store: data, Run: programs, Log: log}
	if err := engine.Load(); err != nil {
		log.Error("could not read the earlier launches", "error", err)
	}
	engine.Prompt = func(ctx context.Context, id, detachKeys, prompt string) error {
		name, args := cloud.Command("run", "--detach-keys", detachKeys, id, "--", prompt)
		started := func(ctx context.Context) bool {
			_, err := cloud.Script(ctx, id, script.PromptStarted, nil)
			return err == nil
		}
		return term.Until(ctx, started, spec.DetachBytes(detachKeys), name, args...)
	}
	app := &server.Server{Sbx: cloud, GH: github, Store: data, Engine: engine, Files: web.Files(), Version: version, Log: log,
		Watch: &watch.Watcher{Sbx: cloud, Store: data, Log: log, Launching: engine.Launching}}

	srv := &http.Server{Handler: server.Guard(token, app.Handler()), ReadHeaderTimeout: 10 * time.Second,
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelError)}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Only the browser tests set this, to save time.
	app.Watch.Every, _ = time.ParseDuration(os.Getenv("STUDIO_WATCH_EVERY"))
	go app.Watch.Run(ctx)
	go func() {
		<-ctx.Done()
		engine.Close()
		if engine.Busy() {
			fmt.Println("A launch was still running. Start Sandbox Studio again to continue it.")
		}
		_ = srv.Close()
	}()

	end := func() {
		engine.Close() // before the programs it runs are ended
		stop()
	}
	defer startTray(tray.Menu{
		Open:    func() { openBrowser(link) },
		OpenLog: func() { openBrowser(logs.Path(dir)) },
		Quit:    quitter(engine.Busy, tray.Ask, end),
		End:     end,
	})()

	fmt.Printf("Sandbox Studio is running. Keep this window open.\n\n  %s\n\nPress Ctrl+C to quit.\n", link)
	if open {
		openBrowser(link)
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// quitter ends the app, but asks first if a launch is running.
func quitter(busy func() bool, ask func(string) bool, end func()) func() {
	return func() {
		if busy() && !ask("A launch is still running. You can continue it the next time you start Sandbox Studio.\n\nQuit anyway?") {
			return
		}
		end()
	}
}

// logVersions notes which programs the app found on this computer.
func logVersions(r run.Runner, log *slog.Logger) {
	for name, arg := range map[string]string{"sbx": "version", "gh": "--version", "git": "--version"} {
		path, err := exec.LookPath(name)
		if err != nil {
			log.Warn("program not found", "program", name)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		res, _ := r.Run(ctx, run.Cmd{Name: name, Args: []string{arg}})
		cancel()
		first, _, _ := strings.Cut(strings.TrimSpace(res.Stdout), "\n")
		log.Info("program found", "program", name, "path", path, "version", first)
	}
}

// alreadyRunning reports whether the program on the port is this app with the
// same data folder.
func alreadyRunning(port int, token string) bool {
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, token))
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode == http.StatusSeeOther && len(res.Cookies()) == 1 && res.Cookies()[0].Value == token
}

// openBrowser opens a web address, or a file in the program for its type.
func openBrowser(link string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	case "darwin":
		_ = exec.Command("open", link).Start()
	default:
		_ = exec.Command("xdg-open", link).Start()
	}
}
