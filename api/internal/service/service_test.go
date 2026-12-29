package service_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/memstore"
	"github.com/isa/ai-usage-tracker/api/internal/model"
	"github.com/isa/ai-usage-tracker/api/internal/service"
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func event(n int, dev string, tool model.Tool, qty, cost float64, when string) model.Event {
	return model.Event{
		EventID:     fmt.Sprintf("00000000-0000-4000-8000-%012d", n),
		DeveloperID: dev, Tool: tool, Quantity: qty, CostUSD: cost, Timestamp: ts(when),
	}
}

func seeded(t *testing.T, evs ...model.Event) *service.Service {
	t.Helper()
	st := memstore.New()
	for _, e := range evs {
		if err := st.PutEvent(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	return service.New(st, func() time.Time { return now })
}

func TestBuildSummary(t *testing.T) {
	events := []model.Event{
		event(1, "dev-1", model.ToolDevin, 2.0, 4.50, "2026-12-15T10:30:00Z"),
		event(2, "dev-1", model.ToolDevin, 1.5, 3.25, "2026-12-03T08:00:00Z"),
		event(3, "dev-1", model.ToolCopilot, 15, 0.1, "2026-12-15T09:12:00Z"),
		event(4, "dev-1", model.ToolCopilot, 10, 0.2, "2026-12-10T09:12:00Z"),
	}
	s := service.BuildSummary("dev-1", ts("2026-12-01T00:00:00Z"), events)

	if s.TotalEvents != 4 || s.Month != "2026-12" || s.DeveloperID != "dev-1" {
		t.Fatalf("cabeçalho inesperado: %+v", s)
	}
	// 4.50 + 3.25 + 0.1 + 0.2 = 8.05; sem arredondar daria 8.049999999999999.
	if s.TotalCostUSD != 8.05 {
		t.Errorf("total_cost_usd = %v, esperado 8.05", s.TotalCostUSD)
	}
	if d := s.ByTool[model.ToolDevin]; d.Events != 2 || d.Quantity != 3.5 || d.CostUSD != 7.75 {
		t.Errorf("devin = %+v", d)
	}
	if c := s.ByTool[model.ToolCopilot]; c.Events != 2 || c.Quantity != 25 || c.CostUSD != 0.3 {
		t.Errorf("copilot = %+v", c)
	}
	if b, ok := s.ByTool[model.ToolBedrock]; !ok || b.Events != 0 {
		t.Errorf("bedrock deveria aparecer zerado, veio %+v (presente=%v)", b, ok)
	}
	if s.LastActivity == nil || !s.LastActivity.Equal(ts("2026-12-15T10:30:00Z")) {
		t.Errorf("last_activity = %v", s.LastActivity)
	}
}

func TestSummary_FiltersByMonthAndDeveloper(t *testing.T) {
	svc := seeded(t,
		event(1, "dev-1", model.ToolDevin, 1, 10, "2026-12-15T10:00:00Z"),
		event(2, "dev-1", model.ToolDevin, 1, 99, "2026-11-30T23:59:59Z"), // outro mês
		event(3, "dev-1", model.ToolDevin, 1, 5, "2026-12-31T23:59:59Z"),  // último segundo do mês
		event(4, "dev-2", model.ToolDevin, 1, 77, "2026-12-15T10:00:00Z"), // outra pessoa
	)
	s, err := svc.Summary(context.Background(), "dev-1", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if s.TotalEvents != 2 || s.TotalCostUSD != 15 {
		t.Errorf("resumo inesperado: %+v", s)
	}
}

func TestSummary_DefaultsToCurrentMonth(t *testing.T) {
	svc := seeded(t, event(1, "dev-1", model.ToolBedrock, 100, 1, "2026-12-02T00:00:00Z"))
	s, err := svc.Summary(context.Background(), "dev-1", "")
	if err != nil || s.Month != "2026-12" || s.TotalEvents != 1 {
		t.Fatalf("err=%v resumo=%+v", err, s)
	}
}

func TestSummary_EmptyMonthVsUnknownDeveloper(t *testing.T) {
	svc := seeded(t, event(1, "dev-1", model.ToolDevin, 1, 1, "2026-12-02T00:00:00Z"))

	// Pessoa com histórico, mas mês vazio: 200 com totais zerados.
	s, err := svc.Summary(context.Background(), "dev-1", "2026-01")
	if err != nil || s.TotalEvents != 0 || s.LastActivity != nil {
		t.Errorf("mês vazio: err=%v resumo=%+v", err, s)
	}
	// Pessoa sem nenhum dado: 404.
	if _, err := svc.Summary(context.Background(), "ninguem", "2026-12"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("esperava ErrNotFound, veio %v", err)
	}
}

func TestSummary_InvalidParams(t *testing.T) {
	svc := seeded(t)
	for _, month := range []string{"abc", "2026-13", "2026-1", "2026-12-01"} {
		_, err := svc.Summary(context.Background(), "dev-1", month)
		var verr *model.ValidationError
		if !errors.As(err, &verr) || verr.Errors[0].Field != "month" {
			t.Errorf("month=%q deveria dar erro de validação em 'month', veio %v", month, err)
		}
	}
	_, err := svc.Summary(context.Background(), "dev#1", "2026-12")
	var verr *model.ValidationError
	if !errors.As(err, &verr) || verr.Errors[0].Field != "developer_id" {
		t.Errorf("developer_id inválido deveria ser rejeitado, veio %v", err)
	}
}

func TestListEvents_OrderAndPagination(t *testing.T) {
	var evs []model.Event
	for i := 1; i <= 5; i++ { // evento i acontece no dia i
		evs = append(evs, event(i, "dev-1", model.ToolCopilot, float64(i), 0, fmt.Sprintf("2026-12-%02dT10:00:00Z", i)))
	}
	svc := seeded(t, evs...)
	ctx := context.Background()

	p1, err := svc.ListEvents(ctx, "dev-1", "2", "")
	if err != nil || len(p1.Items) != 2 || p1.NextToken == "" {
		t.Fatalf("página 1: err=%v page=%+v", err, p1)
	}
	if p1.Items[0].Quantity != 5 || p1.Items[1].Quantity != 4 {
		t.Errorf("ordem deveria ser do mais recente para o mais antigo: %+v", p1.Items)
	}
	p2, _ := svc.ListEvents(ctx, "dev-1", "2", p1.NextToken)
	p3, _ := svc.ListEvents(ctx, "dev-1", "2", p2.NextToken)
	if len(p2.Items) != 2 || p2.Items[0].Quantity != 3 || len(p3.Items) != 1 || p3.Items[0].Quantity != 1 {
		t.Errorf("páginas seguintes inesperadas: %+v / %+v", p2, p3)
	}
	if p3.NextToken != "" {
		t.Errorf("última página não deveria ter next_token")
	}

	// Limite exato: 5 itens com limit=5 não gera página extra vazia.
	all, _ := svc.ListEvents(ctx, "dev-1", "5", "")
	if len(all.Items) != 5 || all.NextToken != "" {
		t.Errorf("limit == total: %+v", all)
	}
}

func TestListEvents_Validation(t *testing.T) {
	svc := seeded(t, event(1, "dev-1", model.ToolDevin, 1, 1, "2026-12-02T00:00:00Z"))
	for _, limit := range []string{"0", "-1", "101", "abc", "1.5"} {
		_, err := svc.ListEvents(context.Background(), "dev-1", limit, "")
		var verr *model.ValidationError
		if !errors.As(err, &verr) {
			t.Errorf("limit=%q deveria ser inválido, veio %v", limit, err)
		}
	}
	if _, err := svc.ListEvents(context.Background(), "dev-1", "100", ""); err != nil {
		t.Errorf("limit=100 é válido: %v", err)
	}
	// Tokens adulterados nunca chegam ao armazenamento.
	for _, tok := range []string{"%%%", "aGVsbG8", model.EncodeToken("TS#qualquer-coisa"), model.EncodeToken("DEV#outro")} {
		_, err := svc.ListEvents(context.Background(), "dev-1", "", tok)
		var verr *model.ValidationError
		if !errors.As(err, &verr) {
			t.Errorf("token %q deveria ser rejeitado, veio %v", tok, err)
		}
	}
	if _, err := svc.ListEvents(context.Background(), "ninguem", "", ""); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("sem dados deveria ser ErrNotFound, veio %v", err)
	}
}

func TestCreateEvent_Duplicate(t *testing.T) {
	svc := seeded(t)
	body := []byte(`{"event_id":"8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c","developer_id":"dev-1","tool":"devin",
	  "quantity":1,"cost_usd":1,"timestamp":"2026-12-15T10:30:00Z"}`)
	if _, err := svc.CreateEvent(context.Background(), body); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateEvent(context.Background(), body); !errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("segundo envio deveria ser ErrDuplicate, veio %v", err)
	}
	// O duplicado não pode ser contado duas vezes.
	s, _ := svc.Summary(context.Background(), "dev-1", "2026-12")
	if s.TotalEvents != 1 {
		t.Errorf("total_events = %d, esperado 1", s.TotalEvents)
	}
}
