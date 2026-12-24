package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	const token = "s3cret"
	h := Guard(token, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))

	tests := []struct {
		name, method, target, host, origin, cookie string
		want                                       int
	}{
		{"valid cookie", "GET", "/api/x", "127.0.0.1:7391", "", token, 418},
		{"own origin", "POST", "/api/x", "localhost:7391", "http://localhost:7391", token, 418},
		{"no cookie", "GET", "/api/x", "127.0.0.1:7391", "", "", 401},
		{"wrong cookie", "GET", "/api/x", "127.0.0.1:7391", "", "nope", 401},
		{"rebound host", "GET", "/api/x", "evil.example:7391", "", token, 403},
		{"foreign origin", "POST", "/api/x", "127.0.0.1:7391", "https://evil.example", token, 403},
		{"other local port", "POST", "/api/x", "127.0.0.1:7391", "http://127.0.0.1:3000", token, 403},
		{"null origin", "POST", "/api/x", "127.0.0.1:7391", "null", token, 403},
		{"start link", "GET", "/?token=s3cret", "127.0.0.1:7391", "", "", 303},
		{"bad start link", "GET", "/?token=guess", "127.0.0.1:7391", "", "", 401},
		{"empty start link", "GET", "/?token=", "127.0.0.1:7391", "", "", 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.target, nil)
			r.Host = tt.host
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if tt.cookie != "" {
				r.AddCookie(&http.Cookie{Name: cookieName, Value: tt.cookie})
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("got %d, want %d", w.Code, tt.want)
			}
		})
	}
}
