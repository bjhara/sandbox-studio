package server

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
)

const cookieName = "sandbox_studio"

// Guard keeps other websites and other programs away from the app. The app can
// spend money and act on GitHub, so being on localhost is not enough:
//
//   - The Host header must be a loopback name, which stops DNS rebinding.
//   - Requests that carry an Origin must come from this app, which stops
//     cross-site requests and WebSocket connections.
//   - Every request needs the secret from the start-up link. It is swapped for
//     a cookie that page scripts cannot read.
func Guard(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(w, "Open Sandbox Studio through 127.0.0.1 or localhost.", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || u.Host != r.Host {
				http.Error(w, "Requests from other sites are not allowed.", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")

		if t := r.URL.Query().Get("token"); r.Method == http.MethodGet && same(t, token) {
			http.SetCookie(w, &http.Cookie{
				Name: cookieName, Value: token, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 365 * 24 * 3600,
			})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(cookieName); err != nil || !same(c.Value, token) {
			http.Error(w, "Open Sandbox Studio with the link printed in its window.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func same(a, b string) bool {
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func loopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	return host == "127.0.0.1" || host == "localhost"
}
