// Sandbox Studio launches Docker cloud sandboxes for Claude Code from a local
// web page.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"time"

	"github.com/bjhara/sandbox-studio/internal/server"
	"github.com/bjhara/sandbox-studio/web"
)

var version = "dev"

func main() {
	port := flag.Int("port", 7391, "port to listen on")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("sandbox-studio", version)
		return
	}
	if err := serve(*port, !*noBrowser); err != nil {
		fmt.Fprintln(os.Stderr, "sandbox-studio:", err)
		os.Exit(1)
	}
}

func serve(port int, open bool) error {
	token := "dev"
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	link := fmt.Sprintf("http://%s/?token=%s", ln.Addr(), token)
	srv := &http.Server{
		Handler:           server.Guard(token, http.FileServerFS(web.Files())),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	fmt.Println("Sandbox Studio is running:", link)
	if open {
		openBrowser(link)
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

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
