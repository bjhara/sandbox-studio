package main

import (
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/bjhara/sandbox-studio/internal/tray"
)

// Quit in the tray, and signing out of Windows, must end the server and take
// the icon away.
func TestTrayEndsTheApp(t *testing.T) {
	for name, choose := range map[string]func(tray.Menu){
		"quit":     func(m tray.Menu) { m.Quit() },
		"sign out": func(m tray.Menu) { m.End() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir()) // never the real sbx and gh
			menus, stopped := make(chan tray.Menu, 1), false
			startTray = func(m tray.Menu) func() {
				menus <- m
				return func() { stopped = true }
			}
			defer func() { startTray = tray.Start }()

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := ln.Addr().(*net.TCPAddr).Port
			_ = ln.Close()

			ended := make(chan error, 1)
			go func() { ended <- serve(port, t.TempDir(), false) }()
			var menu tray.Menu
			select {
			case menu = <-menus:
			case err := <-ended:
				t.Fatal("the app did not start:", err)
			}
			res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()

			choose(menu)
			select {
			case err := <-ended:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the app is still running")
			}
			if !stopped {
				t.Error("the icon was left behind")
			}
		})
	}
}

func TestQuitAsksDuringALaunch(t *testing.T) {
	for _, c := range []struct{ busy, yes, asks, ends bool }{
		{busy: false, asks: false, ends: true},
		{busy: true, yes: false, asks: true, ends: false},
		{busy: true, yes: true, asks: true, ends: true},
	} {
		asked, ended := false, false
		quitter(func() bool { return c.busy }, func(string) bool { asked = true; return c.yes }, func() { ended = true })()
		if asked != c.asks || ended != c.ends {
			t.Errorf("%+v: asked %v, ended %v", c, asked, ended)
		}
	}
}
