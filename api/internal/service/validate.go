package service

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/model"
)

// Limites defensivos. Não fazem parte do enunciado: existem para que valores
// absurdos não estourem float64 (somas virando +Inf quebrariam o JSON de
// resposta) nem criem chaves gigantes no DynamoDB.
const (
	maxQuantity = 1e12
	maxCostUSD  = 1e9
)

var (
	uuidPattern = regexp.MustCompile(
		`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

	// developer_id vira parte de uma chave composta ("DEV#<id>"), então o
	// conjunto de caracteres é restrito. O "#" fica de fora de propósito:
	// é o separador usado nas chaves.
	developerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

const developerIDMessage = "deve ter de 1 a 64 caracteres: letras, números, '.', '_' ou '-' (começando por letra ou número)"

// ParseEventInput converte o corpo JSON do POST /events em EventInput.
// Campos com tipo errado (ex.: quantity como texto) viram erros por campo, em
// vez de uma falha genérica de decodificação.
func ParseEventInput(body []byte) (model.EventInput, []model.FieldError) {
	var in model.EventInput
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return in, []model.FieldError{{Field: "body", Message: "deve ser um objeto JSON válido"}}
	}

	var errs []model.FieldError
	// decode lê um campo do objeto. Ausente ou null deixa o ponteiro nil
	// (a validação reporta "obrigatório" depois).
	decode := func(name string, dst any, expected string) {
		v, ok := raw[name]
		if !ok || string(v) == "null" {
			return
		}
		if err := json.Unmarshal(v, dst); err != nil {
			errs = append(errs, model.FieldError{Field: name, Message: "deve ser " + expected})
		}
	}
	decode("event_id", &in.EventID, "um texto")
	decode("developer_id", &in.DeveloperID, "um texto")
	decode("tool", &in.Tool, "um texto")
	decode("quantity", &in.Quantity, "um número")
	decode("cost_usd", &in.CostUSD, "um número")
	decode("timestamp", &in.Timestamp, "um texto")
	return in, errs
}

// ValidateEvent aplica as regras do enunciado e devolve o evento normalizado.
// Coleta TODOS os erros (não para no primeiro). `now` é injetado para a regra
// "não pode estar no futuro" ser testável.
func ValidateEvent(in model.EventInput, now time.Time, typeErrs []model.FieldError) (model.Event, []model.FieldError) {
	var ev model.Event
	failed := map[string]bool{}
	errs := append([]model.FieldError(nil), typeErrs...)
	for _, e := range typeErrs {
		failed[e.Field] = true
	}
	add := func(field, msg string) {
		if !failed[field] { // um erro por campo: o de tipo, se houver, já vale
			errs = append(errs, model.FieldError{Field: field, Message: msg})
			failed[field] = true
		}
	}

	// event_id: UUID válido; guardado em minúsculas para a chave ser canônica.
	switch {
	case in.EventID == nil:
		add("event_id", "obrigatório")
	case !uuidPattern.MatchString(*in.EventID):
		add("event_id", "deve ser um UUID válido")
	default:
		ev.EventID = strings.ToLower(*in.EventID)
	}

	// developer_id
	switch {
	case in.DeveloperID == nil:
		add("developer_id", "obrigatório")
	case strings.TrimSpace(*in.DeveloperID) == "":
		add("developer_id", "não pode ser vazio")
	case !developerIDPattern.MatchString(*in.DeveloperID):
		add("developer_id", developerIDMessage)
	default:
		ev.DeveloperID = *in.DeveloperID
	}

	// tool
	switch {
	case in.Tool == nil:
		add("tool", "obrigatório")
	case !model.Tool(*in.Tool).Valid():
		add("tool", "deve ser um de: devin, copilot, bedrock")
	default:
		ev.Tool = model.Tool(*in.Tool)
	}

	// quantity > 0
	switch {
	case in.Quantity == nil:
		add("quantity", "obrigatório")
	case math.IsNaN(*in.Quantity) || *in.Quantity <= 0:
		add("quantity", "deve ser maior que 0")
	case *in.Quantity > maxQuantity:
		add("quantity", "deve ser menor ou igual a 1e12")
	default:
		ev.Quantity = *in.Quantity
	}

	// cost_usd >= 0
	switch {
	case in.CostUSD == nil:
		add("cost_usd", "obrigatório")
	case math.IsNaN(*in.CostUSD) || *in.CostUSD < 0:
		add("cost_usd", "deve ser maior ou igual a 0")
	case *in.CostUSD > maxCostUSD:
		add("cost_usd", "deve ser menor ou igual a 1e9")
	default:
		ev.CostUSD = *in.CostUSD
	}

	// timestamp: ISO-8601 com fuso (RFC 3339), não pode estar no futuro.
	switch {
	case in.Timestamp == nil:
		add("timestamp", "obrigatório")
	default:
		ts, err := time.Parse(time.RFC3339, *in.Timestamp)
		switch {
		case err != nil:
			add("timestamp", "deve estar no formato ISO-8601 (ex.: 2026-12-15T10:30:00Z)")
		case ts.After(now):
			add("timestamp", "não pode estar no futuro")
		default:
			ev.Timestamp = ts.UTC()
		}
	}

	return ev, errs
}

// validateDeveloperID valida o developer_id vindo da URL (mesma regra do corpo).
func validateDeveloperID(id string) []model.FieldError {
	if !developerIDPattern.MatchString(id) {
		return []model.FieldError{{Field: "developer_id", Message: developerIDMessage}}
	}
	return nil
}
