package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const trackingEndpoint = "https://global.cainiao.com/global/detail.json"
const trackingLocale = "pt-BR"

var errLimited = errors.New("Cainiao rate limited the request")

func cainiaoLookup(client *http.Client, endpoint, mode string) func(context.Context, string) (json.RawMessage, error) {
	return func(ctx context.Context, code string) (json.RawMessage, error) {
		query := url.Values{"mailNos": {code}, "lang": {trackingLocale}, "language": {trackingLocale}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests {
			return nil, errLimited
		}
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("Cainiao HTTP %d", res.StatusCode)
		}

		const maxResponse = 2 << 20
		body, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
		if err != nil {
			return nil, err
		}
		if len(body) > maxResponse {
			return nil, errors.New("Cainiao response exceeds size limit")
		}
		var result struct {
			Success bool              `json:"success"`
			Module  []cainiaoShipment `json:"module"`
		}
		if json.Unmarshal(body, &result) != nil || !result.Success || result.Module == nil {
			return nil, errors.New("unexpected Cainiao response")
		}
		if len(result.Module) > 1 || (len(result.Module) == 1 && result.Module[0].MailNo != code) {
			return nil, errors.New("Cainiao returned an unexpected tracking number")
		}
		var item cainiaoShipment
		if len(result.Module) == 1 {
			item = result.Module[0]
		}
		resultSummary := item.normalize(code)
		if mode == "customer" {
			resultSummary = resultSummary.customerView()
		}
		return json.Marshal(resultSummary)
	}
}

type cainiaoShipment struct {
	MailNo      string         `json:"mailNo"`
	Status      string         `json:"status"`
	StatusDesc  string         `json:"statusDesc"`
	Origin      string         `json:"originCountry"`
	Destination string         `json:"destCountry"`
	Latest      *cainiaoEvent  `json:"latestTrace"`
	Details     []cainiaoEvent `json:"detailList"`
	Carrier     struct {
		Name string `json:"cpName"`
	} `json:"destCpInfo"`
}

type cainiaoEvent struct {
	Millis      int64  `json:"time"`
	LocalTime   string `json:"timeStr"`
	Zone        string `json:"timeZone"`
	Action      string `json:"actionCode"`
	Localized   string `json:"standerdDesc"`
	Description string `json:"desc"`
}

func (e cainiaoEvent) timestamp() *time.Time {
	// Cainiao's numeric timestamp can disagree with its explicit local time and zone.
	zone := strings.TrimPrefix(strings.TrimSpace(e.Zone), "GMT")
	if len(zone) >= 2 && (zone[0] == '+' || zone[0] == '-') {
		digits := strings.ReplaceAll(zone[1:], ":", "")
		if len(digits) <= 2 {
			digits += "00"
		}
		if len(digits) == 3 {
			digits = "0" + digits
		}
		if len(digits) == 4 {
			hours, hErr := strconv.Atoi(digits[:2])
			minutes, mErr := strconv.Atoi(digits[2:])
			if hErr == nil && mErr == nil && hours >= 0 && hours < 24 && minutes >= 0 && minutes < 60 {
				if parsed, err := time.Parse("2006-01-02 15:04:05 -0700", e.LocalTime+" "+zone[:1]+digits); err == nil {
					at := parsed.UTC()
					return &at
				}
			}
		}
	}
	if e.Zone == "GMT" || e.Zone == "UTC" {
		if at, err := time.Parse("2006-01-02 15:04:05", e.LocalTime); err == nil {
			return &at
		}
	}
	if e.Millis > 0 {
		at := time.UnixMilli(e.Millis).UTC()
		return &at
	}
	return nil
}

type trackingSummary struct {
	Code        string  `json:"codigo"`
	Status      string  `json:"status"`
	Description string  `json:"descricao_status,omitempty"`
	Origin      string  `json:"origem,omitempty"`
	Destination string  `json:"destino,omitempty"`
	Carrier     string  `json:"transportadora_destino,omitempty"`
	Latest      *event  `json:"ultimo_evento"`
	Total       int     `json:"total_eventos"`
	Events      []event `json:"eventos"`
}

type event struct {
	At          *time.Time `json:"data_hora"`
	Action      string     `json:"codigo_evento,omitempty"`
	Description string     `json:"descricao,omitempty"`
}

func (s cainiaoShipment) normalize(code string) trackingSummary {
	result := trackingSummary{
		Code: code, Description: s.StatusDesc, Origin: s.Origin, Destination: s.Destination,
		Carrier: s.Carrier.Name, Events: make([]event, 0, len(s.Details)),
	}
	type eventKey struct {
		millis              int64
		action, description string
	}
	seen := make(map[eventKey]struct{})
	add := func(e cainiaoEvent) {
		desc := strings.TrimSpace(e.Localized)
		if desc == "" {
			desc = strings.TrimSpace(e.Description)
		}
		at := e.timestamp()
		if at == nil && e.Action == "" && desc == "" {
			return
		}
		key := eventKey{action: e.Action, description: desc}
		if at != nil {
			key.millis = at.UnixMilli()
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		entry := event{At: at, Action: e.Action, Description: desc}
		result.Events = append(result.Events, entry)
	}
	for _, e := range s.Details {
		add(e)
	}
	if s.Latest != nil {
		add(*s.Latest)
	}
	sort.SliceStable(result.Events, func(i, j int) bool {
		a, b := result.Events[i].At, result.Events[j].At
		return a != nil && (b == nil || a.After(*b))
	})
	result.Total = len(result.Events)
	if result.Total > 0 {
		result.Latest = &result.Events[0]
	}
	switch strings.ToUpper(s.Status) {
	case "DELIVERED":
		result.Status = "entregue"
	case "DELIVERING", "OUT_FOR_DELIVERY":
		result.Status = "saiu_para_entrega"
	case "IN_TRANSIT", "TRANSIT":
		result.Status = "em_transito"
	case "DELIVERY_FAILED", "UNDELIVERED":
		result.Status = "falha_na_entrega"
	case "PICKUP", "PICKED_UP":
		result.Status = "coletado"
	case "EXCEPTION":
		result.Status = "ocorrencia"
	case "":
		result.Status = "desconhecido"
		if result.Total == 0 {
			result.Status = "sem_informacoes"
		}
	default:
		result.Status = "desconhecido"
	}
	return result
}
