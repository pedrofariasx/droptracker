package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func withCORS(next http.Handler, configured string) (http.Handler, error) {
	if strings.TrimSpace(configured) == "" {
		return next, nil
	}
	allowed := make(map[string]bool)
	for _, item := range strings.Split(configured, ",") {
		origin := strings.TrimSpace(item)
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.Contains(u.Host, "*") || origin != u.Scheme+"://"+u.Host {
			return nil, fmt.Errorf("CORS_ALLOWED_ORIGINS: origem invalida %q; use http(s)://host[:porta]", origin)
		}
		allowed[origin] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		method := r.Header.Get("Access-Control-Request-Method")
		w.Header().Add("Vary", "Origin")
		if r.Method == http.MethodOptions {
			w.Header().Add("Vary", "Access-Control-Request-Method")
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			if origin != "" && method != "" {
				if !allowed[origin] || method != http.MethodGet {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				for _, header := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
					switch strings.ToLower(strings.TrimSpace(header)) {
					case "", "accept", "content-type":
					default:
						w.WriteHeader(http.StatusForbidden)
						return
					}
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", http.MethodGet)
				w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if r.Method == http.MethodGet && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		next.ServeHTTP(w, r)
	}), nil
}
