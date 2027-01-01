package sbx

import "testing"

func TestRulesCoverHosts(t *testing.T) {
	for _, c := range []struct {
		rule, host string
		want       bool
	}{
		{"example.com", "example.com:443", true},
		{"Example.com", "example.COM:80", true},
		{"example.com:443", "example.com:443", true},
		{"example.com:443", "example.com", true},
		{"example.com:443", "example.com:80", false},
		{"example.com", "www.example.com:443", false},
		{"*.example.com", "www.example.com:443", true},
		{"*.example.com:443", "www.example.com:8443", false},
		{"*.example.com", "a.b.example.com:443", false},
		{"*.example.com", "example.com:443", false},
		{"*.example.com", "www.example.com.evil.org:443", false},
		{"*.example.com", "wwwXexample.com:443", false},
		{"api-*.example.com", "api-1.example.com:443", true},
		{"**.example.com", "a.b.example.com:443", true},
		{"**.example.com", "www.example.com:443", true},
		{"**.example.com", "example.com:443", true},
		{"**.example.com", "wwwexample.com:443", false},
		{"**.example.com:443", "example.com:443", true},
		{"**.example.com:443", "example.com:80", false},
		{"api**.example.com", "apiexample.com:443", false},
		{"**", "anything.org:22", true},
		{"10.0.0.0/8", "10.1.2.3:443", true},
		{"10.0.0.0/8:443", "10.1.2.3:80", false},
		{"10.0.0.0/8", "11.1.2.3:443", false},
		{"10.0.0.0/8", "example.com:443", false},
	} {
		if got := covers(c.rule, c.host); got != c.want {
			t.Errorf("%s covers %s: %v", c.rule, c.host, got)
		}
	}
}
