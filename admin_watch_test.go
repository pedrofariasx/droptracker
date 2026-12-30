package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrackingNotifications(t *testing.T) {
	const origin = "https://panel.example"
	status := "em_transito"
	lookup := func(_ context.Context, code string) (json.RawMessage, error) {
		return json.Marshal(trackingSummary{Code: code, Status: status})
	}
	a, err := openAdmin(filepath.Join(t.TempDir(), "notify.sqlite"), origin, "admin@example.com", "local-test-password", lookup)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.watchInterval = time.Hour
	h := a.api()
	var cookie *http.Cookie
	call := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/admin/api/"+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: status %d, expected %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	call("GET", "customers/1/tracking", "", 401)
	cookie = call("POST", "login", `{"email":"admin@example.com","password":"local-test-password"}`, 200).Result().Cookies()[0]
	call("POST", "customers", `{"name":"Cliente","email":"customer@example.com"}`, 201)
	call("POST", "customers/1/tracking", `{"code":"notify-01"}`, 201)
	call("POST", "customers/1/tracking", `{"code":"NOTIFY-01"}`, 409)
	check := func(at time.Time, want string) {
		t.Helper()
		status = want
		if _, err := a.checkWatch(context.Background(), at); err != nil {
			t.Fatal(err)
		}
	}
	count := func(want int) {
		t.Helper()
		var got int
		if err := a.db.QueryRow("SELECT count(*) FROM mail_outbox").Scan(&got); err != nil || got != want {
			t.Fatalf("outbox: %d, want %d, err: %v", got, want, err)
		}
	}
	now := time.Now()
	check(now, "em_transito")
	count(0)
	check(now.Add(time.Hour), "saiu_para_entrega")
	count(1)
	check(now.Add(2*time.Hour), "saiu_para_entrega")
	count(1)
	tries := 0
	send := func(_ context.Context, to, code, status, storeName, trackingURL string) error {
		tries++
		if to != "customer@example.com" || code != "NOTIFY-01" || status != "saiu_para_entrega" {
			t.Fatal("incorrect SMTP recipient or payload")
		}
		if storeName != "" || !strings.HasPrefix(trackingURL, origin+"/t/") {
			t.Fatalf("unexpected storeName %q or trackingURL %q", storeName, trackingURL)
		}
		if tries == 1 {
			return errors.New("SMTP simulated failure")
		}
		return nil
	}
	for _, at := range []time.Time{now.Add(2 * time.Hour), now.Add(2*time.Hour + time.Minute)} {
		if err := a.deliverMail(context.Background(), at, send); err != nil {
			t.Fatal(err)
		}
	}
	if got := call("GET", "customers/1/tracking", "", 200).Body.String(); !strings.Contains(got, `"state":"sent"`) || !strings.Contains(got, `"attempts":2`) {
		t.Fatal(got)
	}
	check(now.Add(3*time.Hour), "entregue")
	count(2)
	check(now.Add(4*time.Hour), "ocorrencia")
	count(2)
	call("PATCH", "customers/1", `{"active":false}`, 204)
	call("DELETE", "customers/1/tracking/NOTIFY-01", "", 204)
	if got := call("GET", "customers/1/tracking", "", 200).Body.String(); !strings.Contains(got, `"state":"cancelled"`) || !strings.Contains(got, `"watches":[]`) {
		t.Fatal(got)
	}
}

func TestNotificationConfiguration(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_PORT", "")
	t.Setenv("SMTP_TLS", "implicit")
	t.Setenv("SMTP_FROM", "notify@example.com")
	t.Setenv("SMTP_USERNAME", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("TRACKING_WATCH_INTERVAL", "5m")
	m, interval, err := loadNotificationConfig()
	if err != nil || m.port != "465" || interval != 5*time.Minute {
		t.Fatalf("configuration failed: %v", err)
	}
	t.Setenv("SMTP_TLS", "plain")
	if _, _, err := loadNotificationConfig(); err == nil {
		t.Fatal("plaintext SMTP should not be accepted")
	}
}
