package service

import (
	"math"
	"time"

	"github.com/isa/ai-usage-tracker/api/internal/model"
)

// BuildSummary agrega os eventos de um mês. Todas as ferramentas aparecem em
// by_tool (zeradas quando não houve uso), para o formato da resposta ser
// sempre o mesmo. last_activity é o evento mais recente do mês (null se não
// houver nenhum).
func BuildSummary(developerID string, month time.Time, events []model.Event) model.Summary {
	s := model.Summary{
		DeveloperID: developerID,
		Month:       month.UTC().Format("2006-01"),
		ByTool:      make(map[model.Tool]model.ToolSummary, len(model.Tools)),
	}
	for _, t := range model.Tools {
		s.ByTool[t] = model.ToolSummary{}
	}

	var totalCost float64
	for _, e := range events {
		ts := s.ByTool[e.Tool]
		ts.Quantity += e.Quantity
		ts.CostUSD += e.CostUSD
		ts.Events++
		s.ByTool[e.Tool] = ts

		totalCost += e.CostUSD
		s.TotalEvents++

		if s.LastActivity == nil || e.Timestamp.After(*s.LastActivity) {
			t := e.Timestamp.UTC()
			s.LastActivity = &t
		}
	}

	// Arredonda para eliminar ruído de ponto flutuante (0.1+0.2 = 0.30000000000000004).
	for t, ts := range s.ByTool {
		ts.Quantity = round6(ts.Quantity)
		ts.CostUSD = round6(ts.CostUSD)
		s.ByTool[t] = ts
	}
	s.TotalCostUSD = round6(totalCost)
	return s
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }
