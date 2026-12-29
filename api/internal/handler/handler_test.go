package handler_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/handler"
	"github.com/isa/ai-usage-tracker/api/internal/memstore"
	"github.com/isa/ai-usage-tracker/api/internal/service"
)

const eventJSON = `{"event_id":"8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c","developer_id":"dev-123","tool":"devin",
"quantity":12.5,"cost_usd":28.13,"timestamp":"2026-12-15T10:30:00Z"}`

func newServer(t *testing.T) (*httptest.Server, *memstore.Store) {
	t.Helper()
	store := memstore.New()
	svc := service.New(store, func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) })
	srv := httptest.NewServer(handler.New(svc, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv, store
}

func do(t *testing.T, method, url, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestPostEvent_CreatedThenDuplicate(t *testing.T) {
	srv, _ := newServer(t)

	resp, body := do(t, "POST", srv.URL+"/events", eventJSON)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, corpo %s", resp.StatusCode, body)
	}
	resp, body = do(t, "POST", srv.URL+"/events", eventJSON)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicado: status = %d, corpo %s", resp.StatusCode, body)
	}
}

func TestPostEvent_InvalidReturnsAllErrors(t *testing.T) {
	srv, _ := newServer(t)
	resp, body := do(t, "POST", srv.URL+"/events", `{"event_id":"8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c",
	  "developer_id":"dev-123","tool":"x","quantity":0,"cost_usd":1,"timestamp":"2026-12-15T10:30:00Z"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out struct {
		Errors []struct{ Field, Message string } `json:"errors"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Errors) != 2 {
		t.Fatalf("esperava 2 erros, veio %s", body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestPostEvent_BodyTooLarge(t *testing.T) {
	srv, _ := newServer(t)
	resp, _ := do(t, "POST", srv.URL+"/events", `{"developer_id":"`+strings.Repeat("a", 20<<10)+`"}`)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, esperado 413", resp.StatusCode)
	}
}

func TestPostEvent_MalformedJSON(t *testing.T) {
	srv, _ := newServer(t)
	resp, body := do(t, "POST", srv.URL+"/events", `{"event_id":`)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, `"field":"body"`) {
		t.Errorf("status = %d, corpo %s", resp.StatusCode, body)
	}
}

func TestGetEvents(t *testing.T) {
	srv, _ := newServer(t)
	do(t, "POST", srv.URL+"/events", eventJSON)

	resp, body := do(t, "GET", srv.URL+"/developers/dev-123/events?limit=2", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"items"`) || strings.Contains(body, "next_token") {
		t.Errorf("status = %d, corpo %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, "GET", srv.URL+"/developers/ninguem/events", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("sem dados: status = %d, esperado 404", resp.StatusCode)
	}
	for _, q := range []string{"limit=0", "limit=101", "limit=abc", "next_token=lixo"} {
		if resp, _ := do(t, "GET", srv.URL+"/developers/dev-123/events?"+q, ""); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, esperado 400", q, resp.StatusCode)
		}
	}
	// developer_id com caracteres fora do permitido (URL-encoded "dev#1").
	if resp, _ := do(t, "GET", srv.URL+"/developers/dev%231/events", ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("developer_id inválido: status = %d, esperado 400", resp.StatusCode)
	}
}

func TestGetSummary(t *testing.T) {
	srv, _ := newServer(t)
	do(t, "POST", srv.URL+"/events", eventJSON)

	resp, body := do(t, "GET", srv.URL+"/developers/dev-123/summary?month=2026-12", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, corpo %s", resp.StatusCode, body)
	}
	var s struct {
		TotalCostUSD float64 `json:"total_cost_usd"`
		TotalEvents  int     `json:"total_events"`
		LastActivity string  `json:"last_activity"`
		ByTool       map[string]struct {
			Quantity float64
			Events   int
		} `json:"by_tool"`
	}
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	if s.TotalCostUSD != 28.13 || s.TotalEvents != 1 || s.LastActivity != "2026-12-15T10:30:00Z" ||
		s.ByTool["devin"].Events != 1 || len(s.ByTool) != 3 {
		t.Errorf("resumo inesperado: %s", body)
	}

	if resp, _ := do(t, "GET", srv.URL+"/developers/dev-123/summary?month=abc", ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("month=abc: status = %d, esperado 400", resp.StatusCode)
	}
	if resp, _ := do(t, "GET", srv.URL+"/developers/ninguem/summary", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("sem dados: status = %d, esperado 404", resp.StatusCode)
	}
}

func TestHealth(t *testing.T) {
	srv, store := newServer(t)
	if resp, _ := do(t, "GET", srv.URL+"/health", ""); resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, esperado 200", resp.StatusCode)
	}
	store.PingErr = errors.New("dynamodb fora do ar")
	resp, body := do(t, "GET", srv.URL+"/health", "")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, esperado 503", resp.StatusCode)
	}
	if strings.Contains(body, "dynamodb fora do ar") {
		t.Errorf("detalhe interno vazou na resposta: %s", body)
	}
}

func TestInternalErrorsDoNotLeakDetails(t *testing.T) {
	srv, store := newServer(t)
	store.PutError = errors.New("AccessDenied: arn:aws:dynamodb:...:table/usage_events")
	resp, body := do(t, "POST", srv.URL+"/events", eventJSON)
	if resp.StatusCode != http.StatusInternalServerError || strings.Contains(body, "arn:aws") {
		t.Errorf("status = %d, corpo %s", resp.StatusCode, body)
	}
}

func TestRoutingAndHeaders(t *testing.T) {
	srv, _ := newServer(t)
	resp, _ := do(t, "GET", srv.URL+"/nao-existe", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("rota desconhecida: status = %d", resp.StatusCode)
	}
	if resp, _ := do(t, "DELETE", srv.URL+"/events", ""); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("método errado: status = %d, esperado 405", resp.StatusCode)
	}
	resp, _ = do(t, "GET", srv.URL+"/health", "")
	for h, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Cache-Control": "no-store"} {
		if got := resp.Header.Get(h); got != want {
			t.Errorf("cabeçalho %s = %q, esperado %q", h, got, want)
		}
	}
	if resp.Header.Get("X-Request-ID") == "" {
		t.Errorf("faltou X-Request-ID")
	}
}
