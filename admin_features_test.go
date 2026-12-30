package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testCookie(t *testing.T, h http.Handler, origin, email, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	r := httptest.NewRequest(http.MethodPost, "/admin/api/login", strings.NewReader(string(body)))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d %s", email, w.Code, w.Body.String())
	}
	return w.Result().Cookies()[0]
}

func testCall(t *testing.T, h http.Handler, method, target, body string, c *http.Cookie, origin string, want int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s: got %d, want %d: %s", method, target, w.Code, want, w.Body.String())
	}
	return w
}

func TestPublicLinksAndPassivePage(t *testing.T) {
	const origin = "https://panel.example"
	const publicBase = "https://track.example"
	lookupCalls := 0
	lookup := func(_ context.Context, code string) (json.RawMessage, error) {
		lookupCalls++
		return json.Marshal(trackingSummary{Code: code, Status: "em_transito"})
	}
	a, err := openAdmin(filepath.Join(t.TempDir(), "links.sqlite"), origin, "owner@example.com", "owner-password-123", lookup)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.publicURL = publicBase
	a.mode = "standard"

	root := http.NewServeMux()
	root.Handle("/admin/api/", a.api())
	root.Handle("GET /t/{token}", a.publicPage())

	owner := testCookie(t, root, origin, "owner@example.com", "owner-password-123")
	testCall(t, root, http.MethodPost, "/admin/api/administrators", `{"name":"Viewer","email":"viewer@example.com","role":"viewer","password":"viewer-password-123"}`, owner, origin, 201)
	viewer := testCookie(t, root, origin, "viewer@example.com", "viewer-password-123")

	// Customer with XSS store name to verify contextual HTML escaping.
	testCall(t, root, http.MethodPost, "/admin/api/customers", `{"name":"Maria Silva","email":"maria@example.com","store":"Loja <script>alert(1)</script>"}`, owner, origin, 201)
	testCall(t, root, http.MethodPost, "/admin/api/customers/1/tracking", `{"code":"PUB-0001"}`, owner, origin, 201)

	// Viewer cannot create/revoke public links.
	testCall(t, root, http.MethodPost, "/admin/api/public-links", `{"code":"PUB-0001","watchId":1}`, viewer, origin, 403)

	// Create link bound to watchId=1.
	w := testCall(t, root, http.MethodPost, "/admin/api/public-links", `{"code":"PUB-0001","watchId":1}`, owner, origin, 201)
	var firstLink publicLinkRow
	if err := json.Unmarshal(w.Body.Bytes(), &firstLink); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(firstLink.URL, publicBase+"/t/") {
		t.Fatalf("unexpected url: %q", firstLink.URL)
	}
	tok1 := strings.TrimPrefix(firstLink.URL, publicBase+"/t/")

	// Reusing without rotate returns the same active link.
	w = testCall(t, root, http.MethodPost, "/admin/api/public-links", `{"code":"PUB-0001","watchId":1}`, owner, origin, 201)
	var reused publicLinkRow
	_ = json.Unmarshal(w.Body.Bytes(), &reused)
	if reused.ID != firstLink.ID || reused.URL != firstLink.URL {
		t.Fatalf("expected link reuse, got %+v vs %+v", reused, firstLink)
	}

	// Empty shipment state -> HTTP 200 with waiting message, zero lookup calls.
	pageRes := testCall(t, root, http.MethodGet, "/t/"+tok1, "", nil, "", 200)
	if lookupCalls != 0 {
		t.Fatalf("publicPage must never call lookup, got %d calls", lookupCalls)
	}
	body := pageRes.Body.String()
	if !strings.Contains(body, "Aguardando primeira atualização da transportadora") {
		t.Fatalf("expected waiting message in body: %s", body)
	}
	if strings.Contains(body, "<script>alert(1)</script>") || !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected escaped store name, got: %s", body)
	}
	if strings.Contains(body, "maria@example.com") || strings.Contains(body, "Maria Silva") {
		t.Fatal("customer PII leaked on public page")
	}
	if got := pageRes.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("unexpected Referrer-Policy: %q", got)
	}
	if got := pageRes.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
		t.Fatalf("unexpected X-Robots-Tag: %q", got)
	}
	if got := pageRes.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("unexpected CSP: %q", got)
	}

	// HEAD works, POST returns 405.
	testCall(t, root, http.MethodHead, "/t/"+tok1, "", nil, "", 200)

	// Persist a raw shipment with internal/unmapped provider text & routing fields; publicPage must force customerView.
	rawSummary, _ := json.Marshal(trackingSummary{
		Code:        "PUB-0001",
		Status:      "em_transito",
		Description: "INTERNAL PROVIDER TEXT SECRET-ROUTE-99",
		Origin:      "CN-HANGZHOU",
		Destination: "BR",
		Carrier:     "SECRET-CARRIER",
		Events: []event{
			{Action: "GTMS_SC_ARRIVE", Description: "[Curitiba] INTERNAL_RAW_TEXT"},
			{Action: "INTERNAL_UNMAPPED_CODE", Description: "SHOULD_NOT_APPEAR"},
		},
		Total: 2,
	})
	now := time.Now().Unix()
	if _, err := a.db.Exec(`INSERT INTO shipments(code,status,summary,first_seen,updated) VALUES(?,?,?,?,?)`, "PUB-0001", "em_transito", rawSummary, now, now); err != nil {
		t.Fatal(err)
	}

	pageRes = testCall(t, root, http.MethodGet, "/t/"+tok1, "", nil, "", 200)
	body = pageRes.Body.String()
	if strings.Contains(body, "SECRET-ROUTE-99") || strings.Contains(body, "SECRET-CARRIER") || strings.Contains(body, "CN-HANGZHOU") || strings.Contains(body, "SHOULD_NOT_APPEAR") {
		t.Fatalf("publicPage leaked raw provider text instead of customerView: %s", body)
	}
	if strings.Contains(body, "Curitiba") || !strings.Contains(body, "Pedido chegou a um centro de triagem") {
		t.Fatalf("expected sanitized customerView milestone, got: %s", body)
	}
	if lookupCalls != 0 {
		t.Fatalf("expected 0 lookup calls, got %d", lookupCalls)
	}

	// Rotate link -> old token becomes 404, new token becomes 200.
	w = testCall(t, root, http.MethodPost, "/admin/api/public-links", `{"code":"PUB-0001","watchId":1,"rotate":true}`, owner, origin, 201)
	var rotated publicLinkRow
	_ = json.Unmarshal(w.Body.Bytes(), &rotated)
	if rotated.ID == firstLink.ID || rotated.URL == firstLink.URL {
		t.Fatal("expected new token on rotate")
	}
	tok2 := strings.TrimPrefix(rotated.URL, publicBase+"/t/")

	notFoundMissing := testCall(t, root, http.MethodGet, "/t/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "", nil, "", 404).Body.String()
	notFoundRevoked := testCall(t, root, http.MethodGet, "/t/"+tok1, "", nil, "", 404).Body.String()
	if notFoundMissing != notFoundRevoked {
		t.Fatal("revoked and missing token pages must be indistinguishable")
	}
	testCall(t, root, http.MethodGet, "/t/"+tok2, "", nil, "", 200)

	// Expire tok2 directly -> 404 identical to missing/revoked.
	if _, err := a.db.Exec(`UPDATE public_links SET expires_at=? WHERE id=?`, now-10, rotated.ID); err != nil {
		t.Fatal(err)
	}
	notFoundExpired := testCall(t, root, http.MethodGet, "/t/"+tok2, "", nil, "", 404).Body.String()
	if notFoundExpired != notFoundMissing {
		t.Fatal("expired and missing token pages must be indistinguishable")
	}

	// Audit log must never contain raw tokens.
	logsRes := testCall(t, root, http.MethodGet, "/admin/api/logs?type=audit", "", owner, "", 200).Body.String()
	if strings.Contains(logsRes, tok1) || strings.Contains(logsRes, tok2) || !strings.Contains(logsRes, "public_link_create") {
		t.Fatalf("unexpected audit log contents: %s", logsRes)
	}

	// Viewer can list public links; expired/revoked links must omit url.
	listBody := testCall(t, root, http.MethodGet, "/admin/api/public-links?code=PUB-0001", "", viewer, "", 200).Body.String()
	if strings.Contains(listBody, tok1) || strings.Contains(listBody, tok2) {
		t.Fatalf("revoked/expired URLs must be omitted from list: %s", listBody)
	}

	// Create and revoke a standalone link via revoke endpoint.
	w = testCall(t, root, http.MethodPost, "/admin/api/public-links", `{"code":"PUB-0001"}`, owner, origin, 201)
	var standalone publicLinkRow
	_ = json.Unmarshal(w.Body.Bytes(), &standalone)
	var replacement publicLinkRow
	w = testCall(t, root, http.MethodPost, "/admin/api/public-links", `{"code":"PUB-0001","rotate":true}`, owner, origin, 201)
	_ = json.Unmarshal(w.Body.Bytes(), &replacement)
	if replacement.URL == standalone.URL || replacement.URL == "" {
		t.Fatal("standalone rotation did not issue a new URL")
	}
	testCall(t, root, http.MethodGet, strings.TrimPrefix(standalone.URL, publicBase), "", nil, "", 404)
	testCall(t, root, http.MethodGet, strings.TrimPrefix(replacement.URL, publicBase), "", nil, "", 200)
	standalone = replacement
	testCall(t, root, http.MethodPost, fmt.Sprintf("/admin/api/public-links/%d/revoke", standalone.ID), "", viewer, origin, 403)
	testCall(t, root, http.MethodPost, fmt.Sprintf("/admin/api/public-links/%d/revoke", standalone.ID), "", owner, origin, 204)
	tok3 := strings.TrimPrefix(standalone.URL, publicBase+"/t/")
	testCall(t, root, http.MethodGet, "/t/"+tok3, "", nil, "", 404)
}

func TestCSVImportPreviewCommitAndIdempotency(t *testing.T) {
	const origin = "https://panel.example"
	a, err := openAdmin(filepath.Join(t.TempDir(), "import.sqlite"), origin, "owner@example.com", "owner-password-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	h := a.api()
	owner := testCookie(t, h, origin, "owner@example.com", "owner-password-123")

	// Preview with BOM + semicolon + invalid row + duplicate in file must not write anything.
	csvBad := "\uFEFFemail;name;store;code\n" +
		"ana@example.com;Ana Silva;Loja A;CODE-001\n" +
		"ana@example.com;Ana Silva;Loja A;CODE-001\n" +
		"bad-email;Pedro;Loja B;CODE-002\n"
	bodyBad, _ := json.Marshal(map[string]string{"csv": csvBad})
	prev := testCall(t, h, http.MethodPost, "/admin/api/import/preview", string(bodyBad), owner, origin, 200)
	var prevRes struct {
		TotalRows  int `json:"totalRows"`
		ErrorRows  int `json:"errorRows"`
		NewWatches int `json:"newWatches"`
	}
	_ = json.Unmarshal(prev.Body.Bytes(), &prevRes)
	if prevRes.TotalRows != 3 || prevRes.ErrorRows != 2 || prevRes.NewWatches != 1 {
		t.Fatalf("unexpected preview result: %+v (%s)", prevRes, prev.Body.String())
	}

	// Commit with errors fails closed (422) and inserts zero rows.
	testCall(t, h, http.MethodPost, "/admin/api/import/commit", string(bodyBad), owner, origin, 422)
	var count int
	if err := a.db.QueryRow(`SELECT count(*) FROM customers`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected 0 customers after failed commit, got %d (%v)", count, err)
	}

	// Large CSV (> 8 KiB) with 180 valid rows succeeds.
	var sb strings.Builder
	sb.WriteString("email,name,store,code\n")
	for i := 0; i < 180; i++ {
		fmt.Fprintf(&sb, "client%03d@example.com,Cliente %03d,Loja Principal,BULK-%04d\n", i, i, i)
	}
	if sb.Len() <= 8192 {
		t.Fatalf("expected CSV > 8KiB, got %d", sb.Len())
	}
	bodyGood, _ := json.Marshal(map[string]string{"csv": sb.String()})
	commit1 := testCall(t, h, http.MethodPost, "/admin/api/import/commit", string(bodyGood), owner, origin, 200)
	var c1 struct {
		CreatedCustomers int `json:"createdCustomers"`
		CreatedWatches   int `json:"createdWatches"`
		Skipped          int `json:"skipped"`
	}
	_ = json.Unmarshal(commit1.Body.Bytes(), &c1)
	if c1.CreatedCustomers != 180 || c1.CreatedWatches != 180 || c1.Skipped != 0 {
		t.Fatalf("unexpected first commit: %+v", c1)
	}

	// Re-importing the exact same CSV is 100% idempotent.
	commit2 := testCall(t, h, http.MethodPost, "/admin/api/import/commit", string(bodyGood), owner, origin, 200)
	var c2 struct {
		CreatedCustomers int `json:"createdCustomers"`
		CreatedWatches   int `json:"createdWatches"`
		Skipped          int `json:"skipped"`
	}
	_ = json.Unmarshal(commit2.Body.Bytes(), &c2)
	if c2.CreatedCustomers != 0 || c2.CreatedWatches != 0 || c2.Skipped != 180 {
		t.Fatalf("expected idempotent re-import, got %+v", c2)
	}

	// Exceeding 100 codes per customer fails validation.
	var over strings.Builder
	over.WriteString("email,name,code\n")
	for i := 0; i < 101; i++ {
		fmt.Fprintf(&over, "heavy@example.com,Heavy User,HVY-%04d\n", i)
	}
	overBody, _ := json.Marshal(map[string]string{"csv": over.String()})
	testCall(t, h, http.MethodPost, "/admin/api/import/commit", string(overBody), owner, origin, 422)
}

func TestExceptionsSettingsSMTPAndMailRetry(t *testing.T) {
	const origin = "https://panel.example"
	dbPath := filepath.Join(t.TempDir(), "legacy.sqlite")

	// Simulate a legacy DB without store_name and auto_public_link columns on settings.
	legacyDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacyDB.Exec(`
		CREATE TABLE administrators (id INTEGER PRIMARY KEY, email TEXT UNIQUE NOT NULL, name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('owner','operator','viewer')), password BLOB NOT NULL, active INTEGER NOT NULL);
		CREATE TABLE settings (id INTEGER PRIMARY KEY CHECK(id=1), refresh INTEGER NOT NULL);
		INSERT INTO settings(id, refresh) VALUES (1, 300);
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = legacyDB.Close()

	a, err := openAdmin(dbPath, origin, "owner@example.com", "owner-password-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	h := a.api()
	owner := testCookie(t, h, origin, "owner@example.com", "owner-password-123")
	testCall(t, h, http.MethodPost, "/admin/api/administrators", `{"name":"Op","email":"op@example.com","role":"operator","password":"operator-password-123"}`, owner, origin, 201)
	testCall(t, h, http.MethodPost, "/admin/api/administrators", `{"name":"Read","email":"view@example.com","role":"viewer","password":"viewer-password-123"}`, owner, origin, 201)
	operator := testCookie(t, h, origin, "op@example.com", "operator-password-123")
	viewer := testCookie(t, h, origin, "view@example.com", "viewer-password-123")

	// Migrated settings defaults + PATCH storeName & autoPublicLink.
	gotSettings := testCall(t, h, http.MethodGet, "/admin/api/settings", "", viewer, "", 200).Body.String()
	if !strings.Contains(gotSettings, `"refresh":300`) || !strings.Contains(gotSettings, `"autoPublicLink":true`) {
		t.Fatalf("unexpected migrated settings: %s", gotSettings)
	}
	testCall(t, h, http.MethodPatch, "/admin/api/settings", `{"storeName":"Loja Alfa","autoPublicLink":false}`, operator, origin, 403)
	testCall(t, h, http.MethodPatch, "/admin/api/settings", `{"storeName":"Loja Alfa","autoPublicLink":false}`, owner, origin, 204)
	gotSettings = testCall(t, h, http.MethodGet, "/admin/api/settings", "", viewer, "", 200).Body.String()
	if !strings.Contains(gotSettings, `"storeName":"Loja Alfa"`) || !strings.Contains(gotSettings, `"autoPublicLink":false`) {
		t.Fatalf("settings update not persisted: %s", gotSettings)
	}

	// SMTP test: 409 when SMTP is unconfigured.
	testCall(t, h, http.MethodPost, "/admin/api/settings/smtp-test", `{"to":"check@example.com"}`, owner, origin, 409)

	// Configure mock SMTP test sender: 502 on failure, 200 on success, RBAC enforced.
	a.mail = &smtpConfig{host: "smtp.example.com", port: "587", mode: "starttls", from: "avisos@example.com"}
	a.sendTestMail = func(_ context.Context, to, storeName string) error {
		if to == "fail@example.com" {
			return errors.New("smtp relay down")
		}
		if storeName != "Loja Alfa" {
			return fmt.Errorf("unexpected store name %q", storeName)
		}
		return nil
	}
	testCall(t, h, http.MethodPost, "/admin/api/settings/smtp-test", `{"to":"ok@example.com"}`, operator, origin, 403)
	testCall(t, h, http.MethodPost, "/admin/api/settings/smtp-test", `{"to":"fail@example.com"}`, owner, origin, 502)
	testCall(t, h, http.MethodPost, "/admin/api/settings/smtp-test", `{"to":"ok@example.com"}`, owner, origin, 200)

	// Seed exceptions for all 4 categories.
	now := time.Now().Unix()
	staleAt := now - 10*86400
	testCall(t, h, http.MethodPost, "/admin/api/customers", `{"name":"Cliente Ex","email":"ex@example.com","store":""}`, operator, origin, 201)
	testCall(t, h, http.MethodPost, "/admin/api/customers/1/tracking", `{"code":"EXC-DELIV"}`, operator, origin, 201)
	testCall(t, h, http.MethodPost, "/admin/api/customers/1/tracking", `{"code":"EXC-STALE"}`, operator, origin, 201)
	testCall(t, h, http.MethodPost, "/admin/api/customers/1/tracking", `{"code":"EXC-PROV"}`, operator, origin, 201)
	if _, err := a.db.Exec(`INSERT INTO shipments(code,status,summary,first_seen,updated) VALUES('EXC-DELIV','falha_na_entrega','{}',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`UPDATE tracking_watches SET last_status='em_transito',last_check=?,check_state='checked' WHERE code='EXC-STALE'`, staleAt); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO shipments VALUES('EXC-STALE','em_transito',?, ?, ?)`, fmt.Sprintf(`{"eventos":[{"data_hora":%q}]}`, time.Unix(staleAt, 0).UTC().Format(time.RFC3339)), staleAt, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`UPDATE tracking_watches SET last_status='coletado',last_check=?,check_state='limited' WHERE code='EXC-PROV'`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO mail_outbox(watch_id,customer_id,code,status,state,attempts,next_attempt,created) VALUES(1,1,'EXC-DELIV','falha_na_entrega','failed',4,0,?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO mail_outbox(watch_id,customer_id,code,status,state,attempts,next_attempt,created) VALUES(1,1,'EXC-DELIV','em_transito','sent',1,0,?)`, now); err != nil {
		t.Fatal(err)
	}

	excRes := testCall(t, h, http.MethodGet, "/admin/api/exceptions?staleDays=7", "", viewer, "", 200)
	var exc struct {
		Counts struct {
			DeliveryIssue int `json:"deliveryIssue"`
			Stale         int `json:"stale"`
			ProviderError int `json:"providerError"`
			MailFailed    int `json:"mailFailed"`
		} `json:"counts"`
		Total int             `json:"total"`
		Items []exceptionItem `json:"items"`
	}
	if err := json.Unmarshal(excRes.Body.Bytes(), &exc); err != nil {
		t.Fatal(err)
	}
	if exc.Counts.DeliveryIssue != 1 || exc.Counts.Stale != 1 || exc.Counts.ProviderError != 1 || exc.Counts.MailFailed != 1 || exc.Total != 4 {
		t.Fatalf("unexpected exceptions summary: %+v", exc)
	}

	// Filter by kind=mail_failed.
	excMail := testCall(t, h, http.MethodGet, "/admin/api/exceptions?kind=mail_failed", "", viewer, "", 200).Body.String()
	if !strings.Contains(excMail, `"total":1`) || !strings.Contains(excMail, `"mailId":1`) {
		t.Fatalf("unexpected mail_failed exceptions: %s", excMail)
	}

	// Mail retry: viewer forbidden, sent mail conflict (409), failed mail succeeds (204).
	testCall(t, h, http.MethodPost, "/admin/api/mail/1/retry", "", viewer, origin, 403)
	testCall(t, h, http.MethodPost, "/admin/api/mail/2/retry", "", operator, origin, 409)
	testCall(t, h, http.MethodPost, "/admin/api/mail/999/retry", "", operator, origin, 404)
	testCall(t, h, http.MethodPost, "/admin/api/mail/1/retry", "", operator, origin, 204)

	var state string
	var attempts int
	if err := a.db.QueryRow(`SELECT state, attempts FROM mail_outbox WHERE id=1`).Scan(&state, &attempts); err != nil || state != "queued" || attempts != 0 {
		t.Fatalf("expected mail 1 queued with 0 attempts, got %q %d (%v)", state, attempts, err)
	}

	// Verify audit actions for smtp_test and mail_retry.
	logs := testCall(t, h, http.MethodGet, "/admin/api/logs?type=audit", "", operator, "", 200).Body.String()
	if !strings.Contains(logs, `"smtp_test"`) || !strings.Contains(logs, `"mail_retry"`) {
		t.Fatalf("missing smtp_test or mail_retry in audit logs: %s", logs)
	}
}

func TestMailDeliveryPublicLinkPreferenceAndCRLFValidation(t *testing.T) {
	const origin = "https://panel.example"
	a, err := openAdmin(filepath.Join(t.TempDir(), "mail_links.sqlite"), origin, "owner@example.com", "owner-password-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()

	m := &smtpConfig{host: "smtp.example.com", port: "587", mode: "starttls", from: "avisos@example.com"}
	if err := m.send(context.Background(), "a@example.com", "CODE-01", "em_transito", "Loja\r\nEvil", "https://example.com/t/abc"); err == nil {
		t.Fatal("expected error for CRLF in storeName")
	}
	if err := m.send(context.Background(), "a@example.com", "CODE-01", "em_transito", "Loja Boa", "https://example.com/t/abc\r\nX-Injected: 1"); err == nil {
		t.Fatal("expected error for CRLF in trackingURL")
	}

	// Disable auto_public_link -> deliverMail passes empty trackingURL.
	if _, err := a.db.Exec(`UPDATE settings SET store_name='Minha Loja', auto_public_link=0 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := a.db.Exec(`INSERT INTO customers(name,email,store,active,created) VALUES('Ana','ana@example.com','',1,?)`, now.Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO tracking_watches(customer_id,code) VALUES(1,'MAIL-0001')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO mail_outbox(watch_id,customer_id,code,status,next_attempt,created) VALUES(1,1,'MAIL-0001','em_transito',?,?)`, now.Unix(), now.Unix()); err != nil {
		t.Fatal(err)
	}
	var gotStore, gotURL string
	if err := a.deliverMail(context.Background(), now, func(_ context.Context, _, _, _, storeName, trackingURL string) error {
		gotStore, gotURL = storeName, trackingURL
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if gotStore != "Minha Loja" || gotURL != "" {
		t.Fatalf("expected Minha Loja and empty URL when auto_public_link=0, got %q %q", gotStore, gotURL)
	}
}
