package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type customer struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Store   string `json:"store"`
	Active  bool   `json:"active"`
	Created int64  `json:"created"`
}

func scanCustomer(s scanner) (v customer, err error) {
	err = s.Scan(&v.ID, &v.Name, &v.Email, &v.Store, &v.Active, &v.Created)
	return
}

func (a *adminServer) customerList(w http.ResponseWriter, r *http.Request, _ administrator) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page(a, w, r, "customers", "id,name,email,store,active,created", "instr(lower(name || ' ' || email || ' ' || store),lower(?))>0", "id DESC", scanCustomer, q)
}

func (a *adminServer) customerDetail(w http.ResponseWriter, r *http.Request, _ administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v, err := scanCustomer(a.db.QueryRowContext(ctx, "SELECT id,name,email,store,active,created FROM customers WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "Cliente não encontrado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	activity, err := records(ctx, a.db, `SELECT l.id,l.at,'audit','admin',l.action,l.status,l.target,NULL,coalesce(a.id,0) FROM audit l LEFT JOIN administrators a ON a.email=l.actor WHERE l.target=? AND l.action IN ('customer_create','customer_activate','customer_deactivate','watch_add','watch_pause','watch_resume','watch_remove') ORDER BY l.id DESC LIMIT 50`, scanLog, id)
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{"customer": v, "activity": activity})
}

func (a *adminServer) createCustomer(w http.ResponseWriter, r *http.Request, u administrator) {
	var in struct{ Name, Email, Store string }
	if !payload(w, r, &in) {
		return
	}
	in.Name, in.Email, in.Store = strings.TrimSpace(in.Name), normalizeEmail(in.Email), strings.TrimSpace(in.Store)
	if len(in.Name) < 2 || len(in.Name) > 120 || len(in.Store) > 120 || !validEmail(in.Email) {
		problem(w, 400, "Preencha nome, e-mail e loja válidos.")
		return
	}
	ctx := r.Context()
	var id int
	err := a.transact(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `INSERT INTO customers(name,email,store,active,created) VALUES(?,?,?,1,?) ON CONFLICT(email) DO NOTHING RETURNING id`, in.Name, in.Email, in.Store, time.Now().Unix()).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, u.Email, "customer_create", id, 201)
	})
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 409, "Já existe um cliente com este e-mail.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 201, map[string]int{"id": id})
}

func (a *adminServer) updateCustomer(w http.ResponseWriter, r *http.Request, u administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	var in struct {
		Active *bool `json:"active"`
	}
	if !payload(w, r, &in) {
		return
	}
	if in.Active == nil {
		problem(w, 400, "Informe o status da conta.")
		return
	}
	action := "customer_deactivate"
	if *in.Active {
		action = "customer_activate"
	}
	ctx := r.Context()
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var found int
		if err := tx.QueryRowContext(ctx, "UPDATE customers SET active=? WHERE id=? RETURNING id", *in.Active, id).Scan(&found); err != nil {
			return err
		}
		if !*in.Active {
			if _, err := tx.ExecContext(ctx, `UPDATE mail_outbox SET state='cancelled' WHERE customer_id=? AND state='queued'`, id); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE tracking_watches SET last_status='',next_check=0 WHERE customer_id=? AND last_status<>'entregue'`, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, u.Email, action, id, 204)
	})
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "Cliente não encontrado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	w.WriteHeader(204)
}

func scanAdmin(s scanner) (v administrator, err error) {
	err = s.Scan(&v.ID, &v.Name, &v.Email, &v.Role, &v.Active)
	return
}

func (a *adminServer) administrators(w http.ResponseWriter, r *http.Request, _ administrator) {
	page(a, w, r, "administrators", "id,name,email,role,active", "1", "id", scanAdmin)
}

func (a *adminServer) ownerMutation(ctx context.Context, r *http.Request, u administrator, fn func(*sql.Tx) error) error {
	digest, _ := a.token(r)
	return a.transact(ctx, func(tx *sql.Tx) error {
		var id int
		if err := tx.QueryRowContext(ctx, `SELECT a.id FROM administrators a JOIN sessions s ON a.id=s.admin_id WHERE a.id=? AND a.role='owner' AND a.active=1 AND s.digest=? AND s.expires>?`, u.ID, digest[:], time.Now().Unix()).Scan(&id); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (a *adminServer) createAdministrator(w http.ResponseWriter, r *http.Request, u administrator) {
	var in struct{ Name, Email, Role, Password string }
	if !payload(w, r, &in) {
		return
	}
	in.Name, in.Email = strings.TrimSpace(in.Name), normalizeEmail(in.Email)
	if len(in.Name) < 2 || len(in.Name) > 120 || !validEmail(in.Email) || roleRank(in.Role) == 0 || !validPassword(in.Password) {
		problem(w, 400, "Preencha os dados e use uma senha de 12 a 72 bytes.")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		databaseFailure(w)
		return
	}
	ctx := r.Context()
	var duplicate bool
	var id int
	err = a.ownerMutation(ctx, r, u, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO administrators(name,email,role,password,active) VALUES(?,?,?,?,1) ON CONFLICT(email) DO NOTHING RETURNING id`, in.Name, in.Email, in.Role, hash).Scan(&id)
		if err != nil {
			duplicate = errors.Is(err, sql.ErrNoRows)
			return err
		}
		return audit(ctx, tx, u.Email, "admin_create_"+in.Role, id, 201)
	})
	if duplicate {
		problem(w, 409, "Já existe um administrador com este e-mail.")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 403, "Sessão ou permissão alterada.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 201, map[string]int{"id": id})
}

func (a *adminServer) updateAdministrator(w http.ResponseWriter, r *http.Request, u administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	if id == u.ID {
		problem(w, 409, "Sua própria conta não pode ser alterada aqui.")
		return
	}
	var in struct {
		Role     string  `json:"role"`
		Active   *bool   `json:"active"`
		Password *string `json:"password"`
	}
	if !payload(w, r, &in) {
		return
	}
	if roleRank(in.Role) == 0 || in.Active == nil || (in.Password != nil && !validPassword(*in.Password)) {
		problem(w, 400, "Informe um perfil, um status e uma senha válida, se alterada.")
		return
	}
	var hash []byte
	if in.Password != nil {
		var err error
		hash, err = bcrypt.GenerateFromPassword([]byte(*in.Password), bcrypt.DefaultCost)
		if err != nil {
			databaseFailure(w)
			return
		}
	}
	ctx := r.Context()
	var missing bool
	err := a.ownerMutation(ctx, r, u, func(tx *sql.Tx) error {
		var target int
		err := tx.QueryRowContext(ctx, "UPDATE administrators SET role=?,active=?,password=coalesce(?,password) WHERE id=? RETURNING id", in.Role, *in.Active, hash, id).Scan(&target)
		if err != nil {
			missing = errors.Is(err, sql.ErrNoRows)
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE admin_id=?", id); err != nil {
			return err
		}
		action := "admin_update_" + in.Role
		if !*in.Active {
			action += "_disabled"
		}
		if hash != nil {
			action += "_password_reset"
		}
		return audit(ctx, tx, u.Email, action, id, 204)
	})
	if missing {
		problem(w, 404, "Administrador não encontrado.")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 403, "Sessão ou permissão alterada.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	w.WriteHeader(204)
}
