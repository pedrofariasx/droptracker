package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

type trackingWatch struct {
	ID         int            `json:"id"`
	Code       string         `json:"code"`
	Enabled    bool           `json:"enabled"`
	Status     string         `json:"status"`
	LastCheck  int64          `json:"lastCheck"`
	CheckState string         `json:"checkState"`
	Link       *publicLinkRow `json:"link,omitempty"`
}

type mailRecord struct {
	ID       int    `json:"id"`
	Code     string `json:"code"`
	Status   string `json:"status"`
	State    string `json:"state"`
	Attempts int    `json:"attempts"`
	Created  int64  `json:"created"`
}

func (a *adminServer) customerTracking(w http.ResponseWriter, r *http.Request, _ administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var exists bool
	if err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id=?)`, id).Scan(&exists); err != nil {
		databaseFailure(w)
		return
	}
	if !exists {
		problem(w, 404, "Cliente não encontrado.")
		return
	}
	watches, err := records(ctx, a.db, `SELECT w.id,w.code,w.enabled,w.last_status,w.last_check,w.check_state,coalesce(l.id,0),coalesce(l.token,'') FROM tracking_watches w LEFT JOIN public_links l ON l.watch_id=w.id AND l.revoked_at IS NULL AND l.expires_at>? WHERE w.customer_id=? ORDER BY w.id DESC`, func(s scanner) (v trackingWatch, err error) {
		var id int
		var token string
		err = s.Scan(&v.ID, &v.Code, &v.Enabled, &v.Status, &v.LastCheck, &v.CheckState, &id, &token)
		if id != 0 {
			v.Link = &publicLinkRow{ID: id, URL: a.publicBaseURL() + "/t/" + token, Active: true}
		}
		return
	}, time.Now().Unix(), id)
	if err != nil {
		databaseFailure(w)
		return
	}
	messages, err := records(ctx, a.db, `SELECT id,code,status,state,attempts,created FROM mail_outbox WHERE customer_id=? ORDER BY id DESC LIMIT 30`, func(s scanner) (v mailRecord, err error) {
		err = s.Scan(&v.ID, &v.Code, &v.Status, &v.State, &v.Attempts, &v.Created)
		return
	}, id)
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{"watches": watches, "messages": messages, "smtpConfigured": a.mail != nil, "intervalSeconds": int(a.watchInterval.Seconds())})
}

func (a *adminServer) changeWatch(w http.ResponseWriter, r *http.Request, u administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	enabled := true
	if r.Method == http.MethodPost {
		var in struct {
			Code string `json:"code"`
		}
		if !payload(w, r, &in) {
			return
		}
		code = strings.ToUpper(strings.TrimSpace(in.Code))
	} else if r.Method == http.MethodPatch {
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if !payload(w, r, &in) {
			return
		}
		if in.Enabled == nil {
			problem(w, 400, "Informe se os avisos devem ficar ativos.")
			return
		}
		enabled = *in.Enabled
	}
	if !trackingCode.MatchString(code) {
		problem(w, 400, "Código de rastreamento inválido.")
		return
	}
	ctx := r.Context()
	status, action := 204, "watch_remove"
	var conflict bool
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var watch int
		switch r.Method {
		case http.MethodPost:
			var count int
			if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM tracking_watches WHERE customer_id=customers.id) FROM customers WHERE id=?`, id).Scan(&count); err != nil {
				return err
			}
			if count >= 100 {
				conflict = true
				return sql.ErrNoRows
			}
			status, action = 201, "watch_add"
			if err := tx.QueryRowContext(ctx, `INSERT INTO tracking_watches(customer_id,code) VALUES(?,?) ON CONFLICT(customer_id,code) DO NOTHING RETURNING id`, id, code).Scan(&watch); err != nil {
				conflict = errors.Is(err, sql.ErrNoRows)
				return err
			}
		case http.MethodPatch:
			action = "watch_pause"
			if enabled {
				action = "watch_resume"
			}
			if err := tx.QueryRowContext(ctx, `UPDATE tracking_watches SET enabled=?,last_status=CASE WHEN enabled=0 AND ? THEN '' ELSE last_status END,next_check=0 WHERE customer_id=? AND code=? RETURNING id`, enabled, enabled, id, code).Scan(&watch); err != nil {
				return err
			}
		case http.MethodDelete:
			if err := tx.QueryRowContext(ctx, `SELECT id FROM tracking_watches WHERE customer_id=? AND code=?`, id, code).Scan(&watch); err != nil {
				return err
			}
		}
		if !enabled || r.Method == http.MethodDelete {
			if _, err := tx.ExecContext(ctx, `UPDATE mail_outbox SET state='cancelled' WHERE watch_id=? AND state='queued'`, watch); err != nil {
				return err
			}
		}
		if r.Method == http.MethodDelete {
			if _, err := tx.ExecContext(ctx, `DELETE FROM tracking_watches WHERE id=?`, watch); err != nil {
				return err
			}
		}
		return audit(ctx, tx, u.Email, action, id, status)
	})
	if conflict {
		problem(w, 409, "Código já vinculado ou limite de 100 códigos atingido.")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "Cliente ou vínculo não encontrado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	if status == 201 {
		reply(w, status, map[string]string{"code": code})
		return
	}
	w.WriteHeader(status)
}

func (a *adminServer) watch(ctx context.Context) {
	defer close(a.watchDone)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var providerBlockedUntil time.Time
	for {
		if time.Now().After(providerBlockedUntil) {
			limited, err := a.checkWatch(ctx, time.Now())
			if err != nil && ctx.Err() == nil {
				log.Print("admin: falha ao processar monitoramento")
			}
			if limited {
				providerBlockedUntil = time.Now().Add(5 * time.Minute)
			}
		}
		if err := a.deliverMail(ctx, time.Now(), a.mail.send); err != nil && ctx.Err() == nil {
			log.Print("admin: falha ao processar fila de e-mail")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (a *adminServer) checkWatch(ctx context.Context, now time.Time) (bool, error) {
	var code string
	err := a.db.QueryRowContext(ctx, `SELECT w.code FROM tracking_watches w JOIN customers c ON c.id=w.customer_id
		WHERE c.active=1 AND w.enabled=1 AND w.last_status<>'entregue' AND w.next_check<=? ORDER BY w.next_check,w.id LIMIT 1`, now.Unix()).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ids, err := records(ctx, a.db, `SELECT w.id FROM tracking_watches w JOIN customers c ON c.id=w.customer_id
		WHERE c.active=1 AND w.enabled=1 AND w.last_status<>'entregue' AND w.next_check<=? AND w.code=?`, func(s scanner) (v int, err error) { err = s.Scan(&v); return }, now.Unix(), code)
	if err != nil || len(ids) == 0 {
		return false, err
	}
	started := time.Now()
	result, lookupErr := a.lookup(ctx, code)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	state, httpStatus := "checked", 200
	var summary trackingSummary
	switch {
	case errors.Is(lookupErr, errLimited):
		state, httpStatus = "limited", 429
	case errors.Is(lookupErr, context.DeadlineExceeded):
		state, httpStatus = "unavailable", 504
	case lookupErr != nil || json.Unmarshal(result, &summary) != nil || summary.Code != code || summary.Status == "":
		state, httpStatus = "unavailable", 502
	}
	when := now.Add(a.watchInterval)
	if httpStatus != 200 && a.watchInterval < 5*time.Minute {
		when = now.Add(5 * time.Minute)
	}
	next := summary.Status
	if notificationStatus(next) == "Situação não informada" {
		next = ""
	}
	obs := observation{source: "automation", status: httpStatus, elapsed: time.Since(started)}
	if httpStatus == 200 && len(result) <= 256<<10 {
		obs.summary = result
	}
	err = a.transact(ctx, func(tx *sql.Tx) error {
		if err := recordObservation(ctx, tx, obs); err != nil {
			return err
		}
		for _, id := range ids {
			var customerID int
			var before string
			err := tx.QueryRowContext(ctx, `SELECT w.customer_id,w.last_status FROM tracking_watches w JOIN customers c ON c.id=w.customer_id WHERE w.id=? AND w.enabled=1 AND c.active=1`, id).Scan(&customerID, &before)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if next != "" && before != "" && before != next {
				if _, err := tx.ExecContext(ctx, `INSERT INTO mail_outbox(watch_id,customer_id,code,status,next_attempt,created) VALUES(?,?,?,?,?,?)`, id, customerID, code, next, now.Unix(), now.Unix()); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE tracking_watches SET last_status=coalesce(nullif(?,''),last_status),last_check=?,next_check=?,check_state=? WHERE id=?`, next, now.Unix(), when.Unix(), state, id); err != nil {
				return err
			}
		}
		return nil
	})
	return httpStatus == 429, err
}

func (a *adminServer) deliverMail(ctx context.Context, now time.Time, send func(context.Context, string, string, string, string, string) error) error {
	var id, watchID, attempts int
	var to, code, status, customerStore, settingsStore string
	var autoPublicLink bool
	err := a.db.QueryRowContext(ctx, `SELECT m.id,m.watch_id,c.email,m.code,m.status,m.attempts,c.store,s.store_name,s.auto_public_link
		FROM mail_outbox m JOIN tracking_watches w ON w.id=m.watch_id JOIN customers c ON c.id=m.customer_id JOIN settings s ON s.id=1
		WHERE m.state='queued' AND c.active=1 AND w.enabled=1 AND m.next_attempt<=?
		AND NOT EXISTS (SELECT 1 FROM mail_outbox older WHERE older.watch_id=m.watch_id AND older.state='queued' AND older.id<m.id)
		ORDER BY m.next_attempt,m.id LIMIT 1`, now.Unix()).Scan(&id, &watchID, &to, &code, &status, &attempts, &customerStore, &settingsStore, &autoPublicLink)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	storeName := strings.TrimSpace(customerStore)
	if storeName == "" {
		storeName = strings.TrimSpace(settingsStore)
	}
	var trackingURL string
	if autoPublicLink {
		token, err := a.ensureWatchPublicToken(ctx, watchID, code, storeName, true, now)
		if err != nil {
			return err
		}
		if token != "" {
			trackingURL = a.publicBaseURL() + "/t/" + token
		}
	}
	state, next := "sent", int64(0)
	if err = send(ctx, to, code, status, storeName, trackingURL); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state = "failed"
		if attempts < 3 {
			state = "queued"
			next = now.Add(time.Minute * time.Duration(1<<attempts)).Unix()
		}
	}
	// Preserve successful handoff if a pause or unlink raced an already-running SMTP transaction.
	if state == "sent" {
		_, err = a.db.ExecContext(ctx, `UPDATE mail_outbox SET state='sent',attempts=attempts+1,next_attempt=0 WHERE id=?`, id)
	} else {
		_, err = a.db.ExecContext(ctx, `UPDATE mail_outbox SET state=?,attempts=attempts+1,next_attempt=? WHERE id=? AND state='queued'`, state, next, id)
	}
	return err
}
