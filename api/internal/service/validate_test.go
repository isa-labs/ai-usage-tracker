package service

import (
	"strings"
	"testing"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/model"
)

var fixedNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

const validBody = `{
  "event_id": "8F14E45F-CEEA-4C6A-A1B2-3D4E5F6A7B8C",
  "developer_id": "dev-123",
  "tool": "devin",
  "quantity": 12.5,
  "cost_usd": 28.13,
  "timestamp": "2026-12-15T07:30:00-03:00"
}`

func validate(body string) (model.Event, []model.FieldError) {
	in, typeErrs := ParseEventInput([]byte(body))
	return ValidateEvent(in, fixedNow, typeErrs)
}

func fields(errs []model.FieldError) map[string]string {
	m := map[string]string{}
	for _, e := range errs {
		m[e.Field] = e.Message
	}
	return m
}

func TestValidateEvent_Valid_Normalizes(t *testing.T) {
	ev, errs := validate(validBody)
	if len(errs) != 0 {
		t.Fatalf("esperava evento válido, veio %v", errs)
	}
	if ev.EventID != "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c" {
		t.Errorf("event_id deveria ficar em minúsculas, veio %q", ev.EventID)
	}
	// 07:30 em -03:00 equivale a 10:30 UTC.
	if want := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC); !ev.Timestamp.Equal(want) || ev.Timestamp.Location() != time.UTC {
		t.Errorf("timestamp deveria ser %v em UTC, veio %v", want, ev.Timestamp)
	}
}

func TestValidateEvent_CollectsAllErrors(t *testing.T) {
	// Mesmo exemplo do enunciado: tool e quantity inválidos, os dois reportados.
	_, errs := validate(`{
	  "event_id": "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c", "developer_id": "dev-123",
	  "tool": "chatgpt", "quantity": 0, "cost_usd": 1, "timestamp": "2026-12-15T10:30:00Z"}`)
	got := fields(errs)
	if len(errs) != 2 || got["tool"] != "deve ser um de: devin, copilot, bedrock" || got["quantity"] != "deve ser maior que 0" {
		t.Fatalf("erros inesperados: %v", errs)
	}
}

func TestValidateEvent_Invalid(t *testing.T) {
	future := fixedNow.Add(time.Second).Format(time.RFC3339)
	tests := []struct {
		name  string
		body  string
		field string
		msg   string // trecho esperado na mensagem
	}{
		{"corpo vazio", `{}`, "event_id", "obrigatório"},
		{"null conta como ausente", `{"event_id": null}`, "event_id", "obrigatório"},
		{"event_id não é UUID", `{"event_id":"123"}`, "event_id", "UUID"},
		{"event_id com injeção", `{"event_id":"8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c#x"}`, "event_id", "UUID"},
		{"developer_id vazio", `{"developer_id":""}`, "developer_id", "vazio"},
		{"developer_id só espaços", `{"developer_id":"   "}`, "developer_id", "vazio"},
		{"developer_id com separador de chave", `{"developer_id":"dev#1"}`, "developer_id", "letras"},
		{"developer_id com path traversal", `{"developer_id":"../etc"}`, "developer_id", "letras"},
		{"developer_id longo demais", `{"developer_id":"` + strings.Repeat("a", 65) + `"}`, "developer_id", "letras"},
		{"tool em maiúsculas", `{"tool":"DEVIN"}`, "tool", "devin, copilot, bedrock"},
		{"quantity negativa", `{"quantity":-1}`, "quantity", "maior que 0"},
		{"quantity absurda", `{"quantity":1e300}`, "quantity", "1e12"},
		{"quantity como texto", `{"quantity":"12"}`, "quantity", "número"},
		{"cost_usd negativo", `{"cost_usd":-0.01}`, "cost_usd", "maior ou igual a 0"},
		{"cost_usd absurdo", `{"cost_usd":1e10}`, "cost_usd", "1e9"},
		{"timestamp sem fuso", `{"timestamp":"2026-12-15T10:30:00"}`, "timestamp", "ISO-8601"},
		{"timestamp lixo", `{"timestamp":"ontem"}`, "timestamp", "ISO-8601"},
		{"timestamp no futuro", `{"timestamp":"` + future + `"}`, "timestamp", "futuro"},
		{"timestamp número", `{"timestamp":123}`, "timestamp", "texto"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := validate(tt.body)
			msg, ok := fields(errs)[tt.field]
			if !ok {
				t.Fatalf("esperava erro em %q, veio %v", tt.field, errs)
			}
			if !strings.Contains(msg, tt.msg) {
				t.Errorf("mensagem %q deveria conter %q", msg, tt.msg)
			}
		})
	}
}

func TestValidateEvent_OneErrorPerField(t *testing.T) {
	_, errs := validate(`{"quantity":"abc"}`)
	count := 0
	for _, e := range errs {
		if e.Field == "quantity" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("quantity deveria ter exatamente 1 erro, teve %d (%v)", count, errs)
	}
}

func TestValidateEvent_TimestampBoundary(t *testing.T) {
	// Exatamente "agora" é aceito; um segundo depois não.
	_, errs := validate(strings.Replace(validBody, "2026-12-15T07:30:00-03:00", fixedNow.Format(time.RFC3339), 1))
	if len(errs) != 0 {
		t.Errorf("timestamp igual a now deveria ser aceito: %v", errs)
	}
}

func TestParseEventInput_NotAnObject(t *testing.T) {
	for _, body := range []string{`[]`, `"texto"`, `123`, `{"a":`, ``, `{} {}`} {
		_, errs := ParseEventInput([]byte(body))
		if len(errs) != 1 || errs[0].Field != "body" {
			t.Errorf("corpo %q deveria gerar erro em 'body', veio %v", body, errs)
		}
	}
}
