package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidateRequestPath(t *testing.T) {
	tests := []struct {
		name string
		path string
		ok   bool
	}{
		{"uuid", "/cdn/zones/3f2a8c10-5b6d-4e7f-8a9b-0c1d2e3f4a5b", true},
		{"numeric id", "/vps/123/power", true},
		{"dotted name", "/a/my.bucket", true},
		{"cidr as path", "/ddos/10.0.0.0/24", true},
		{"escaped slash in segment", "/a/" + "x%2Fy", true},
		{"query", "/a/b?x=1", true},
		{"query with dot segment", "/a/b?x=../..", true},
		{"root", "/", true},
		{"empty", "", false},
		{"relative", "a/b", false},
		{"dot dot", "/cdn/zones/../organization", false},
		{"dot", "/a/./b", false},
		{"trailing dot dot", "/a/..", false},
		{"encoded dot dot", "/cdn/zones/%2e%2e/x", false},
		{"encoded dot dot upper", "/a/%2E./x", false},
		{"mixed dot dot", "/a/.%2e/x", false},
		{"encoded dot", "/a/%2e/x", false},
		{"dot dot before query", "/a/../b?x=1", false},
		{"bad escape", "/a/%zz", false},
		{"fragment", "/a/b#c", false},
		{"encoded fragment", "/a/b%23c", false},
		{"backslash", "/a\\b", false},
		{"encoded backslash", "/a/b%5cc", false},
		{"encoded backslash upper", "/a/b%5Cc", false},
		{"space", "/a/b c", false},
		{"encoded space", "/a/b%20c", true},
		{"newline", "/a/b\n", false},
		{"tab", "/a/\tb", false},
		{"nul", "/a/b\x00", false},
		{"encoded nul", "/a/b%00", false},
		{"encoded control", "/a/b%1f", false},
		{"del", "/a/b\x7f", false},
		{"encoded del", "/a/b%7f", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateRequestPath(tt.path)
			if tt.ok && err != nil {
				t.Fatalf("validateRequestPath(%q) = %v, want nil", tt.path, err)
			}
			if !tt.ok && err == nil {
				t.Fatalf("validateRequestPath(%q) = nil, want error", tt.path)
			}
		})
	}
}

func TestRejectedPathSendsNoRequest(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "token")

	if _, err := c.Get("/cdn/zones/../organization"); err == nil || !strings.Contains(err.Error(), "/cdn/zones/../organization") {
		t.Fatalf("want a path error naming the path, got %v", err)
	}
	if _, err := c.PostFile("/a/%2e%2e/x", "f", "n", []byte("x")); err == nil {
		t.Fatal("PostFile: want an error")
	}
	if n := atomic.LoadInt32(&hits); n != 0 {
		t.Fatalf("server received %d requests, want 0", n)
	}

	if _, err := c.Get("/cdn/zones/3f2a8c10-5b6d-4e7f-8a9b-0c1d2e3f4a5b"); err != nil {
		t.Fatalf("valid path: %v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Fatalf("server received %d requests, want 1", n)
	}
}
