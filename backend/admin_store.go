package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type lookupFunc func(context.Context, string) (json.RawMessage, error)

type adminServer struct {
	db                *sql.DB
	lookup            lookupFunc
	origin, publicURL string
	assets, mode      string
	locale            language
	secure            bool
	dummy             []byte
	setupDigest       [32]byte
	setupExpires      time.Time
	queue             chan observation
	done              chan struct{}
	dropped           atomic.Uint64
	loginMu           sync.Mutex
	loginWindow       time.Time
	loginCount        int
	smtpTestMu        sync.Mutex
	smtpTestWindow    time.Time
	smtpTestCount     int
	mail              *smtpConfig
	sendTestMail      func(context.Context, string, string) error
	watchInterval     time.Duration
	stopWatch         context.CancelFunc
	watchDone         chan struct{}
}

func (a *adminServer) publicBaseURL() string {
	if a.publicURL != "" {
		return a.publicURL
	}
	return a.origin
}

type observation struct {
	source  string
	status  int
	elapsed time.Duration
	summary json.RawMessage
}

func validateOrigin(raw, name string) (bool, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || raw != u.Scheme+"://"+u.Host {
		return false, fmt.Errorf("%s deve ser a origem exata, sem barra final", name)
	}
	secure := u.Scheme == "https"
	ip := net.ParseIP(u.Hostname())
	if !secure && !(u.Scheme == "http" && (u.Hostname() == "localhost" || ip.IsLoopback())) {
		return false, fmt.Errorf("%s exige HTTPS fora de loopback", name)
	}
	return secure, nil
}

func (a *adminServer) allowsOrigin(raw string) bool {
	if raw == a.origin {
		return true
	}
	configured, _ := url.Parse(a.origin)
	request, err := url.Parse(raw)
	if err != nil || configured == nil || request == nil || configured.Scheme != "http" || request.Scheme != "http" || request.User != nil {
		return false
	}
	loopbackHost := func(host string) bool {
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if host == "localhost" || host == "[::1]" || host == "::1" {
			return true
		}
		ip := net.ParseIP(host)
		return ip != nil && ip.IsLoopback()
	}
	if !loopbackHost(configured.Hostname()) || !loopbackHost(request.Hostname()) {
		return false
	}
	configuredPort, requestPort := configured.Port(), request.Port()
	if configuredPort == "" {
		configuredPort = "80"
	}
	if requestPort == "" {
		requestPort = "80"
	}
	return configuredPort == requestPort && (request.Hostname() == configured.Hostname() || (request.Hostname() == "localhost" || request.Hostname() == "127.0.0.1" || request.Hostname() == "::1") && (configured.Hostname() == "localhost" || configured.Hostname() == "127.0.0.1" || configured.Hostname() == "::1"))
}

func configureAdmin(lookup lookupFunc, mode string, locale language) (*adminServer, error) {
	settings := map[string]string{}
	for _, key := range []string{"ADMIN_ORIGIN", "ADMIN_DB", "ADMIN_ASSETS", "ADMIN_BOOTSTRAP_EMAIL", "PUBLIC_BASE_URL"} {
		value, _, err := envSetting(os.LookupEnv, ".env", key)
		if err != nil {
			return nil, err
		}
		settings[key] = value
	}
	if settings["ADMIN_ORIGIN"] == "" {
		return nil, nil
	}
	if settings["PUBLIC_BASE_URL"] != "" {
		if _, err := validateOrigin(settings["PUBLIC_BASE_URL"], "PUBLIC_BASE_URL"); err != nil {
			return nil, err
		}
	}
	mail, interval, err := loadNotificationConfig()
	if err != nil {
		return nil, err
	}
	path := settings["ADMIN_DB"]
	if path == "" {
		path = "data/admin.sqlite"
	}
	assets := settings["ADMIN_ASSETS"]
	if assets == "" {
		assets = "admin/dist"
	}
	a, err := openAdmin(path, settings["ADMIN_ORIGIN"], settings["ADMIN_BOOTSTRAP_EMAIL"], os.Getenv("ADMIN_BOOTSTRAP_PASSWORD"), lookup)
	if err != nil {
		return nil, err
	}
	a.publicURL = settings["PUBLIC_BASE_URL"]
	a.assets, a.mode, a.locale = assets, mode, locale
	a.mail, a.watchInterval = mail, interval
	if mail != nil {
		a.sendTestMail = mail.sendTest
		var ctx context.Context
		ctx, a.stopWatch = context.WithCancel(context.Background())
		a.watchDone = make(chan struct{})
		go a.watch(ctx)
	}
	return a, nil
}

func openAdmin(path, origin, email, password string, lookup lookupFunc) (*adminServer, error) {
	secure, err := validateOrigin(origin, "ADMIN_ORIGIN")
	if err != nil {
		return nil, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(2000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(adminSchema); err != nil {
		return nil, err
	}
	if err = migrateSettings(db); err != nil {
		return nil, err
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM administrators").Scan(&count); err != nil {
		return nil, err
	}
	if count == 0 && (email != "" || password != "") {
		email = normalizeEmail(email)
		if !validEmail(email) || !validPassword(password) {
			return nil, errors.New("configure ADMIN_BOOTSTRAP_EMAIL e ADMIN_BOOTSTRAP_PASSWORD (12 a 72 bytes) para criar o primeiro administrador")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		if _, err = db.Exec("INSERT INTO administrators(email,name,role,password,active) SELECT ?,?,?,?,1 WHERE NOT EXISTS (SELECT 1 FROM administrators)", email, "Administrador", "owner", hash); err != nil {
			return nil, err
		}
		count = 1
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("unused account placeholder"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	a := &adminServer{db: db, lookup: lookup, origin: origin, secure: secure, dummy: dummy, queue: make(chan observation, 128), done: make(chan struct{})}
	if count == 0 {
		var random [24]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, err
		}
		code := base64.RawURLEncoding.EncodeToString(random[:])
		a.setupDigest = sha256.Sum256([]byte(code))
		a.setupExpires = time.Now().Add(30 * time.Minute)
		log.Printf("admin: código de configuração inicial (válido por 30 minutos, uso único): %s", code)
	}
	go a.collect()
	ready = true
	return a, nil
}

func migrateSettings(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(settings)")
	if err != nil {
		return err
	}
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	if !cols["store_name"] {
		if _, err := db.Exec(`ALTER TABLE settings ADD COLUMN store_name TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !cols["auto_public_link"] {
		if _, err := db.Exec(`ALTER TABLE settings ADD COLUMN auto_public_link INTEGER NOT NULL DEFAULT 1`); err != nil {
			return err
		}
	}
	return nil
}

const adminSchema = `
CREATE TABLE IF NOT EXISTS administrators (id INTEGER PRIMARY KEY, email TEXT UNIQUE NOT NULL, name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('owner','operator','viewer')), password BLOB NOT NULL, active INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (digest BLOB PRIMARY KEY, admin_id INTEGER NOT NULL REFERENCES administrators(id), expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT UNIQUE NOT NULL, store TEXT NOT NULL, active INTEGER NOT NULL, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS shipments (code TEXT PRIMARY KEY, status TEXT NOT NULL, summary BLOB NOT NULL, first_seen INTEGER NOT NULL, updated INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS shipments_updated ON shipments(updated);
CREATE TABLE IF NOT EXISTS requests (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, origin TEXT NOT NULL, status INTEGER NOT NULL, latency REAL NOT NULL);
CREATE INDEX IF NOT EXISTS requests_at ON requests(at);
CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, target INTEGER NOT NULL, status INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS audit_at ON audit(at);
CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY CHECK(id=1), refresh INTEGER NOT NULL, store_name TEXT NOT NULL DEFAULT '', auto_public_link INTEGER NOT NULL DEFAULT 1);
INSERT OR IGNORE INTO settings(id, refresh) VALUES (1, 60);
CREATE TABLE IF NOT EXISTS tracking_watches (id INTEGER PRIMARY KEY AUTOINCREMENT, customer_id INTEGER NOT NULL REFERENCES customers(id), code TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, last_status TEXT NOT NULL DEFAULT '', last_check INTEGER NOT NULL DEFAULT 0, next_check INTEGER NOT NULL DEFAULT 0, check_state TEXT NOT NULL DEFAULT '', UNIQUE(customer_id,code));
CREATE INDEX IF NOT EXISTS watches_due ON tracking_watches(enabled,next_check);
CREATE TABLE IF NOT EXISTS mail_outbox (id INTEGER PRIMARY KEY AUTOINCREMENT, watch_id INTEGER REFERENCES tracking_watches(id) ON DELETE SET NULL, customer_id INTEGER NOT NULL REFERENCES customers(id), code TEXT NOT NULL, status TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'queued', attempts INTEGER NOT NULL DEFAULT 0, next_attempt INTEGER NOT NULL, created INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS mail_due ON mail_outbox(state,next_attempt);
CREATE INDEX IF NOT EXISTS mail_customer ON mail_outbox(customer_id,id);
CREATE INDEX IF NOT EXISTS mail_watch ON mail_outbox(watch_id,state,id);
CREATE TABLE IF NOT EXISTS public_links (id INTEGER PRIMARY KEY AUTOINCREMENT, token TEXT UNIQUE NOT NULL, code TEXT NOT NULL, watch_id INTEGER REFERENCES tracking_watches(id) ON DELETE CASCADE, store_name TEXT NOT NULL DEFAULT '', created_by INTEGER REFERENCES administrators(id) ON DELETE SET NULL, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL, revoked_at INTEGER);
CREATE INDEX IF NOT EXISTS public_links_code ON public_links(code);
CREATE UNIQUE INDEX IF NOT EXISTS public_links_active_watch ON public_links(watch_id) WHERE watch_id IS NOT NULL AND revoked_at IS NULL;`

func (a *adminServer) enqueue(o observation) {
	// The public API never waits for telemetry or retains an unbounded queue.
	if len(o.summary) > 256<<10 {
		o.summary = nil
	}
	select {
	case a.queue <- o:
	default:
		a.dropped.Add(1)
	}
}

func (a *adminServer) close() {
	if a.stopWatch != nil {
		a.stopWatch()
		<-a.watchDone
	}
	close(a.queue)
	<-a.done
	_ = a.db.Close()
}

func (a *adminServer) collect() {
	defer close(a.done)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	prune := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		now := time.Now()
		cut := now.AddDate(0, 0, -90).Unix()
		for _, item := range []struct {
			q    string
			args []any
		}{
			{"DELETE FROM requests WHERE at < ?", []any{cut}},
			{"DELETE FROM shipments WHERE updated < ?", []any{cut}},
			{"DELETE FROM sessions WHERE expires <= ?", []any{now.Unix()}},
			{"DELETE FROM mail_outbox WHERE created < ?", []any{cut}},
			{"DELETE FROM public_links WHERE expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?)", []any{cut, cut}},
		} {
			if _, err := a.db.ExecContext(ctx, item.q, item.args...); err != nil {
				log.Print("admin: falha na limpeza de registros")
			}
		}
	}
	prune()
	for {
		select {
		case <-ticker.C:
			prune()
		case o, ok := <-a.queue:
			if !ok {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := a.transact(ctx, func(tx *sql.Tx) error { return recordObservation(ctx, tx, o) }); err != nil {
				a.dropped.Add(1)
			}
			cancel()
		}
	}
}

func (a *adminServer) transact(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func recordObservation(ctx context.Context, tx *sql.Tx, o observation) error {
	at := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, "INSERT INTO requests(at,origin,status,latency) VALUES(?,?,?,?)", at, o.source, o.status, float64(o.elapsed)/float64(time.Millisecond)); err != nil {
		return err
	}
	if len(o.summary) == 0 {
		return nil
	}
	var s struct {
		Code   string `json:"codigo"`
		Status string `json:"status"`
	}
	if json.Unmarshal(o.summary, &s) != nil || !trackingCode.MatchString(s.Code) || s.Status == "" {
		return fmt.Errorf("resumo de rastreio invalido")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO shipments VALUES(?,?,?,?,?) ON CONFLICT(code) DO UPDATE SET status=excluded.status, summary=excluded.summary, updated=excluded.updated`, s.Code, s.Status, []byte(o.summary), at, at)
	return err
}

func audit(ctx context.Context, tx *sql.Tx, actor, action string, target, status int) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO audit(at,actor,action,target,status) VALUES(?,?,?,?,?)", time.Now().Unix(), actor, action, target, status)
	return err
}
