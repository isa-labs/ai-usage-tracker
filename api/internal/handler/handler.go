// Package handler é a camada HTTP: roteamento, leitura da requisição,
// tradução de erros do service em status HTTP e middlewares (log, recover,
// timeout, cabeçalhos de segurança).
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/isa/ai-usage-tracker/api/internal/model"
	"github.com/isa/ai-usage-tracker/api/internal/service"
)

// maxBodyBytes limita o corpo do POST. Um evento tem ~250 bytes; 16 KB é
// folgado e impede que alguém envie um corpo gigante para consumir memória.
const maxBodyBytes = 16 << 10

// Handler guarda as dependências das rotas.
type Handler struct {
	svc *service.Service
	log *slog.Logger
}

// New monta as rotas e envolve tudo nos middlewares.
// A ordem importa: o log fica por fora para registrar também o 500 gerado
// pelo recover.
func New(svc *service.Service, log *slog.Logger) http.Handler {
	h := &Handler{svc: svc, log: log}

	mux := http.NewServeMux()
	// Padrões "MÉTODO /caminho/{variável}" (Go 1.22+): métodos errados em
	// rotas existentes recebem 405 automaticamente.
	mux.HandleFunc("POST /events", h.createEvent)
	mux.HandleFunc("GET /developers/{developer_id}/events", h.listEvents)
	mux.HandleFunc("GET /developers/{developer_id}/summary", h.summary)
	mux.HandleFunc("GET /health", h.health)
	// Qualquer outra combinação: 405 se o caminho existe com outro método,
	// 404 caso contrário (sempre em JSON).
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if allow := allowedMethods(r.URL.Path); allow != "" {
			w.Header().Set("Allow", allow)
			writeError(w, http.StatusMethodNotAllowed, "método não permitido")
			return
		}
		writeError(w, http.StatusNotFound, "rota não encontrada")
	})

	var root http.Handler = mux
	root = withSecurityHeaders(root)
	root = withTimeout(root)
	root = withRecover(log, root)
	root = withLogging(log, root)
	return root
}

// allowedMethods devolve o método aceito por um caminho conhecido ("" se o
// caminho não existe).
func allowedMethods(path string) string {
	switch {
	case path == "/events":
		return http.MethodPost
	case path == "/health":
		return http.MethodGet
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 3 && parts[0] == "developers" && parts[1] != "" && (parts[2] == "events" || parts[2] == "summary") {
		return http.MethodGet
	}
	return ""
}

// POST /events
func (h *Handler) createEvent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "corpo da requisição excede 16 KB")
			return
		}
		writeError(w, http.StatusBadRequest, "não foi possível ler o corpo da requisição")
		return
	}

	ev, err := h.svc.CreateEvent(r.Context(), body)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

// GET /developers/{developer_id}/events?limit=20&next_token=...
func (h *Handler) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, err := h.svc.ListEvents(r.Context(), r.PathValue("developer_id"), q.Get("limit"), q.Get("next_token"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// GET /developers/{developer_id}/summary?month=2026-12
func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	s, err := h.svc.Summary(r.Context(), r.PathValue("developer_id"), r.URL.Query().Get("month"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// GET /health: 200 se a API está no ar e acessa o DynamoDB; 503 caso contrário.
func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Health(r.Context()); err != nil {
		h.log.Warn("health check falhou",
			slog.String("request_id", requestIDFrom(r.Context())), slog.Any("error", err))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// fail traduz erros do service em respostas HTTP. Detalhes internos (mensagens
// do SDK, nomes de tabela etc.) vão só para o log, nunca para o cliente.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr *model.ValidationError
	switch {
	case errors.As(err, &verr):
		writeJSON(w, http.StatusBadRequest, map[string]any{"errors": verr.Errors})
	case errors.Is(err, model.ErrDuplicate):
		writeError(w, http.StatusConflict, "evento já registrado (event_id duplicado)")
	case errors.Is(err, model.ErrNotFound):
		writeError(w, http.StatusNotFound, "nenhum dado encontrado para esta pessoa desenvolvedora")
	case errors.Is(err, context.DeadlineExceeded):
		h.logInternal(r, err)
		writeError(w, http.StatusGatewayTimeout, "tempo de resposta esgotado")
	default:
		h.logInternal(r, err)
		writeError(w, http.StatusInternalServerError, "erro interno")
	}
}

func (h *Handler) logInternal(r *http.Request, err error) {
	h.log.Error("erro ao processar requisição",
		slog.String("request_id", requestIDFrom(r.Context())),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Any("error", err))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// Erro de escrita aqui significa que o cliente desconectou; não há o que fazer.
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
