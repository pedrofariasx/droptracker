package main

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type exceptionItem struct {
	Kind         string `json:"kind"`
	Code         string `json:"code"`
	Status       string `json:"status"`
	CustomerID   *int   `json:"customerId,omitempty"`
	CustomerName string `json:"customerName,omitempty"`
	WatchID      *int   `json:"watchId,omitempty"`
	MailID       *int   `json:"mailId,omitempty"`
	CheckState   string `json:"checkState,omitempty"`
	Attempts     *int   `json:"attempts,omitempty"`
	At           int64  `json:"at"`
}

func (a *adminServer) exceptions(w http.ResponseWriter, r *http.Request, user administrator) {
	q := r.URL.Query()
	kind := strings.TrimSpace(q.Get("kind"))
	switch kind {
	case "", "all", "delivery_issue", "stale", "provider_error", "mail_failed":
	default:
		problem(w, 400, "Categoria de exceção inválida.")
		return
	}
	if kind == "all" {
		kind = ""
	}
	staleDays := 7
	if raw := strings.TrimSpace(q.Get("staleDays")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 90 {
			problem(w, 400, "Dias sem movimentação deve estar entre 1 e 90.")
			return
		}
		staleDays = v
	}
	index, _ := strconv.Atoi(q.Get("page"))
	if index < 1 {
		index = 1
	}
	if index > 1000000 {
		problem(w, 400, "Página inválida.")
		return
	}
	const size = 15
	cutoff := time.Now().Unix() - int64(staleDays)*86400

	const unionSQL = `
		SELECT 'delivery_issue' AS kind, s.code AS code, s.status AS status,
			(SELECT w.customer_id FROM tracking_watches w JOIN customers c ON c.id=w.customer_id WHERE w.code=s.code ORDER BY c.active DESC, w.id ASC LIMIT 1) AS customer_id,
			(SELECT c.name FROM tracking_watches w JOIN customers c ON c.id=w.customer_id WHERE w.code=s.code ORDER BY c.active DESC, w.id ASC LIMIT 1) AS customer_name,
			(SELECT w.id FROM tracking_watches w JOIN customers c ON c.id=w.customer_id WHERE w.code=s.code ORDER BY c.active DESC, w.id ASC LIMIT 1) AS watch_id,
			NULL AS mail_id, '' AS check_state, NULL AS attempts, s.updated AS at
		FROM shipments s
		WHERE s.status IN ('falha_na_entrega','ocorrencia')
		UNION ALL
		SELECT 'stale' AS kind, w.code AS code, w.last_status AS status,
			w.customer_id, c.name, w.id, NULL, w.check_state, NULL, movement.at AS at
		FROM tracking_watches w
		JOIN customers c ON c.id=w.customer_id
		JOIN shipments s ON s.code=w.code
		JOIN (SELECT sh.code, max(unixepoch(e.value ->> 'data_hora')) AS at FROM shipments sh, json_each(sh.summary,'$.eventos') e GROUP BY sh.code) movement ON movement.code=w.code
		WHERE w.enabled=1 AND c.active=1 AND w.last_status NOT IN ('','entregue')
			AND s.status NOT IN ('entregue','sem_informacoes','desconhecido') AND movement.at <= ?
		UNION ALL
		SELECT 'provider_error' AS kind, w.code AS code, w.last_status AS status,
			w.customer_id, c.name, w.id, NULL, w.check_state, NULL, w.last_check AS at
		FROM tracking_watches w
		JOIN customers c ON c.id=w.customer_id
		WHERE w.enabled=1 AND c.active=1 AND w.check_state IN ('limited','unavailable')
		UNION ALL
		SELECT 'mail_failed' AS kind, m.code AS code, m.status AS status,
			m.customer_id, c.name, m.watch_id, m.id, '', m.attempts, m.created AS at
		FROM mail_outbox m
		JOIN customers c ON c.id=m.customer_id
		WHERE m.state='failed'`

	var counts struct {
		DeliveryIssue int `json:"deliveryIssue"`
		Stale         int `json:"stale"`
		ProviderError int `json:"providerError"`
		MailFailed    int `json:"mailFailed"`
	}
	var total int
	var items []exceptionItem
	ctx := r.Context()
	err := a.transact(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT kind,count(*) FROM (`+unionSQL+`) GROUP BY kind`, cutoff)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var c int
			if err := rows.Scan(&k, &c); err != nil {
				_ = rows.Close()
				return err
			}
			switch k {
			case "delivery_issue":
				counts.DeliveryIssue = c
			case "stale":
				counts.Stale = c
			case "provider_error":
				counts.ProviderError = c
			case "mail_failed":
				counts.MailFailed = c
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM (`+unionSQL+`) WHERE (?='' OR kind=?)`, cutoff, kind, kind).Scan(&total); err != nil {
			return err
		}
		items, err = records(ctx, tx, `SELECT kind,code,status,customer_id,customer_name,watch_id,mail_id,check_state,attempts,at
			FROM (`+unionSQL+`) WHERE (?='' OR kind=?) ORDER BY at DESC, code ASC, kind, watch_id, mail_id LIMIT ? OFFSET ?`,
			func(s scanner) (exceptionItem, error) {
				var it exceptionItem
				var cid, wid, mid, att sql.NullInt64
				var cname sql.NullString
				if err := s.Scan(&it.Kind, &it.Code, &it.Status, &cid, &cname, &wid, &mid, &it.CheckState, &att, &it.At); err != nil {
					return it, err
				}
				if cid.Valid && user.Role != "viewer" {
					v := int(cid.Int64)
					it.CustomerID = &v
				}
				if cname.Valid && user.Role != "viewer" {
					it.CustomerName = cname.String
				}
				if wid.Valid {
					v := int(wid.Int64)
					it.WatchID = &v
				}
				if mid.Valid {
					v := int(mid.Int64)
					it.MailID = &v
				}
				if att.Valid {
					v := int(att.Int64)
					it.Attempts = &v
				}
				return it, nil
			}, cutoff, kind, kind, size, (index-1)*size)
		return err
	})
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{
		"counts": counts,
		"items":  items,
		"total":  total,
		"page":   index,
		"size":   size,
	})
}
