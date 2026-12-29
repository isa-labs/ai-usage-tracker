// Package model define os tipos compartilhados entre as camadas da API
// (handler, service e repository). Não depende de nenhuma delas.
package model

import (
	"errors"
	"time"
)

// Tool é uma das ferramentas de IA monitoradas.
type Tool string

const (
	ToolDevin   Tool = "devin"   // quantity em ACUs
	ToolCopilot Tool = "copilot" // quantity em requisições
	ToolBedrock Tool = "bedrock" // quantity em tokens
)

// Tools lista as ferramentas aceitas, na ordem usada nas mensagens de erro.
var Tools = []Tool{ToolDevin, ToolCopilot, ToolBedrock}

// Valid informa se t é uma ferramenta conhecida (comparação exata, minúsculas).
func (t Tool) Valid() bool {
	for _, known := range Tools {
		if t == known {
			return true
		}
	}
	return false
}

// EventInput é o corpo bruto do POST /events. Ponteiros permitem distinguir
// "campo ausente" (nil) de "campo com valor zero".
type EventInput struct {
	EventID     *string
	DeveloperID *string
	Tool        *string
	Quantity    *float64
	CostUSD     *float64
	Timestamp   *string
}

// Event é um evento de consumo já validado e normalizado
// (event_id em minúsculas, timestamp em UTC).
type Event struct {
	EventID     string    `json:"event_id"`
	DeveloperID string    `json:"developer_id"`
	Tool        Tool      `json:"tool"`
	Quantity    float64   `json:"quantity"`
	CostUSD     float64   `json:"cost_usd"`
	Timestamp   time.Time `json:"timestamp"`
}

// EventItem é a visão de um evento na listagem (o developer_id já está na URL).
type EventItem struct {
	EventID   string    `json:"event_id"`
	Tool      Tool      `json:"tool"`
	Quantity  float64   `json:"quantity"`
	CostUSD   float64   `json:"cost_usd"`
	Timestamp time.Time `json:"timestamp"`
}

// EventPage é uma página da listagem. NextToken só aparece quando há mais itens.
type EventPage struct {
	Items     []EventItem `json:"items"`
	NextToken string      `json:"next_token,omitempty"`
}

// ToolSummary agrega o consumo de uma ferramenta.
type ToolSummary struct {
	Quantity float64 `json:"quantity"`
	CostUSD  float64 `json:"cost_usd"`
	Events   int     `json:"events"`
}

// Summary é o resumo mensal de uma pessoa desenvolvedora.
type Summary struct {
	DeveloperID  string               `json:"developer_id"`
	Month        string               `json:"month"`
	TotalCostUSD float64              `json:"total_cost_usd"`
	TotalEvents  int                  `json:"total_events"`
	ByTool       map[Tool]ToolSummary `json:"by_tool"`
	LastActivity *time.Time           `json:"last_activity"`
}

// FieldError descreve um problema de validação em um campo ou parâmetro.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError agrupa todos os erros de uma requisição (não só o primeiro).
type ValidationError struct {
	Errors []FieldError
}

func (e *ValidationError) Error() string { return "dados inválidos" }

// Erros sentinela compartilhados entre as camadas.
var (
	ErrDuplicate = errors.New("evento duplicado")
	ErrNotFound  = errors.New("não encontrado")
)
