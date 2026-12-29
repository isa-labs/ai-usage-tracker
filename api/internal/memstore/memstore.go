// Package memstore é um armazenamento em memória que implementa service.Store.
// Existe apenas para os testes unitários (service e handler), que assim rodam
// sem Docker. Reproduz o comportamento do repository do DynamoDB: ordenação
// pela sort key, paginação e rejeição de event_id duplicado.
package memstore

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/model"
)

// Store guarda os eventos em memória.
type Store struct {
	mu       sync.Mutex
	byDev    map[string][]model.Event
	ids      map[string]bool
	PingErr  error // permite simular o armazenamento fora do ar
	PutError error // permite simular falha de gravação
}

// New cria um Store vazio.
func New() *Store {
	return &Store{byDev: map[string][]model.Event{}, ids: map[string]bool{}}
}

func (s *Store) PutEvent(_ context.Context, ev model.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.PutError != nil {
		return s.PutError
	}
	if s.ids[ev.EventID] {
		return model.ErrDuplicate
	}
	s.ids[ev.EventID] = true
	s.byDev[ev.DeveloperID] = append(s.byDev[ev.DeveloperID], ev)
	return nil
}

// sorted devolve os eventos do mais recente para o mais antigo, pela mesma
// chave de ordenação usada no DynamoDB.
func (s *Store) sorted(developerID string) []model.Event {
	evs := append([]model.Event(nil), s.byDev[developerID]...)
	sort.Slice(evs, func(i, j int) bool {
		return model.SortKey(evs[i].Timestamp, evs[i].EventID) > model.SortKey(evs[j].Timestamp, evs[j].EventID)
	})
	return evs
}

func (s *Store) ListEvents(_ context.Context, developerID string, limit int, startSK string) ([]model.Event, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []model.Event
	for _, e := range s.sorted(developerID) {
		if startSK != "" && model.SortKey(e.Timestamp, e.EventID) >= startSK {
			continue // já foi entregue na página anterior
		}
		out = append(out, e)
	}
	if len(out) <= limit {
		return out, "", nil
	}
	out = out[:limit]
	last := out[len(out)-1]
	return out, model.SortKey(last.Timestamp, last.EventID), nil
}

func (s *Store) EventsInMonth(_ context.Context, developerID string, month time.Time) ([]model.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := model.MonthSKPrefix(month)
	var out []model.Event
	for _, e := range s.sorted(developerID) {
		if strings.HasPrefix(model.SortKey(e.Timestamp, e.EventID), prefix) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Store) HasEvents(_ context.Context, developerID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.byDev[developerID]) > 0, nil
}

func (s *Store) Ping(context.Context) error {
	if s.PingErr != nil {
		return errors.New("simulado: " + s.PingErr.Error())
	}
	return nil
}
