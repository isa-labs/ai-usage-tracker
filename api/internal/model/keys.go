package model

import (
	"encoding/base64"
	"errors"
	"regexp"
	"time"
)

// Modelagem do DynamoDB (tabela única, chaves genéricas pk/sk):
//
//	Item de evento : pk = DEV#<developer_id>   sk = TS#<timestamp UTC>#<event_id>
//	Item de trava  : pk = EVENT#<event_id>     sk = LOCK
//
// O timestamp na sk tem largura fixa (nanossegundos, UTC), então a ordem
// alfabética da sk é a ordem cronológica. Isso permite listar do mais recente
// para o mais antigo (ScanIndexForward=false) e buscar um mês inteiro com
// begins_with(sk, "TS#2026-12-"), ambos com uma única Query.
// O item de trava garante unicidade do event_id (idempotência), veja
// repository.PutEvent.

const (
	skPrefix     = "TS#"
	skTimeLayout = "2006-01-02T15:04:05.000000000Z" // "Z" literal: sempre UTC
	// LockSK é a sort key fixa do item de trava.
	LockSK = "LOCK"
)

// skPattern é o formato exato de uma sort key de evento. Usado para validar o
// next_token recebido do cliente antes de entregá-lo ao DynamoDB.
var skPattern = regexp.MustCompile(
	`^TS#\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{9}Z#[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ErrInvalidToken indica um next_token malformado ou adulterado.
var ErrInvalidToken = errors.New("next_token inválido")

// DeveloperPK devolve a partition key dos eventos de uma pessoa.
func DeveloperPK(developerID string) string { return "DEV#" + developerID }

// EventLockPK devolve a partition key do item de trava de um evento.
func EventLockPK(eventID string) string { return "EVENT#" + eventID }

// SortKey devolve a sort key de um evento.
func SortKey(ts time.Time, eventID string) string {
	return skPrefix + ts.UTC().Format(skTimeLayout) + "#" + eventID
}

// EventSKPrefix é o prefixo comum a todas as sort keys de evento.
func EventSKPrefix() string { return skPrefix }

// MonthSKPrefix devolve o prefixo das sort keys de um mês (ex.: "TS#2026-12-").
func MonthSKPrefix(month time.Time) string {
	return skPrefix + month.UTC().Format("2006-01-")
}

// EncodeToken transforma uma sort key em um next_token opaco para o cliente.
func EncodeToken(sk string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(sk))
}

// DecodeToken faz o caminho inverso e rejeita qualquer valor que não tenha
// exatamente o formato de uma sort key de evento. O token só carrega a sk: a
// partition key vem sempre do caminho da URL, então um token adulterado nunca
// consegue apontar para os dados de outra pessoa.
func DecodeToken(token string) (string, error) {
	if len(token) > 200 {
		return "", ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", ErrInvalidToken
	}
	sk := string(raw)
	if !skPattern.MatchString(sk) {
		return "", ErrInvalidToken
	}
	return sk, nil
}
