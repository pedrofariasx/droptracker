package main

import (
	"strings"
	"unicode"
)

func (s trackingSummary) customerView(locale language) trackingSummary {
	view := trackingSummary{Code: s.Code, Status: s.Status, Events: make([]event, 0)}
	destination := strings.ToLower(strings.TrimSpace(s.Destination))
	destinationBrazil := destination == "brasil" || destination == "brazil" || destination == "br"
	switch s.Status {
	case "entregue":
		view.Description = locale.text("Pedido entregue", "Order delivered")
	case "saiu_para_entrega":
		view.Description = locale.text("Pedido saiu para entrega", "Order out for delivery")
	case "em_transito":
		view.Description = locale.text("Pedido em trânsito", "Order in transit")
	case "coletado":
		view.Description = locale.text("Pedido coletado pela transportadora", "Order picked up by the carrier")
	case "falha_na_entrega":
		view.Description = locale.text("Não foi possível concluir a entrega", "Delivery could not be completed")
	case "ocorrencia":
		view.Description = locale.text("Há uma ocorrência no transporte", "There is a shipment issue")
	case "sem_informacoes":
		view.Description = locale.text("Ainda não há informações de rastreio", "Tracking information is not available yet")
	default:
		view.Description = locale.text("Etapa de entrega não informada", "Delivery stage not reported")
	}
	for _, e := range s.Events {
		// Only confirmed customer-facing milestones, never provider text or routing codes.
		var description string
		var destinationEvent bool
		switch e.Action {
		case "GWMS_ACCEPT":
			description = locale.text("Pedido recebido para preparação", "Order received for preparation")
		case "GWMS_PACKAGE":
			description = locale.text("Pedido embalado e pronto para envio", "Order packed and ready to ship")
		case "GWMS_OUTBOUND":
			description = locale.text("Pedido enviado", "Order shipped")
		case "GTMS_ACCEPT":
			description = locale.text("Pedido recebido pela transportadora", "Order received by the carrier")
		case "GTMS_SC_ARRIVE":
			description = locale.text("Pedido chegou a um centro de triagem", "Order arrived at a sorting center")
			destinationEvent = true
		case "GTMS_SC_DEPART":
			description = locale.text("Pedido saiu de um centro de triagem", "Order left a sorting center")
			destinationEvent = true
		case "GTMS_DO_ARRIVE":
			description = locale.text("Pacote no centro de distribuição local", "Package at the local distribution center")
			destinationEvent = true
		case "GTMS_ORDER_INFO_UPDATE":
			description = locale.text("Informações de entrega atualizadas", "Delivery information updated")
		case "GTMS_DO_DEPART":
			description = locale.text("Pedido saiu para entrega", "Order out for delivery")
			destinationEvent = true
		case "GTMS_SIGNED":
			description = locale.text("Pedido entregue", "Order delivered")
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
