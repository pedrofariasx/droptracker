package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type administrator struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	Active bool   `json:"active"`
}

type adminHandler func(http.ResponseWriter, *http.Request, administrator)

func (a *adminServer) api() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /admin/api/setup", a.setupStatus)
	m.HandleFunc("POST /admin/api/setup", a.setupAdmin)
	m.HandleFunc("POST /admin/api/login", a.login)
	m.HandleFunc("POST /admin/api/logout", a.guard("viewer", a.logout))
	m.HandleFunc("GET /admin/api/session", a.guard("viewer", func(w http.ResponseWriter, r *http.Request, u administrator) { reply(w, 200, u) }))
	m.HandleFunc("GET /admin/api/overview", a.guard("viewer", a.overview))
	m.HandleFunc("GET /admin/api/exceptions", a.guard("viewer", a.exceptions))
	m.HandleFunc("GET /admin/api/tracking", a.guard("viewer", a.trackingList))
	m.HandleFunc("GET /admin/api/tracking/{code}", a.guard("viewer", a.trackingDetail))
	m.HandleFunc("POST /admin/api/tracking/{code}/refresh", a.guard("operator", a.refreshTracking))
	m.HandleFunc("GET /admin/api/customers", a.guard("operator", a.customerList))
	m.HandleFunc("GET /admin/api/customers/{id}", a.guard("operator", a.customerDetail))
	m.HandleFunc("POST /admin/api/customers", a.guard("operator", a.createCustomer))
	m.HandleFunc("PATCH /admin/api/customers/{id}", a.guard("operator", a.updateCustomer))
	m.HandleFunc("GET /admin/api/customers/{id}/tracking", a.guard("operator", a.customerTracking))
	m.HandleFunc("POST /admin/api/customers/{id}/tracking", a.guard("operator", a.changeWatch))
	m.HandleFunc("PATCH /admin/api/customers/{id}/tracking/{code}", a.guard("operator", a.changeWatch))
	m.HandleFunc("DELETE /admin/api/customers/{id}/tracking/{code}", a.guard("operator", a.changeWatch))
	m.HandleFunc("POST /admin/api/import/preview", a.guard("operator", a.importPreview))
	m.HandleFunc("POST /admin/api/import/commit", a.guard("operator", a.importCommit))
	m.HandleFunc("GET /admin/api/public-links", a.guard("viewer", a.listPublicLinks))
	m.HandleFunc("POST /admin/api/public-links", a.guard("operator", a.createPublicLink))
	m.HandleFunc("POST /admin/api/public-links/{id}/revoke", a.guard("operator", a.revokePublicLink))
	m.HandleFunc("POST /admin/api/mail/{id}/retry", a.guard("operator", a.retryMail))
	m.HandleFunc("GET /admin/api/logs", a.guard("operator", a.logs))
	m.HandleFunc("GET /admin/api/settings", a.guard("viewer", a.settings))
	m.HandleFunc("PATCH /admin/api/settings", a.guard("owner", a.updateSettings))
	m.HandleFunc("POST /admin/api/settings/smtp-test", a.guard("owner", a.smtpTest))
	m.HandleFunc("GET /admin/api/administrators", a.guard("owner", a.administrators))
	m.HandleFunc("POST /admin/api/administrators", a.guard("owner", a.createAdministrator))
	m.HandleFunc("PATCH /admin/api/administrators/{id}", a.guard("owner", a.updateAdministrator))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !a.allowsOrigin(r.Header.Get("Origin")) {
			problem(w, 403, "Origem não autorizada.")
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (a *adminServer) site() http.Handler {
	assets := os.DirFS(a.assets)
	files := http.StripPrefix("/admin/", http.FileServer(http.FS(assets)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(405)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		name := strings.TrimPrefix(r.URL.Path, "/admin/")
		if strings.HasPrefix(name, "assets/") {
			if f, err := fs.Stat(assets, name); err != nil || f.IsDir() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			files.ServeHTTP(w, r)
			return
		}
		index, err := fs.ReadFile(assets, "index.html")
		if err != nil {
			http.Error(w, "Painel não compilado.", 503)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodGet {
			_, _ = w.Write(index)
		}
	})
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func validEmail(s string) bool {
	address, err := mail.ParseAddress(s)
	return len(s) <= 254 && err == nil && address.Address == s
}
func validPassword(s string) bool { return len(s) >= 12 && len(s) <= 72 }
func roleRank(s string) int {
	switch s {
	case "owner":
		return 3
	case "operator":
		return 2
	case "viewer":
		return 1
	}
	return 0
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func problem(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"erro": message})
}
func databaseFailure(w http.ResponseWriter) {
	log.Print("admin: operação no banco falhou")
	problem(w, 503, "Armazenamento indisponível. Tente novamente.")
}
func payload(w http.ResponseWriter, r *http.Request, v any) bool {
	return payloadLimit(w, r, v, 8192)
}

func payloadLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		problem(w, 415, "Use application/json.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		problem(w, 400, "Dados inválidos.")
		return false
	}
	return true
}

func (a *adminServer) token(r *http.Request) ([32]byte, bool) {
	c, err := r.Cookie(a.cookieName())
	if err != nil || len(c.Value) != 43 {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(c.Value)), true
}

func (a *adminServer) cookieName() string {
	if a.secure {
		return "__Secure-droptracker_admin"
	}
	return "droptracker_admin"
}

func (a *adminServer) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Value: value, Path: "/admin/api/", MaxAge: age, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode})
}

func (a *adminServer) guard(role string, next adminHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		digest, ok := a.token(r)
		if !ok {
			problem(w, 401, "Entre para continuar.")
			return
		}
		var u administrator
		err := a.db.QueryRowContext(r.Context(), `SELECT a.id,a.name,a.email,a.role,a.active FROM sessions s JOIN administrators a ON a.id=s.admin_id WHERE s.digest=? AND s.expires>? AND a.active=1`, digest[:], time.Now().Unix()).Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Active)
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 401, "Sessão expirada. Entre novamente.")
			return
		}
		if err != nil {
			databaseFailure(w)
			return
		}
		if roleRank(u.Role) < roleRank(role) {
			problem(w, 403, "Seu perfil não permite esta operação.")
			return
		}
		next(w, r, u)
	}
}

func (a *adminServer) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !payload(w, r, &in) {
		return
	}
	in.Email = normalizeEmail(in.Email)
	if !validEmail(in.Email) || !validPassword(in.Password) {
		problem(w, 401, "E-mail ou senha inválidos.")
		return
	}
	a.loginMu.Lock()
	if time.Since(a.loginWindow) >= time.Minute {
		a.loginWindow = time.Now()
		a.loginCount = 0
	}
	limited := a.loginCount >= 20
	if !limited {
		a.loginCount++
	}
	a.loginMu.Unlock()
	if limited {
		w.Header().Set("Retry-After", "60")
		problem(w, 429, "Muitas tentativas. Aguarde um minuto.")
		return
	}
	ctx := r.Context()
	var u administrator
	var hash []byte
	err := a.db.QueryRowContext(ctx, `SELECT id,name,email,role,active,password FROM administrators WHERE email=?`, in.Email).Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Active, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		hash = a.dummy
	} else if err != nil {
		databaseFailure(w)
		return
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil || !u.Active {
		if err := a.transact(ctx, func(tx *sql.Tx) error { return audit(ctx, tx, "", "login_denied", 0, 401) }); err != nil {
			databaseFailure(w)
			return
		}
		problem(w, 401, "E-mail ou senha inválidos.")
		return
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		databaseFailure(w)
		return
	}
	value := base64.RawURLEncoding.EncodeToString(key)
	digest := sha256.Sum256([]byte(value))
	const ttl = 8 * time.Hour
	if err := a.transact(ctx, func(tx *sql.Tx) error {
		if previous, ok := a.token(r); ok {
			if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE digest=?", previous[:]); err != nil {
				return err
			}
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO sessions SELECT ?,id,? FROM administrators WHERE id=? AND active=1 AND role=? AND password=?`, digest[:], time.Now().Add(ttl).Unix(), u.ID, u.Role, hash)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return sql.ErrNoRows
		}
		return audit(ctx, tx, u.Email, "login", u.ID, 200)
	}); err != nil {
		databaseFailure(w)
		return
	}
	a.cookie(w, value, int(ttl.Seconds()))
	reply(w, 200, u)
}

func (a *adminServer) logout(w http.ResponseWriter, r *http.Request, u administrator) {
	digest, _ := a.token(r)
	ctx := r.Context()
	if err := a.transact(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE digest=?", digest[:]); err != nil {
			return err
		}
		return audit(ctx, tx, u.Email, "logout", u.ID, 204)
	}); err != nil {
		databaseFailure(w)
		return
	}
	a.cookie(w, "", -1)
	w.WriteHeader(204)
}

func resourceID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		problem(w, 404, "Registro não encontrado.")
		return 0, false
	}
	return id, true
}
