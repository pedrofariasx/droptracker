package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCainiaoLookup(t *testing.T) {
	const code = "EXEMPLO-001"
	for _, tc := range []struct {
		name, payload, status string
		upstream, want        int
	}{
		{"delivered", `{"success":true,"module":[{"mailNo":"` + code + `","status":"DELIVERED"}]}`, "entregue", 200, 200},
		{"no events", `{"success":true,"module":[{"mailNo":"` + code + `","detailList":[]}]}`, "sem_informacoes", 200, 200},
		{"unknown status", `{"success":true,"module":[{"mailNo":"` + code + `","status":"NEW_PROVIDER_STATUS"}]}`, "desconhecido", 200, 200},
		{"wrong code", `{"success":true,"module":[{"mailNo":"SOMEOTHER"}]}`, "", 200, 502},
		{"failure", `{"success":false}`, "", 200, 502},
		{"rate limit", "", "", 429, 429},
		{"non-json", `<html></html>`, "", 200, 502},
		{"forbidden", "", "", 403, 502},
		{"too large", strings.Repeat(" ", (2<<20)+1), "", 200, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.Method != http.MethodGet || r.URL.Path != "/global/detail.json" || q.Get("mailNos") != code || q.Get("lang") != "pt-BR" || q.Get("language") != "pt-BR" || r.Header.Get("Cookie") != "" || r.Header.Get("Accept") != "application/json" {
					t.Error("unexpected upstream request")
				}
				w.WriteHeader(tc.upstream)
				_, _ = w.Write([]byte(tc.payload))
			}))
			defer upstream.Close()
			res := httptest.NewRecorder()
			routes(cainiaoLookup(upstream.Client(), upstream.URL+"/global/detail.json", "standard", portuguese), portuguese).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/rastreio/"+code, nil))
			if res.Code != tc.want {
				t.Fatalf("status=%d body=%q; want status %d", res.Code, res.Body.String(), tc.want)
			}
			if tc.want == 200 {
				var got trackingSummary
				if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got.Code != code || got.Status != tc.status || got.Events == nil || got.Latest != nil || res.Header().Get("Content-Language") != "pt-BR" {
					t.Fatalf("unexpected response: %s, err=%v", res.Body.String(), err)
				}
			}
		})
	}
}

func TestEnglishTracking(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("lang") != "en-US" || q.Get("language") != "en-US" {
			t.Errorf("unexpected language parameters: %v", q)
		}
		_, _ = w.Write([]byte(`{"success":true,"module":[{"mailNo":"EXEMPLO-001","status":"DELIVERED","detailList":[{"actionCode":"GTMS_SIGNED","time":1798017393000}]}]}`))
	}))
	defer upstream.Close()
	h := routes(cainiaoLookup(upstream.Client(), upstream.URL, "customer", english), english)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rastreio/EXEMPLO-001", nil))
	var got trackingSummary
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || w.Header().Get("Content-Language") != "en-US" || got.Status != "entregue" || got.Description != "Order delivered" || got.Latest == nil || got.Latest.Description != "Order delivered" {
		t.Fatalf("unexpected English response: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rastreio/X", nil))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid tracking code") {
		t.Fatalf("unexpected English error: %d %s", w.Code, w.Body.String())
	}
}

func TestLoadLocale(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	noEnv := func(string) (string, bool) { return "", false }
	if got, err := loadLocale(noEnv, path); got != portuguese || err != nil {
		t.Fatalf("default language = %q, %v", got, err)
	}
	if err := os.WriteFile(path, []byte("TRACKING_LANGUAGE=en-US\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadLocale(noEnv, path); got != english || err != nil {
		t.Fatalf("file language = %q, %v", got, err)
	}
	if got, err := loadLocale(func(string) (string, bool) { return "pt-BR", true }, path); got != portuguese || err != nil {
		t.Fatalf("environment language = %q, %v", got, err)
	}
	if _, err := loadLocale(func(string) (string, bool) { return "xx-XX", true }, path); err == nil {
		t.Fatal("unsupported language was accepted")
	}
}

func TestCustomerTracking(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"module":[{"mailNo":"TEST123","status":"DELIVERED","statusDesc":"Entrega internacional","originCountry":"China","destCountry":"Brasil","destCpInfo":{"cpName":"Transportadora"},"latestTrace":{"actionCode":"CC_IM_SUCCESS","time":1798017394000,"standerdDesc":"Liberado pela alfândega"},"detailList":[{"actionCode":"GTMS_SIGNED","time":1798017393000,"standerdDesc":"Pacote internacional entregue"},{"actionCode":"GTMS_SIGNED","time":1798017393000,"desc":"Outro texto"},{"actionCode":"CC_EX_SUCCESS","time":1798017392000,"desc":"Exportação"}]}]}`))
	}))
	defer upstream.Close()
	res := httptest.NewRecorder()
	routes(cainiaoLookup(upstream.Client(), upstream.URL, "customer", portuguese), portuguese).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/rastreio/TEST123", nil))
	var got trackingSummary
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != 200 || got.Status != "entregue" || got.Total != 1 || got.Latest == nil || got.Latest.Description != "Pedido entregue" {
		t.Fatalf("unexpected customer response: %s", res.Body.String())
	}
	for _, absent := range []string{"China", "Brasil", "Transportadora", "internacional", "alfândega", "Exportação", "codigo_evento"} {
		if strings.Contains(res.Body.String(), absent) {
			t.Errorf("customer response exposed %q", absent)
		}
	}
}

func TestCustomerDetailedTimeline(t *testing.T) {
	var shipment cainiaoShipment
	for _, action := range []string{
		"GWMS_ACCEPT", "GWMS_PACKAGE", "GWMS_OUTBOUND", "CC_EX_SUCCESS", "LH_DEPART",
		"CC_IM_SUCCESS", "GTMS_ORDER_INFO_UPDATE", "GTMS_ACCEPT", "GTMS_SC_ARRIVE",
		"GTMS_SC_DEPART", "GTMS_DO_ARRIVE", "GTMS_DO_DEPART", "GTMS_SIGNED", "UNKNOWN",
	} {
		shipment.Details = append(shipment.Details, cainiaoEvent{
			Millis: 1798017394000 + int64(len(shipment.Details))*1000,
			Action: action, Localized: "[Cidade] Operação de exportação",
		})
	}
	want := []string{
		"Pedido entregue", "Pedido saiu para entrega", "Pacote no centro de distribuição local",
		"Pedido saiu de um centro de triagem", "Pedido chegou a um centro de triagem",
		"Pedido recebido pela transportadora", "Informações de entrega atualizadas", "Pedido enviado",
		"Pedido embalado e pronto para envio", "Pedido recebido para preparação",
	}
	got := shipment.normalize("TEST123").customerView(portuguese)
	if got.Total != len(want) || got.Latest == nil || got.Latest.Description != want[0] {
		t.Fatalf("unexpected customer timeline: %+v", got)
	}
	for i, e := range got.Events {
		if e.Description != want[i] || e.Action != "" || e.At == nil {
			t.Errorf("event %d = %+v, want %q without a provider code", i, e, want[i])
		}
	}
}

func TestCustomerDestinationCity(t *testing.T) {
	for _, tc := range []struct {
		name, destination, action, input, want string
	}{
		{"Brazilian location", "Brasil", "GTMS_DO_ARRIVE", "[Nova Serrana] Texto original", "[Nova Serrana] Pacote no centro de distribuição local"},
		{"accented location", "BR", "GTMS_SC_ARRIVE", "[Jundiaí] Texto original", "[Jundiaí] Pedido chegou a um centro de triagem"},
		{"unknown destination", "", "GTMS_DO_ARRIVE", "[Nova Serrana] Texto original", "Pacote no centro de distribuição local"},
		{"foreign destination", "Chile", "GTMS_DO_ARRIVE", "[Santiago] Texto original", "Pacote no centro de distribuição local"},
		{"origin stage", "Brasil", "GWMS_OUTBOUND", "[Shatian Town] Texto original", "Pedido enviado"},
		{"international stage", "Brasil", "LH_DEPART", "[Shatian Town] Texto original", ""},
		{"malformed prefix", "Brasil", "GTMS_DO_ARRIVE", "[Nova Serrana/China] Texto original", "Pacote no centro de distribuição local"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := (trackingSummary{Destination: tc.destination, Events: []event{{Action: tc.action, Description: tc.input}}}).customerView(portuguese)
			if tc.want == "" {
				if view.Total != 0 || view.Latest != nil {
					t.Fatalf("unexpected events: %+v", view.Events)
				}
			} else if view.Total != 1 || view.Latest == nil || view.Latest.Description != tc.want || view.Destination != "" {
				t.Fatalf("unexpected customer response: %+v, events: %+v", view, view.Events)
			}
		})
	}
}

func TestLoadStatusMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	noEnv := func(string) (string, bool) { return "", false }
	if got, err := loadStatusMode(noEnv, path); got != "standard" || err != nil {
		t.Fatalf("default mode = %q, %v", got, err)
	}
	if err := os.WriteFile(path, []byte("# Config\nSTATUS_MODE=customer\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadStatusMode(noEnv, path); got != "customer" || err != nil {
		t.Fatalf("file mode = %q, %v", got, err)
	}
	if got, err := loadStatusMode(func(string) (string, bool) { return "standard", true }, path); got != "standard" || err != nil {
		t.Fatalf("environment override = %q, %v", got, err)
	}
	if _, err := loadStatusMode(func(string) (string, bool) { return "custom", true }, path); err == nil {
		t.Fatal("invalid environment override was accepted")
	}
}

func TestNormalizeTimeline(t *testing.T) {
	latest := cainiaoEvent{Millis: 1798017394000, LocalTime: "2026-12-23 17:16:34", Zone: "GMT-3", Action: "SIGNED", Localized: "Pacote entregue", Description: "Delivered"}
	shipment := cainiaoShipment{Latest: &latest, Details: []cainiaoEvent{
		{Action: "MISSING_DATE", Description: "Sem data"},
		{Millis: 1797980172000, Action: "DEPART", Description: "Saiu para entrega"},
		latest, latest, {},
	}}
	got := shipment.normalize("TEST123")
	if got.Total != 3 || got.Latest == nil || got.Latest.Description != "Pacote entregue" || got.Latest.At == nil || got.Latest.At.Format("2006-01-02T15:04:05Z07:00") != "2026-12-23T20:16:34Z" || got.Events[1].Description != "Saiu para entrega" || got.Events[2].At != nil {
		t.Fatalf("unexpected normalized timeline: %+v", got)
	}
}

func TestTrackingRoute(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		err        error
		want       int
	}{
		{"valid", "/rastreio/exemplo-001", nil, http.StatusOK},
		{"invalid", "/rastreio/ABC!123", nil, http.StatusBadRequest},
		{"timeout", "/rastreio/EXEMPLO-001", context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"limited", "/rastreio/EXEMPLO-001", errLimited, http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := routes(func(_ context.Context, code string) (json.RawMessage, error) {
				if tc.want == http.StatusBadRequest || code != "EXEMPLO-001" {
					t.Fatalf("unexpected lookup: %q", code)
				}
				return json.RawMessage(`{"success":true,"module":[]}`), tc.err
			}, portuguese)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if res.Code != tc.want || !json.Valid(res.Body.Bytes()) || res.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d body=%q headers=%v", res.Code, res.Body.String(), res.Header())
			}
		})
	}
}
