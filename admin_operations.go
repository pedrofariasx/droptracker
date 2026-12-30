package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type scanner interface{ Scan(...any) error }
type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func records[T any](ctx context.Context, db queryer, query string, scan func(scanner) (T, error), args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func page[T any](a *adminServer, w http.ResponseWriter, r *http.Request, table, fields, where, order string, scan func(scanner) (T, error), args ...any) {
	index, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if index < 1 {
		index = 1
	}
	if index > 1000000 {
		problem(w, 400, "Página inválida.")
		return
	}
	const size = 15
	var total int
	var items []T
	err := a.transact(r.Context(), func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM "+table+" WHERE "+where, args...).Scan(&total); err != nil {
			return err
		}
		var err error
		items, err = records(r.Context(), tx, "SELECT "+fields+" FROM "+table+" WHERE "+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", scan, append(args, size, (index-1)*size)...)
		return err
	})
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{"items": items, "total": total, "page": index, "size": size})
}

func rangeStart(r *http.Request) time.Time {
	now := time.Now().UTC()
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	switch days {
	case 1, 7, 30, 90:
	default:
		days = 7
	}
	return now.Truncate(24*time.Hour).AddDate(0, 0, 1-days)
}

type shipmentRow struct {
	Code    string `json:"code"`
	Status  string `json:"status"`
	First   int64  `json:"firstSeen"`
	Updated int64  `json:"updated"`
}

func (a *adminServer) trackingList(w http.ResponseWriter, r *http.Request, _ administrator) {
	q := r.URL.Query()
	order := "updated DESC,code"
	switch q.Get("sort") {
	case "oldest":
		order = "updated ASC,code"
	case "code":
		order = "code ASC"
	}
	var since int64
	if q.Get("days") != "" {
		since = rangeStart(r).Unix()
	}
	page(a, w, r, "shipments", "code,status,first_seen,updated", "updated>=? AND instr(code,?)>0 AND (?='' OR status=?)", order, func(s scanner) (v shipmentRow, err error) {
		err = s.Scan(&v.Code, &v.Status, &v.First, &v.Updated)
		return
	}, since, strings.ToUpper(strings.TrimSpace(q.Get("q"))), q.Get("status"), q.Get("status"))
}

func (a *adminServer) trackingDetail(w http.ResponseWriter, r *http.Request, _ administrator) {
	var summary []byte
	var updated int64
	err := a.db.QueryRowContext(r.Context(), "SELECT summary,updated FROM shipments WHERE code=?", strings.ToUpper(r.PathValue("code"))).Scan(&summary, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "Rastreamento não encontrado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{"summary": json.RawMessage(summary), "updated": updated})
}

func (a *adminServer) refreshTracking(w http.ResponseWriter, r *http.Request, u administrator) {
	code := strings.ToUpper(r.PathValue("code"))
	if !trackingCode.MatchString(code) {
		problem(w, 400, "Código de rastreamento inválido.")
		return
	}
	ctx := r.Context()
	start := time.Now()
	result, err := a.lookup(ctx, code)
	status := 200
	switch {
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, context.DeadlineExceeded):
		status = 504
	case errors.Is(err, errLimited):
		status = 429
	case err != nil:
		status = 502
	}
	if status != 200 {
		result = nil
	}
	if len(result) > 256<<10 {
		status, result = 502, nil
	}
	o := observation{source: "admin", status: status, elapsed: time.Since(start), summary: result}
	if err := a.transact(ctx, func(tx *sql.Tx) error {
		if err := recordObservation(ctx, tx, o); err != nil {
			return err
		}
		state := "unavailable"
		if status == 200 {
			state = "checked"
		}
		if status == 429 {
			state = "limited"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tracking_watches SET check_state=?,last_check=? WHERE code=? AND enabled=1 AND last_status<>'entregue' AND customer_id IN (SELECT id FROM customers WHERE active=1)`, state, time.Now().Unix(), code); err != nil {
			return err
		}
		return audit(ctx, tx, u.Email, "tracking_refresh", 0, status)
	}); err != nil {
		databaseFailure(w)
		return
	}
	if status != 200 {
		problem(w, status, "A consulta ao provedor não foi concluída.")
		return
	}
	reply(w, 200, map[string]any{"summary": result, "updated": time.Now().Unix()})
}

type chartDay struct {
	Day      string   `json:"day"`
	Tracked  int      `json:"tracked"`
	Requests int      `json:"requests"`
	Errors   int      `json:"errors"`
	Latency  *float64 `json:"latency"`
}

type statusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

func (a *adminServer) overview(w http.ResponseWriter, r *http.Request, _ administrator) {
	start := rangeStart(r)
	ctx := r.Context()
	series := make([]chartDay, 0)
	var statuses []statusCount
	var requests, failures, limits, integration int
	var avg *float64
	var latestAt *int64
	var latestStatus *int
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var err error
		statuses, err = records(ctx, tx, "SELECT status,count(*) FROM shipments WHERE updated>=? GROUP BY status ORDER BY count(*) DESC,status", func(s scanner) (v statusCount, err error) { err = s.Scan(&v.Status, &v.Count); return }, start.Unix())
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE status>=400),count(*) FILTER(WHERE status=429),count(*) FILTER(WHERE status IN (429,502,504)),avg(latency) FROM requests WHERE at>=?`, start.Unix()).Scan(&requests, &failures, &limits, &integration, &avg)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "SELECT at,status FROM requests WHERE status IN (200,429,502,504) ORDER BY id DESC LIMIT 1").Scan(&latestAt, &latestStatus)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		daily, err := records(ctx, tx, `SELECT date(at,'unixepoch'),count(*),count(*) FILTER(WHERE status>=400),avg(latency) FROM requests WHERE at>=? GROUP BY 1`, func(s scanner) (v chartDay, err error) {
			err = s.Scan(&v.Day, &v.Requests, &v.Errors, &v.Latency)
			return
		}, start.Unix())
		if err != nil {
			return err
		}
		newCodes, err := records(ctx, tx, `SELECT date(first_seen,'unixepoch'),count(*) FROM shipments WHERE first_seen>=? GROUP BY 1`, func(s scanner) (v chartDay, err error) { err = s.Scan(&v.Day, &v.Tracked); return }, start.Unix())
		if err != nil {
			return err
		}
		byDay := make(map[string]chartDay)
		for _, d := range daily {
			byDay[d.Day] = d
		}
		for _, d := range newCodes {
			v := byDay[d.Day]
			v.Tracked = d.Tracked
			byDay[d.Day] = v
		}
		for d, now := start, time.Now().UTC(); !d.After(now); d = d.AddDate(0, 0, 1) {
			key := d.Format(time.DateOnly)
			v := byDay[key]
			v.Day = key
			series = append(series, v)
		}
		return nil
	})
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{"series": series, "statuses": statuses, "requests": requests, "errors": failures, "rateLimits": limits, "integrationErrors": integration, "latency": avg, "lastProviderAt": latestAt, "lastProviderStatus": latestStatus, "dropped": a.dropped.Load()})
}

type logRow struct {
	ID      int      `json:"id"`
	At      int64    `json:"at"`
	Type    string   `json:"type"`
	Origin  string   `json:"origin"`
	Action  string   `json:"action"`
	Status  int      `json:"status"`
	Target  int      `json:"target"`
	ActorID int      `json:"actorId"`
	Latency *float64 `json:"latency"`
}

func scanLog(s scanner) (v logRow, err error) {
	err = s.Scan(&v.ID, &v.At, &v.Type, &v.Origin, &v.Action, &v.Status, &v.Target, &v.Latency, &v.ActorID)
	return
}

func (a *adminServer) logs(w http.ResponseWriter, r *http.Request, _ administrator) {
	q := r.URL.Query()
	status := 0
	if q.Get("status") != "" {
		var err error
		status, err = strconv.Atoi(q.Get("status"))
		if err != nil || status < 100 || status > 599 {
			problem(w, 400, "Status HTTP inválido.")
			return
		}
	}
	var since int64
	if q.Get("days") != "" {
		since = rangeStart(r).Unix()
	}
	page(a, w, r, `(SELECT l.id,l.at,'audit' AS type,'admin' AS origin,l.action,l.status,l.target,NULL AS latency,coalesce(a.id,0) AS actor_id FROM audit l LEFT JOIN administrators a ON a.email=l.actor UNION ALL SELECT id,at,'request',origin,'tracking_lookup',status,0,latency,0 FROM requests)`, "id,at,type,origin,action,status,target,latency,actor_id",
		"at>=? AND (?='' OR type=? OR (?='error' AND status>=400)) AND (?='' OR origin=?) AND (?=0 OR status=?)", "at DESC,type,id DESC", scanLog, since, q.Get("type"), q.Get("type"), q.Get("type"), q.Get("origin"), q.Get("origin"), status, status)
}

func (a *adminServer) settings(w http.ResponseWriter, r *http.Request, _ administrator) {
	var refresh int
	var storeName string
	var autoPublicLink bool
	if err := a.db.QueryRowContext(r.Context(), "SELECT refresh,store_name,auto_public_link FROM settings WHERE id=1").Scan(&refresh, &storeName, &autoPublicLink); err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{
		"refresh":                 refresh,
		"mode":                    a.mode,
		"locale":                  a.locale,
		"timeout":                 15,
		"provider":                "Cainiao",
		"retention":               90,
		"storeName":               storeName,
		"autoPublicLink":          autoPublicLink,
		"smtpConfigured":          a.mail != nil,
		"publicBaseUrlConfigured": a.publicURL != "",
		"publicBaseUrl":           a.publicBaseURL(),
	})
}

func (a *adminServer) updateSettings(w http.ResponseWriter, r *http.Request, u administrator) {
	var in struct {
		Refresh        *int    `json:"refresh"`
		StoreName      *string `json:"storeName"`
		AutoPublicLink *bool   `json:"autoPublicLink"`
	}
	if !payload(w, r, &in) {
		return
	}
	if in.Refresh == nil && in.StoreName == nil && in.AutoPublicLink == nil {
		problem(w, 400, "Informe ao menos uma preferência para atualizar.")
		return
	}
	if in.Refresh != nil && (*in.Refresh != 0 && *in.Refresh != 30 && *in.Refresh != 60 && *in.Refresh != 300) {
		problem(w, 400, "Intervalo inválido.")
		return
	}
	var cleanStore *string
	if in.StoreName != nil {
		trimmed := strings.TrimSpace(*in.StoreName)
		if len([]rune(trimmed)) > 80 || strings.ContainsAny(trimmed, "\r\n") {
			problem(w, 400, "Nome da loja inválido (máximo 80 caracteres).")
			return
		}
		cleanStore = &trimmed
	}
	ctx := r.Context()
	if err := a.ownerMutation(ctx, r, u, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE settings SET refresh=coalesce(?,refresh),store_name=coalesce(?,store_name),auto_public_link=coalesce(?,auto_public_link) WHERE id=1", in.Refresh, cleanStore, in.AutoPublicLink); err != nil {
			return err
		}
		return audit(ctx, tx, u.Email, "settings_update", 0, 204)
	}); errors.Is(err, sql.ErrNoRows) {
		problem(w, 403, "Sessão ou permissão alterada.")
		return
	} else if err != nil {
		databaseFailure(w)
		return
	}
	w.WriteHeader(204)
}

func (a *adminServer) smtpTest(w http.ResponseWriter, r *http.Request, u administrator) {
	var in struct {
		To string `json:"to"`
	}
	if !payload(w, r, &in) {
		return
	}
	to := normalizeEmail(in.To)
	if !validEmail(to) {
		problem(w, 400, "Informe um endereço de e-mail válido.")
		return
	}
	if a.mail == nil && a.sendTestMail == nil {
		problem(w, 409, "SMTP não configurado no servidor.")
		return
	}
	a.smtpTestMu.Lock()
	if time.Since(a.smtpTestWindow) >= time.Minute {
		a.smtpTestWindow = time.Now()
		a.smtpTestCount = 0
	}
	limited := a.smtpTestCount >= 10
	if !limited {
		a.smtpTestCount++
	}
	a.smtpTestMu.Unlock()
	if limited {
		w.Header().Set("Retry-After", "60")
		problem(w, 429, "Limite de envios de teste atingido. Aguarde um minuto.")
		return
	}
	ctx := r.Context()
	var storeName string
	if err := a.db.QueryRowContext(ctx, "SELECT store_name FROM settings WHERE id=1").Scan(&storeName); err != nil {
		databaseFailure(w)
		return
	}
	sendFn := a.sendTestMail
	if sendFn == nil {
		sendFn = a.mail.sendTest
	}
	sendErr := sendFn(ctx, to, storeName)
	status := 200
	if sendErr != nil {
		status = 502
	}
	if err := a.ownerMutation(ctx, r, u, func(tx *sql.Tx) error {
		return audit(ctx, tx, u.Email, "smtp_test", 0, status)
	}); errors.Is(err, sql.ErrNoRows) {
		problem(w, 403, "Sessão ou permissão alterada.")
		return
	} else if err != nil {
		databaseFailure(w)
		return
	}
	if status != 200 {
		problem(w, 502, "Não foi possível enviar o e-mail de teste pelo relay SMTP.")
		return
	}
	reply(w, 200, map[string]any{"sent": true})
}

func (a *adminServer) retryMail(w http.ResponseWriter, r *http.Request, u administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()
	var missing, invalidState bool
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var state string
		var active, enabled sql.NullBool
		err := tx.QueryRowContext(ctx, `SELECT m.state,c.active,w.enabled
			FROM mail_outbox m
			JOIN customers c ON c.id=m.customer_id
			LEFT JOIN tracking_watches w ON w.id=m.watch_id
			WHERE m.id=?`, id).Scan(&state, &active, &enabled)
		if errors.Is(err, sql.ErrNoRows) {
			missing = true
			return err
		}
		if err != nil {
			return err
		}
		if state != "failed" || !active.Bool || !enabled.Valid || !enabled.Bool {
			invalidState = true
			return sql.ErrNoRows
		}
		if _, err := tx.ExecContext(ctx, `UPDATE mail_outbox SET state='queued',attempts=0,next_attempt=? WHERE id=?`, now, id); err != nil {
			return err
		}
		return audit(ctx, tx, u.Email, "mail_retry", id, 204)
	})
	if invalidState {
		problem(w, 409, "Apenas avisos com falha de cliente ativo e vínculo habilitado podem ser reenviados.")
		return
	}
	if missing || errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, "Aviso não encontrado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	w.WriteHeader(204)
}
