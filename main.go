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
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := &http.Server{
		Addr: addr, Handler: routes(cainiaoLookup(client, trackingEndpoint, mode)),
		ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second,
		IdleTimeout: time.Minute,
	}
	log.Printf("API de rastreio em http://%s", addr)
	return server.ListenAndServe()
}

func loadStatusMode(getenv func(string) (string, bool), path string) (string, error) {
	mode, set := getenv("STATUS_MODE")
	if !set {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("ler %s: %w", path, err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			key, value, ok := strings.Cut(line, "=")
			if ok && strings.TrimSpace(key) == "STATUS_MODE" {
				mode = strings.TrimSpace(value)
				set = true
			}
		}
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

func routes(lookup func(context.Context, string) (json.RawMessage, error)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /rastreio/{codigo}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Language", trackingLocale)
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, message string) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"erro": message})
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Allow", http.MethodGet)
			fail(http.StatusMethodNotAllowed, "use GET para consultar")
			return
		}
		code := strings.ToUpper(r.PathValue("codigo"))
		if !trackingCode.MatchString(code) {
			fail(http.StatusBadRequest, "código de rastreio inválido")
			return
		}
		result, err := lookup(r.Context(), code)
		switch {
		case errors.Is(err, context.Canceled):
			return
		case errors.Is(err, context.DeadlineExceeded):
			fail(http.StatusGatewayTimeout, "Cainiao não concluiu a consulta a tempo")
		case errors.Is(err, errLimited):
			fail(http.StatusTooManyRequests, "Cainiao limitou as consultas")
		case err != nil:
			log.Printf("falha na consulta: %s", strings.ReplaceAll(err.Error(), code, "[codigo]"))
			fail(http.StatusBadGateway, "Cainiao indisponível ou resposta inesperada")
		default:
			_, _ = w.Write(result)
		}
	})
	return mux
}
