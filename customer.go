package main

import (
	"strings"
	"unicode"
)

func (s trackingSummary) customerView() trackingSummary {
	view := trackingSummary{Code: s.Code, Status: s.Status, Events: make([]event, 0)}
	destination := strings.ToLower(strings.TrimSpace(s.Destination))
	destinationBrazil := destination == "brasil" || destination == "brazil" || destination == "br"
	switch s.Status {
	case "entregue":
		view.Description = "Pedido entregue"
	case "saiu_para_entrega":
		view.Description = "Pedido saiu para entrega"
	case "em_transito":
		view.Description = "Pedido em trânsito"
	case "coletado":
		view.Description = "Pedido coletado pela transportadora"
	case "falha_na_entrega":
		view.Description = "Não foi possível concluir a entrega"
	case "ocorrencia":
		view.Description = "Há uma ocorrência no transporte"
	case "sem_informacoes":
		view.Description = "Ainda não há informações de rastreio"
	default:
		view.Description = "Etapa de entrega não informada"
	}
	for _, e := range s.Events {
		// Only confirmed customer-facing milestones, never provider text or routing codes.
		var description string
		var destinationEvent bool
		switch e.Action {
		case "GWMS_ACCEPT":
			description = "Pedido recebido para preparação"
		case "GWMS_PACKAGE":
			description = "Pedido embalado e pronto para envio"
		case "GWMS_OUTBOUND":
			description = "Pedido enviado"
		case "GTMS_ACCEPT":
			description = "Pedido recebido pela transportadora"
		case "GTMS_SC_ARRIVE":
			description = "Pedido chegou a um centro de triagem"
			destinationEvent = true
		case "GTMS_SC_DEPART":
			description = "Pedido saiu de um centro de triagem"
			destinationEvent = true
		case "GTMS_DO_ARRIVE":
			description = "Pacote no centro de distribuição local"
			destinationEvent = true
		case "GTMS_ORDER_INFO_UPDATE":
			description = "Informações de entrega atualizadas"
		case "GTMS_DO_DEPART":
			description = "Pedido saiu para entrega"
			destinationEvent = true
		case "GTMS_SIGNED":
			description = "Pedido entregue"
		default:
			continue
		}
		if destinationBrazil && destinationEvent {
			if city := cityPrefix(e.Description); city != "" {
				description = "[" + city + "] " + description
			}
		}
		if n := len(view.Events); n > 0 && view.Events[n-1].Description == description {
			last := view.Events[n-1].At
			if (last == nil && e.At == nil) || (last != nil && e.At != nil && last.Equal(*e.At)) {
				continue
			}
		}
		view.Events = append(view.Events, event{At: e.At, Description: description})
	}
	view.Total = len(view.Events)
	if view.Total > 0 {
		view.Latest = &view.Events[0]
	}
	return view
}

func cityPrefix(description string) string {
	if !strings.HasPrefix(description, "[") {
		return ""
	}
	city, _, ok := strings.Cut(description[1:], "]")
	city = strings.TrimSpace(city)
	if !ok || city == "" || len(city) > 120 {
		return ""
	}
	hasLetter := false
	for _, r := range city {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsMark(r), r == ' ', r == '-', r == '\'', r == '’', r == '.':
		default:
			return ""
		}
	}
	if !hasLetter {
		return ""
	}
	return city
}
