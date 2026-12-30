package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestFirstRunSetup(t *testing.T) {
	const origin = "https://setup.example"
	var startup bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&startup)
	a, err := openAdmin(filepath.Join(t.TempDir(), "admin.sqlite"), origin, "", "", nil)
	log.SetOutput(previous)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	match := regexp.MustCompile(`uso único\): ([\w-]{32})`).FindStringSubmatch(startup.String())
	if len(match) != 2 {
		t.Fatal("missing setup code")
	}
	code := match[1]
	h := a.api()
	call := func(method, path, requestOrigin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/admin/api/"+path, strings.NewReader(body))
		r.Header.Set("Origin", requestOrigin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "setup", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"required":true`) || strings.Contains(w.Body.String(), code) {
		t.Fatal("expected public setup state without secret")
	}
	body := func(code string) string {
		data, _ := json.Marshal(map[string]string{"name": "First admin", "email": "first@example.com", "password": "first-test-password", "code": code})
		return string(data)
	}
	if w := call("POST", "setup", "https://other.example", body(code)); w.Code != 403 {
		t.Fatalf("cross-origin setup: %d", w.Code)
	}
	if w := call("POST", "setup", origin, body("incorrect")); w.Code != 403 {
		t.Fatalf("invalid code: %d", w.Code)
	}
	expiry := a.setupExpires
	a.setupExpires = time.Now().Add(-time.Second)
	if w := call("POST", "setup", origin, body(code)); w.Code != 410 {
		t.Fatalf("expired code: %d", w.Code)
	}
	a.setupExpires = expiry
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { results <- call("POST", "setup", origin, body(code)).Code }()
	}
	x, y := <-results, <-results
	if (x != 201 || y != 409) && (y != 201 || x != 409) {
		t.Fatalf("concurrent setup: %d %d", x, y)
	}
	if w := call("GET", "setup", "", ""); !strings.Contains(w.Body.String(), `"required":false`) {
		t.Fatal("setup still available")
	}
	if w := call("POST", "login", origin, `{"email":"first@example.com","password":"first-test-password"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"owner"`) {
		t.Fatalf("first owner could not log in: %d", w.Code)
	}
	var count int
	if err := a.db.QueryRow("SELECT count(*) FROM audit WHERE action='admin_setup'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("setup audit count: %d, %v", count, err)
	}
}

func TestAdminWorkflow(t *testing.T) {
	const origin = "https://panel.example"
	db := filepath.Join(t.TempDir(), "admin.sqlite")
	lookup := func(_ context.Context, code string) (json.RawMessage, error) {
		if code == "LIMIT-01" {
			return nil, errLimited
		}
		return json.Marshal(trackingSummary{Code: code, Status: "entregue", Events: []event{{Description: "Entregue"}}, Total: 1})
	}
	a, err := openAdmin(db, origin, "admin@example.com", "local-test-password", lookup)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.close() })
	h := a.api()
	call := func(method, path, body string, c *http.Cookie, requestOrigin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/admin/api/"+path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	ownerBody := `{"email":"admin@example.com","password":"local-test-password"}`
	viewerBody := `{"email":"read@example.com","password":"viewer-test-password"}`
	call("GET", "overview", "", nil, "", 401)
	call("POST", "login", ownerBody, nil, "https://another.example", 403)
	owner := call("POST", "login", ownerBody, nil, origin, 200).Result().Cookies()[0]
	if !owner.Secure || !owner.HttpOnly || owner.SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie flags")
	}
	call("PATCH", "settings", `{}`, owner, origin, 400)
	call("PATCH", "settings", `{"refresh":30}`, owner, origin, 204)
	call("POST", "administrators", `{"name":"Reader","email":"read@example.com","role":"viewer","password":"viewer-test-password"}`, owner, origin, 201)
	viewer := call("POST", "login", viewerBody, nil, origin, 200).Result().Cookies()[0]
	call("GET", "overview", "", viewer, "", 200)
	call("GET", "customers", "", viewer, "", 403)
	call("POST", "tracking/TRACK-01/refresh", "", viewer, origin, 403)
	call("PATCH", "settings", `{"refresh":300}`, viewer, origin, 403)
	call("PATCH", "administrators/1", `{"role":"viewer","active":false}`, owner, origin, 409)
	call("PATCH", "administrators/2", `{"role":"operator","active":true}`, owner, origin, 204)
	call("GET", "session", "", viewer, "", 401)
	operator := call("POST", "login", viewerBody, nil, origin, 200).Result().Cookies()[0]
	call("GET", "administrators", "", operator, "", 403)
	call("POST", "customers", `{"name":"Example","email":"client@example.com","store":"Example Shop"}`, operator, origin, 201)
	call("PATCH", "customers/1", `{"active":false}`, operator, origin, 204)
	if got := call("GET", "customers/1", "", operator, "", 200).Body.String(); !strings.Contains(got, `"active":false`) || !strings.Contains(got, "customer_deactivate") {
		t.Fatal(got)
	}
	call("POST", "tracking/TRACK-01/refresh", "", operator, origin, 200)
	call("POST", "tracking/LIMIT-01/refresh", "", operator, origin, 429)
	call("GET", "tracking/TRACK-01", "", operator, "", 200)
	if got := call("GET", "tracking?q=track&status=entregue", "", operator, "", 200).Body.String(); !strings.Contains(got, `"total":1`) {
		t.Fatal(got)
	}
	if got := call("GET", "overview?days=1", "", operator, "", 200).Body.String(); !strings.Contains(got, `"rateLimits":1`) || !strings.Contains(got, `"requests":2`) {
		t.Fatal(got)
	}
	if got := call("GET", "logs?type=error&status=429", "", operator, "", 200).Body.String(); strings.Contains(got, "password") || strings.Contains(got, operator.Value) || !strings.Contains(got, `"status":429`) {
		t.Fatal(got)
	}
	call("POST", "logout", "", operator, origin, 204)
	call("GET", "session", "", operator, "", 401)
	// A second connection must see persisted state without bootstrap credentials.
	other, err := openAdmin(db, origin, "", "", lookup)
	if err != nil {
		t.Fatal(err)
	}
	defer other.close()
	h = other.api()
	call("GET", "tracking/TRACK-01", "", owner, "", 200)
}

func TestLoopbackOriginAliases(t *testing.T) {
	a := &adminServer{origin: "http://127.0.0.1:8090"}
	for _, tc := range []struct {
		origin string
		allow  bool
	}{
		{"http://127.0.0.1:8090", true},
		{"http://localhost:8090", true},
		{"http://[::1]:8090", true},
		{"http://127.0.0.1:8080", false},
		{"https://localhost:8090", false},
		{"http://example.com:8090", false},
		{"http://127.0.0.1.evil.example:8090", false},
	} {
		if got := a.allowsOrigin(tc.origin); got != tc.allow {
			t.Errorf("allowsOrigin(%q) = %t, want %t", tc.origin, got, tc.allow)
		}
	}
	a.origin = "https://panel.example.com"
	if a.allowsOrigin("https://localhost:8090") || a.allowsOrigin("https://other.example.com") {
		t.Fatal("production origins must stay exact")
	}
}

func TestTrackingTelemetryPreservesPublicResponse(t *testing.T) {
	result := json.RawMessage(`{"codigo":"TRACK-01","status":"entregue","eventos":[]}`)
	var items []observation
	h := trackingRoutes(func(context.Context, string) (json.RawMessage, error) { return result, nil }, portuguese, func(v observation) { items = append(items, v) })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/rastreio/track-01", nil))
	if w.Code != 200 || w.Body.String() != string(result) || len(items) != 1 || items[0].source != "public" || string(items[0].summary) != string(result) {
		t.Fatalf("unexpected public response or telemetry: %d %s %+v", w.Code, w.Body, items)
	}
}
