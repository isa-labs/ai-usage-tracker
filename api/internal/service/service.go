// Package service contém as regras de negócio: validação dos eventos,
// paginação e cálculo do resumo mensal. Não conhece HTTP nem DynamoDB; fala
// com o armazenamento pela interface Store.
package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/model"
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

// Store é o que o service precisa do armazenamento. Quem usa define a
// interface (idioma de Go): assim o service é testado com um fake em memória
// e em produção recebe o repository do DynamoDB.
type Store interface {
	// PutEvent grava o evento de forma atômica e idempotente; devolve
	// model.ErrDuplicate se o event_id já existir.
	PutEvent(ctx context.Context, ev model.Event) error
	// ListEvents devolve até `limit` eventos, do mais recente para o mais
	// antigo, a partir de startSK (exclusivo; vazio = começo). nextSK é a sort
	// key do último item devolvido quando ainda há mais itens, senão "".
	ListEvents(ctx context.Context, developerID string, limit int, startSK string) (events []model.Event, nextSK string, err error)
	// EventsInMonth devolve todos os eventos do mês (UTC) da pessoa.
	EventsInMonth(ctx context.Context, developerID string, month time.Time) ([]model.Event, error)
	// HasEvents informa se a pessoa tem algum evento, em qualquer mês.
	HasEvents(ctx context.Context, developerID string) (bool, error)
	// Ping verifica se o armazenamento está acessível.
	Ping(ctx context.Context) error
}

// Service orquestra validação e armazenamento.
type Service struct {
	store Store
	now   func() time.Time // injetado para testes
}

// New cria o Service. Se now for nil, usa time.Now.
func New(store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}
}

// CreateEvent valida o corpo bruto e grava o evento.
// Erros possíveis: *model.ValidationError, model.ErrDuplicate ou erro do store.
func (s *Service) CreateEvent(ctx context.Context, body []byte) (model.Event, error) {
	in, typeErrs := ParseEventInput(body)
	ev, errs := ValidateEvent(in, s.now(), typeErrs)
	if len(errs) > 0 {
		return model.Event{}, &model.ValidationError{Errors: errs}
	}
	if err := s.store.PutEvent(ctx, ev); err != nil {
		return model.Event{}, err
	}
	return ev, nil
}

// ListEvents devolve uma página de eventos. limitStr e token vêm da query
// string (vazios = padrão). Devolve model.ErrNotFound se a pessoa não tem
// nenhum evento (primeira página vazia).
func (s *Service) ListEvents(ctx context.Context, developerID, limitStr, token string) (model.EventPage, error) {
	errs := validateDeveloperID(developerID)

	limit := defaultLimit
	if limitStr != "" {
		n, err := strconv.Atoi(limitStr)
		if err != nil || n < 1 || n > maxLimit {
			errs = append(errs, model.FieldError{Field: "limit", Message: "deve ser um inteiro entre 1 e 100"})
		} else {
			limit = n
		}
	}

	var startSK string
	if token != "" {
		sk, err := model.DecodeToken(token)
		if err != nil {
			errs = append(errs, model.FieldError{Field: "next_token", Message: "token inválido"})
		} else {
			startSK = sk
		}
	}
	if len(errs) > 0 {
		return model.EventPage{}, &model.ValidationError{Errors: errs}
	}

	events, nextSK, err := s.store.ListEvents(ctx, developerID, limit, startSK)
	if err != nil {
		return model.EventPage{}, err
	}
	if len(events) == 0 && startSK == "" {
		return model.EventPage{}, model.ErrNotFound
	}

	page := model.EventPage{Items: make([]model.EventItem, 0, len(events))}
	for _, e := range events {
		page.Items = append(page.Items, model.EventItem{
			EventID: e.EventID, Tool: e.Tool, Quantity: e.Quantity,
			CostUSD: e.CostUSD, Timestamp: e.Timestamp,
		})
	}
	if nextSK != "" {
		page.NextToken = model.EncodeToken(nextSK)
	}
	return page, nil
}

// Summary calcula o resumo de consumo do mês (formato YYYY-MM; vazio = mês
// corrente em UTC). Devolve model.ErrNotFound se a pessoa nunca teve eventos.
// Um mês sem eventos para quem já tem histórico devolve 200 com totais zerados.
func (s *Service) Summary(ctx context.Context, developerID, monthStr string) (model.Summary, error) {
	errs := validateDeveloperID(developerID)

	var month time.Time
	if monthStr == "" {
		n := s.now().UTC()
		month = time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC)
	} else {
		m, err := time.Parse("2006-01", monthStr)
		if err != nil {
			errs = append(errs, model.FieldError{Field: "month", Message: "deve estar no formato YYYY-MM (ex.: 2026-12)"})
		} else {
			month = m
		}
	}
	if len(errs) > 0 {
		return model.Summary{}, &model.ValidationError{Errors: errs}
	}

	events, err := s.store.EventsInMonth(ctx, developerID, month)
	if err != nil {
		return model.Summary{}, err
	}
	if len(events) == 0 {
		has, err := s.store.HasEvents(ctx, developerID)
		if err != nil {
			return model.Summary{}, err
		}
		if !has {
			return model.Summary{}, model.ErrNotFound
		}
	}
	return BuildSummary(developerID, month, events), nil
}

// Health verifica a conexão com o armazenamento.
func (s *Service) Health(ctx context.Context) error {
	if err := s.store.Ping(ctx); err != nil {
		return errors.Join(errors.New("armazenamento indisponível"), err)
	}
	return nil
}
