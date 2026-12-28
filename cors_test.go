package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORS(t *testing.T) {
	const origin = "http://localhost:3000"
	for _, tc := range []struct {
		name, requestOrigin, method, preflight, headers string
		status                                          int
		allow                                           bool
	}{
		{"allowed GET", origin, "GET", "", "", 200, true},
		{"other origin", "https://other.example", "GET", "", "", 200, false},
		{"same origin or curl", "", "GET", "", "", 200, false},
		{"preflight", origin, "OPTIONS", "GET", "content-type", 204, true},
		{"preflight denied origin", "https://other.example", "OPTIONS", "GET", "", 403, false},
		{"preflight denied method", origin, "OPTIONS", "POST", "", 403, false},
		{"preflight denied header", origin, "OPTIONS", "GET", "Authorization", 403, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Error("preflight reached the API handler")
				}
				w.WriteHeader(http.StatusOK)
			})
			h, err := withCORS(next, "https://app.example.com, "+origin)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(tc.method, "/rastreio/EXEMPLO-001", nil)
			r.Header.Set("Origin", tc.requestOrigin)
			r.Header.Set("Access-Control-Request-Method", tc.preflight)
			r.Header.Set("Access-Control-Request-Headers", tc.headers)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			want := ""
			if tc.allow {
				want = tc.requestOrigin
			}
			if w.Code != tc.status || w.Header().Get("Access-Control-Allow-Origin") != want || w.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Fatalf("status=%d headers=%v", w.Code, w.Header())
			}
			if tc.status == 204 && w.Header().Get("Access-Control-Allow-Methods") != "GET" {
				t.Fatalf("missing preflight method: %v", w.Header())
			}
		})
	}
}

func TestCORSConfiguration(t *testing.T) {
	next := http.NotFoundHandler()
	for _, value := range []string{"*", "null", "https://*.example.com", "https://app.example.com/", "https://app.example.com/path"} {
		if _, err := withCORS(next, value); err == nil {
			t.Errorf("accepted invalid origin %q", value)
		}
	}
	h, err := withCORS(next, "")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 || w.Header().Get("Vary") != "" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disabled CORS changed the response: %d, %v", w.Code, w.Header())
	}
}
