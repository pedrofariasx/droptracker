package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

var trackingCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{4,49}$`)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	mode, err := loadStatusMode(os.LookupEnv, ".env")
	if err != nil {
		return err
	}
	origins, _, err := envSetting(os.LookupEnv, ".env", "CORS_ALLOWED_ORIGINS")
	if err != nil {
		return err
	}
	locale, err := loadLocale(os.LookupEnv, ".env")
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	addr, _, err := envSetting(os.LookupEnv, ".env", "ADDR")
	if err != nil {
		return err
	}
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	lookup := cainiaoLookup(client, trackingEndpoint, mode, locale)
	admin, err := configureAdmin(lookup, mode, locale)
	if err != nil {
		return err
	}
	var record func(observation)
	if admin != nil {
		defer admin.close()
		record = admin.enqueue
	}
	handler, err := withCORS(trackingRoutes(lookup, locale, record), origins)
	if err != nil {
		return err
	}
	if admin != nil {
		root := http.NewServeMux()
		root.Handle("/", handler)
		root.Handle("GET /t/{token}", admin.publicPage())
		root.Handle("/admin/api/", admin.api())
		root.Handle("/admin/", admin.site())
		handler = root
	}
	server := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second,
		IdleTimeout: time.Minute,
	}
	log.Printf("API de rastreio em http://%s", addr)
	return server.ListenAndServe()
}

func loadStatusMode(getenv func(string) (string, bool), path string) (string, error) {
	mode, set, err := envSetting(getenv, path, "STATUS_MODE")
	if err != nil {
		return "", err
	}
	if !set {
		return "standard", nil
	}
	switch mode {
	case "standard", "customer":
		return mode, nil
	default:
		return "", errors.New("STATUS_MODE deve ser standard ou customer")
	}
}

func envSetting(getenv func(string) (string, bool), path, name string) (string, bool, error) {
	if value, ok := getenv(name); ok {
		return strings.TrimSpace(value), true, nil
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", false, fmt.Errorf("ler %s: %w", path, err)
	}
	var value string
	var set bool
	for _, line := range strings.Split(string(data), "\n") {
		key, raw, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == name {
			value, set = strings.TrimSpace(raw), true
		}
	}
	return value, set, nil
}

type language string

const (
	portuguese language = "pt-BR"
	english    language = "en-US"
)

func loadLocale(getenv func(string) (string, bool), path string) (language, error) {
	value, set, err := envSetting(getenv, path, "TRACKING_LANGUAGE")
	if err != nil {
		return "", err
	}
	if !set {
		return portuguese, nil
	}
	switch language(value) {
	case portuguese, english:
		return language(value), nil
	default:
		return "", errors.New("TRACKING_LANGUAGE deve ser pt-BR ou en-US")
	}
}

func (l language) text(pt, en string) string {
	if l == english {
		return en
	}
	return pt
}

func routes(lookup func(context.Context, string) (json.RawMessage, error), locale language) http.Handler {
	return trackingRoutes(lookup, locale, nil)
}

func trackingRoutes(lookup func(context.Context, string) (json.RawMessage, error), locale language, record func(observation)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /rastreio/{codigo}", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		obs := observation{source: "public", status: http.StatusOK}
		if record != nil {
			defer func() {
				if obs.status != 0 {
					obs.elapsed = time.Since(start)
					record(obs)
				}
			}()
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Language", string(locale))
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, message string) {
			obs.status = status
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"erro": message})
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Allow", http.MethodGet)
			fail(http.StatusMethodNotAllowed, locale.text("use GET para consultar", "use GET to look up a shipment"))
			return
		}
		code := strings.ToUpper(r.PathValue("codigo"))
		if !trackingCode.MatchString(code) {
			fail(http.StatusBadRequest, locale.text("código de rastreio inválido", "invalid tracking code"))
			return
		}
		result, err := lookup(r.Context(), code)
		switch {
		case errors.Is(err, context.Canceled):
			obs.status = 0
			return
		case errors.Is(err, context.DeadlineExceeded):
			fail(http.StatusGatewayTimeout, locale.text("o serviço de rastreio não respondeu a tempo", "the tracking service did not respond in time"))
		case errors.Is(err, errLimited):
			fail(http.StatusTooManyRequests, locale.text("o serviço de rastreio limitou as consultas", "the tracking service rate limit was reached"))
		case err != nil:
			log.Printf("falha na consulta: %s", strings.ReplaceAll(err.Error(), code, "[codigo]"))
			fail(http.StatusBadGateway, locale.text("serviço de rastreio indisponível ou resposta inesperada", "tracking service unavailable or unexpected response"))
		default:
			_, _ = w.Write(result)
			obs.summary = result
		}
	})
	return mux
}
