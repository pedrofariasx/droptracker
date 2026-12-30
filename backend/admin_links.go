package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed assets/droptracker-simbolo.svg
var brandSymbolSVG string

var publicTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

type publicLinkRow struct {
	ID        int    `json:"id"`
	Code      string `json:"code"`
	WatchID   *int   `json:"watchId"`
	StoreName string `json:"storeName"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
	RevokedAt *int64 `json:"revokedAt"`
	Active    bool   `json:"active"`
	URL       string `json:"url,omitempty"`
}

func generatePublicToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func (a *adminServer) ensureWatchPublicToken(ctx context.Context, watchID int, code, storeName string, autoCreate bool, now time.Time) (string, error) {
	var token string
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var existing string
		var expires int64
		err := tx.QueryRowContext(ctx, `SELECT token,expires_at FROM public_links WHERE watch_id=? AND revoked_at IS NULL`, watchID).Scan(&existing, &expires)
		if err == nil && expires > now.Unix() {
			token = existing
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !autoCreate {
			return nil
		}
		if err == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE public_links SET revoked_at=? WHERE watch_id=? AND revoked_at IS NULL`, now.Unix(), watchID); err != nil {
				return err
			}
		}
		tok, err := generatePublicToken()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO public_links(token,code,watch_id,store_name,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
			tok, code, watchID, storeName, now.Unix(), now.Add(90*24*time.Hour).Unix()); err != nil {
			return err
		}
		token = tok
		return nil
	})
	return token, err
}

func (a *adminServer) listPublicLinks(w http.ResponseWriter, r *http.Request, _ administrator) {
	q := r.URL.Query()
	code := strings.ToUpper(strings.TrimSpace(q.Get("code")))
	var watchID int
	if raw := strings.TrimSpace(q.Get("watchId")); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id < 1 {
			problem(w, 400, "Vínculo inválido.")
			return
		}
		watchID = id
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
	now := time.Now().Unix()
	base := a.publicBaseURL()
	var total int
	var items []publicLinkRow
	err := a.transact(r.Context(), func(tx *sql.Tx) error {
		where := `(?='' OR code=?) AND (?=0 OR watch_id=?)`
		if q.Get("scope") == "standalone" {
			where += ` AND watch_id IS NULL`
		}
		args := []any{code, code, watchID, watchID}
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM public_links WHERE "+where, args...).Scan(&total); err != nil {
			return err
		}
		var err error
		items, err = records(r.Context(), tx, `SELECT id,token,code,watch_id,store_name,created_at,expires_at,revoked_at FROM public_links WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, func(s scanner) (publicLinkRow, error) {
			var v publicLinkRow
			var tok string
			var wID sql.NullInt64
			var revoked sql.NullInt64
			if err := s.Scan(&v.ID, &tok, &v.Code, &wID, &v.StoreName, &v.CreatedAt, &v.ExpiresAt, &revoked); err != nil {
				return v, err
			}
			if wID.Valid {
				id := int(wID.Int64)
				v.WatchID = &id
			}
			if revoked.Valid {
				r := revoked.Int64
				v.RevokedAt = &r
			}
			v.Active = v.RevokedAt == nil && v.ExpiresAt > now
			if v.Active {
				v.URL = base + "/t/" + tok
			}
			return v, nil
		}, append(args, size, (index-1)*size)...)
		return err
	})
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 200, map[string]any{"items": items, "total": total, "page": index, "size": size})
}

func (a *adminServer) createPublicLink(w http.ResponseWriter, r *http.Request, u administrator) {
	var in struct {
		Code    string `json:"code"`
		WatchID *int   `json:"watchId"`
		TTLDays *int   `json:"ttlDays"`
		Rotate  bool   `json:"rotate"`
	}
	if !payload(w, r, &in) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !trackingCode.MatchString(code) {
		problem(w, 400, "Código de rastreamento inválido.")
		return
	}
	ttlDays := 90
	if in.TTLDays != nil {
		if *in.TTLDays < 1 || *in.TTLDays > 90 {
			problem(w, 400, "Validade deve ser entre 1 e 90 dias.")
			return
		}
		ttlDays = *in.TTLDays
	}
	if in.WatchID != nil && *in.WatchID < 1 {
		problem(w, 400, "Vínculo inválido.")
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()
	var item publicLinkRow
	var missingWatch, mismatchCode bool
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var storeName string
		if in.WatchID != nil {
			var watchCode, customerStore string
			err := tx.QueryRowContext(ctx, `SELECT w.code,c.store FROM tracking_watches w JOIN customers c ON c.id=w.customer_id WHERE w.id=?`, *in.WatchID).Scan(&watchCode, &customerStore)
			if errors.Is(err, sql.ErrNoRows) {
				missingWatch = true
				return err
			}
			if err != nil {
				return err
			}
			if watchCode != code {
				mismatchCode = true
				return sql.ErrNoRows
			}
			storeName = strings.TrimSpace(customerStore)
		}
		if storeName == "" {
			if err := tx.QueryRowContext(ctx, `SELECT store_name FROM settings WHERE id=1`).Scan(&storeName); err != nil {
				return err
			}
			storeName = strings.TrimSpace(storeName)
		}
		if in.WatchID != nil {
			var existingID int
			var existingTok string
			var existingCreated, existingExpires int64
			var existingStore string
			err := tx.QueryRowContext(ctx, `SELECT id,token,store_name,created_at,expires_at FROM public_links WHERE watch_id=? AND revoked_at IS NULL`, *in.WatchID).Scan(&existingID, &existingTok, &existingStore, &existingCreated, &existingExpires)
			if err == nil {
				if !in.Rotate && existingExpires > now {
					wID := *in.WatchID
					item = publicLinkRow{
						ID: existingID, Code: code, WatchID: &wID, StoreName: existingStore,
						CreatedAt: existingCreated, ExpiresAt: existingExpires, Active: true,
						URL: a.publicBaseURL() + "/t/" + existingTok,
					}
					return nil
				}
				if _, err := tx.ExecContext(ctx, `UPDATE public_links SET revoked_at=? WHERE id=?`, now, existingID); err != nil {
					return err
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		} else if in.Rotate {
			if _, err := tx.ExecContext(ctx, `UPDATE public_links SET revoked_at=? WHERE code=? AND watch_id IS NULL AND revoked_at IS NULL`, now, code); err != nil {
				return err
			}
		} else {
			var token string
			err := tx.QueryRowContext(ctx, `SELECT id,token,store_name,created_at,expires_at FROM public_links WHERE code=? AND watch_id IS NULL AND revoked_at IS NULL AND expires_at>? ORDER BY id DESC LIMIT 1`, code, now).Scan(&item.ID, &token, &item.StoreName, &item.CreatedAt, &item.ExpiresAt)
			if err == nil {
				item.Code, item.Active, item.URL = code, true, a.publicBaseURL()+"/t/"+token
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		tok, err := generatePublicToken()
		if err != nil {
			return err
		}
		expiresAt := now + int64(ttlDays)*86400
		var id int
		if err := tx.QueryRowContext(ctx, `INSERT INTO public_links(token,code,watch_id,store_name,created_by,created_at,expires_at) VALUES(?,?,?,?,?,?,?) RETURNING id`,
			tok, code, in.WatchID, storeName, u.ID, now, expiresAt).Scan(&id); err != nil {
			return err
		}
		if err := audit(ctx, tx, u.Email, "public_link_create", id, 201); err != nil {
			return err
		}
		item = publicLinkRow{
			ID: id, Code: code, WatchID: in.WatchID, StoreName: storeName,
			CreatedAt: now, ExpiresAt: expiresAt, Active: true,
			URL: a.publicBaseURL() + "/t/" + tok,
		}
		return nil
	})
	if missingWatch {
		problem(w, 404, "Vínculo de monitoramento não encontrado.")
		return
	}
	if mismatchCode {
		problem(w, 409, "O vínculo informado não pertence ao código selecionado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	reply(w, 201, item)
}

func (a *adminServer) revokePublicLink(w http.ResponseWriter, r *http.Request, u administrator) {
	id, ok := resourceID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()
	var missing, alreadyRevoked bool
	err := a.transact(ctx, func(tx *sql.Tx) error {
		var revoked sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT revoked_at FROM public_links WHERE id=?`, id).Scan(&revoked)
		if errors.Is(err, sql.ErrNoRows) {
			missing = true
			return err
		}
		if err != nil {
			return err
		}
		if revoked.Valid {
			alreadyRevoked = true
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE public_links SET revoked_at=? WHERE id=?`, now, id); err != nil {
			return err
		}
		return audit(ctx, tx, u.Email, "public_link_revoke", id, 204)
	})
	if missing {
		problem(w, 404, "Link público não encontrado.")
		return
	}
	if err != nil {
		databaseFailure(w)
		return
	}
	_ = alreadyRevoked
	w.WriteHeader(204)
}

type publicEventView struct {
	When        string
	Description string
}

type publicPageView struct {
	Found       bool
	BrandSymbol template.HTML
	StoreName   string
	Code        string
	Status      string
	StatusLabel string
	StatusTone  string
	Description string
	UpdatedText string
	HasShipment bool
	Events      []publicEventView
	Locale      string
}

var publicPageTemplate = template.Must(template.New("public-tracking").Parse(`<!doctype html>
<html lang="{{.Locale}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>{{if .Found}}{{.Code}} · {{.StoreName}}{{else}}Link indisponível · DropTracker{{end}}</title>
<style>
:root{color-scheme:dark;--bg:#141716;--surface:#1b201e;--line:#303a35;--fg:#edf2ee;--muted:#aab8b0;--green:#59dda7;--amber:#edbf7d;--red:#ffa29c;--blue:#9cbcf3}
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;background:radial-gradient(circle at top right,#1d2e26 0%,var(--bg) 52%);color:var(--fg);font-family:system-ui,-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;font-size:15px;line-height:1.5;display:grid;place-items:start center;padding:28px 16px 48px}
.wrap{width:min(100%,680px);display:grid;gap:18px}
.head{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap}
.brand{display:flex;align-items:center;gap:11px;min-width:0}
.mark{width:38px;height:38px;border-radius:10px;background:#1e342a;border:1px solid #335746;display:grid;place-items:center;padding:6px;flex:none}
.mark svg{width:100%;height:100%;display:block}
.brand strong{display:block;font-size:18px;letter-spacing:-.02em;overflow-wrap:anywhere}
.brand span{display:block;font-size:12px;color:var(--muted)}
.card{background:var(--surface);border:1px solid var(--line);border-radius:14px;padding:20px;display:grid;gap:16px}
.summary-top{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;flex-wrap:wrap}
.code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:20px;font-weight:800;letter-spacing:.01em;margin:0;overflow-wrap:anywhere}
.subtitle{margin:4px 0 0;color:var(--muted);font-size:14px}
.badge{display:inline-flex;align-items:center;gap:7px;padding:5px 11px;border-radius:999px;font-size:12px;font-weight:700;white-space:nowrap;background:#2b3630;color:#d1ddd4}
.badge i{width:7px;height:7px;border-radius:50%;background:currentColor;display:inline-block}
.badge.green{background:#244334;color:#9becc1}
.badge.amber{background:#423525;color:#f5cb91}
.badge.red{background:#482e2d;color:#ffb6b1}
.badge.blue{background:#29394c;color:#b7d1fc}
.meta{display:flex;flex-wrap:wrap;gap:14px 28px;border-top:1px solid var(--line);padding-top:14px;font-size:13px;color:var(--muted)}
.meta strong{display:block;color:var(--fg);font-size:14px;margin-top:2px}
.timeline{list-style:none;margin:0;padding:0;display:grid}
.timeline li{position:relative;padding:4px 0 18px 20px;border-left:1px solid #3f6253;margin-left:5px}
.timeline li:last-child{padding-bottom:2px}
.timeline li::before{content:"";position:absolute;left:-5px;top:9px;width:9px;height:9px;border-radius:50%;background:var(--green)}
.timeline time{display:block;font-size:12px;color:var(--muted)}
.timeline strong{display:block;font-size:14px;margin-top:2px}
.empty{padding:18px;border-radius:10px;background:#161b19;border:1px dashed var(--line);color:var(--muted);font-size:14px}
.foot{font-size:12px;color:var(--muted);text-align:center}
</style>
</head>
<body>
<main class="wrap">
  <header class="head">
    <div class="brand">
      <div class="mark" aria-hidden="true">{{.BrandSymbol}}</div>
      <div>
        <strong>{{.StoreName}}</strong>
        <span>Acompanhamento de entrega</span>
      </div>
    </div>
  </header>
  {{if not .Found}}
  <section class="card">
    <h1 class="code">Link indisponível</h1>
    <p class="subtitle">Este link de acompanhamento não existe, expirou ou foi desativado pela loja.</p>
  </section>
  {{else}}
  <section class="card">
    <div class="summary-top">
      <div>
        <h1 class="code">{{.Code}}</h1>
        <p class="subtitle">{{.Description}}</p>
      </div>
      <span class="badge {{.StatusTone}}"><i></i>{{.StatusLabel}}</span>
    </div>
    <div class="meta">
      <div>Última atualização<strong>{{.UpdatedText}}</strong></div>
    </div>
  </section>
  <section class="card">
    <h2 style="margin:0;font-size:16px">Histórico da entrega</h2>
    {{if not .HasShipment}}
      <div class="empty">Aguardando primeira atualização da transportadora.</div>
    {{else if not .Events}}
      <div class="empty">Ainda não há marcos confirmados para exibir.</div>
    {{else}}
      <ol class="timeline">
        {{range .Events}}
        <li>
          <time>{{.When}}</time>
          <strong>{{.Description}}</strong>
        </li>
        {{end}}
      </ol>
    {{end}}
  </section>
  {{end}}
  <footer class="foot">DropTracker · Visualização pública sem dados pessoais</footer>
</main>
</body>
</html>`))

func publicStatusMeta(status string, locale language) (string, string) {
	switch status {
	case "entregue":
		return locale.text("Entregue", "Delivered"), "green"
	case "saiu_para_entrega":
		return locale.text("Saiu para entrega", "Out for delivery"), "blue"
	case "em_transito":
		return locale.text("Em trânsito", "In transit"), "blue"
	case "coletado":
		return locale.text("Coletado", "Picked up"), "blue"
	case "falha_na_entrega":
		return locale.text("Falha na entrega", "Delivery failed"), "red"
	case "ocorrencia":
		return locale.text("Ocorrência", "Exception"), "amber"
	case "sem_informacoes":
		return locale.text("Sem informações", "No updates yet"), "neutral"
	default:
		return locale.text("Aguardando atualização", "Pending update"), "neutral"
	}
}

func (a *adminServer) publicPage() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")

		token := r.PathValue("token")
		view := publicPageView{
			BrandSymbol: template.HTML(brandSymbolSVG),
			StoreName:   "DropTracker",
			Locale:      string(a.locale),
		}
		if !publicTokenPattern.MatchString(token) {
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				_ = publicPageTemplate.Execute(w, view)
			}
			return
		}
		ctx := r.Context()
		now := time.Now().Unix()
		var code, storeName string
		var summaryRaw []byte
		var updatedAt sql.NullInt64
		err := a.db.QueryRowContext(ctx, `SELECT l.code,
			coalesce(nullif(c.store,''), nullif(l.store_name,''), nullif(s.store_name,''), 'DropTracker'),
			sh.summary, sh.updated
			FROM public_links l
			JOIN settings s ON s.id=1
			LEFT JOIN tracking_watches w ON w.id=l.watch_id
			LEFT JOIN customers c ON c.id=w.customer_id
			LEFT JOIN shipments sh ON sh.code=l.code
			WHERE l.token=? AND l.revoked_at IS NULL AND l.expires_at>?`, token, now).Scan(&code, &storeName, &summaryRaw, &updatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				_ = publicPageTemplate.Execute(w, view)
			}
			return
		}
		if err != nil {
			http.Error(w, "Serviço temporariamente indisponível.", http.StatusServiceUnavailable)
			return
		}
		view.Found = true
		view.StoreName = storeName
		view.Code = code
		view.UpdatedText = a.locale.text("Aguardando primeira leitura", "Waiting for first check")
		if updatedAt.Valid {
			view.UpdatedText = time.Unix(updatedAt.Int64, 0).UTC().Format("02/01/2006 15:04 UTC")
		}
		var summary trackingSummary
		if len(summaryRaw) > 0 && json.Unmarshal(summaryRaw, &summary) == nil && summary.Code != "" {
			view.HasShipment = true
			summary.Destination = "" // Never derive public text from provider-supplied locality prefixes.
			safe := summary.customerView(a.locale)
			view.Status = safe.Status
			view.Description = safe.Description
			view.StatusLabel, view.StatusTone = publicStatusMeta(safe.Status, a.locale)
			for _, ev := range safe.Events {
				when := a.locale.text("Data não informada", "Time unavailable")
				if ev.At != nil {
					when = ev.At.UTC().Format("02/01/2006 15:04 UTC")
				}
				view.Events = append(view.Events, publicEventView{When: when, Description: ev.Description})
			}
		} else {
			view.StatusLabel, view.StatusTone = publicStatusMeta("", a.locale)
			view.Description = a.locale.text("Aguardando primeira atualização da transportadora", "Waiting for first carrier update")
		}
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_ = publicPageTemplate.Execute(w, view)
		}
	})
}
