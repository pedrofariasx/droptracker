package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func (a *adminServer) setupStatus(w http.ResponseWriter, r *http.Request) {
	var required bool
	if err := a.db.QueryRowContext(r.Context(), "SELECT NOT EXISTS (SELECT 1 FROM administrators)").Scan(&required); err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]bool{"required": required, "expired": required && !time.Now().Before(a.setupExpires)})
}

func (a *adminServer) setupAdmin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var exists bool
	if err := a.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM administrators)").Scan(&exists); err != nil {
		databaseFailure(w)
		return
	}
	if exists {
		problem(w, 409, "A configuração inicial já foi concluída.")
		return
	}
	if !time.Now().Before(a.setupExpires) {
		problem(w, 410, "Código expirado. Reinicie o serviço para gerar outro.")
		return
	}
	var in struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !payload(w, r, &in) {
		return
	}
	digest := sha256.Sum256([]byte(strings.TrimSpace(in.Code)))
	if subtle.ConstantTimeCompare(digest[:], a.setupDigest[:]) != 1 {
		problem(w, 403, "Código de configuração inválido.")
		return
	}
	in.Name, in.Email = strings.TrimSpace(in.Name), normalizeEmail(in.Email)
	if len(in.Name) < 2 || len(in.Name) > 120 || !validEmail(in.Email) || !validPassword(in.Password) {
		problem(w, 400, "Informe nome, e-mail e uma senha de 12 a 72 bytes.")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		databaseFailure(w)
		return
	}
	if !time.Now().Before(a.setupExpires) {
		problem(w, 410, "Código expirado. Reinicie o serviço para gerar outro.")
		return
	}
	err = a.transact(ctx, func(tx *sql.Tx) error {
		var id int
		if err := tx.QueryRowContext(ctx, `INSERT INTO administrators(email,name,role,password,active)
			SELECT ?,?,'owner',?,1 WHERE NOT EXISTS (SELECT 1 FROM administrators) RETURNING id`, in.Email, in.Name, hash).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, in.Email, "admin_setup", id, 201)
	})
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 409, "A configuração inicial já foi concluída.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, http.StatusCreated, map[string]bool{"required": false, "expired": false})
}
