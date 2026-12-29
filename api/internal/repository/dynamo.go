// Package repository implementa o acesso ao DynamoDB (AWS SDK for Go v2).
// O modelo de chaves está documentado em model/keys.go e no README.
package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/isa/ai-usage-tracker/api/internal/config"
	"github.com/isa/ai-usage-tracker/api/internal/model"
)

// dynamoAPI lista só os métodos do cliente que usamos. Com isso, os testes
// trocam o DynamoDB real por um fake.
type dynamoAPI interface {
	TransactWriteItems(ctx context.Context, in *dynamodb.TransactWriteItemsInput, opts ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error)
	Query(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	DescribeTable(ctx context.Context, in *dynamodb.DescribeTableInput, opts ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error)
}

// Repository implementa service.Store sobre o DynamoDB.
type Repository struct {
	db    dynamoAPI
	table string
}

// New cria o cliente do DynamoDB. As credenciais vêm da cadeia padrão da AWS
// (variáveis AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY, perfil, role...). Se
// cfg.Endpoint estiver preenchido (LocalStack), o cliente aponta para ele.
func New(ctx context.Context, cfg config.Config) (*Repository, error) {
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.Region),
		// Prazo por tentativa HTTP e no máximo 3 tentativas: o SDK repete
		// sozinho erros transitórios (throttling, 5xx) com backoff.
		awsconfig.WithHTTPClient(awshttp.NewBuildableClient().WithTimeout(5*time.Second)),
		awsconfig.WithRetryMaxAttempts(3),
	)
	if err != nil {
		return nil, fmt.Errorf("carregando configuração da AWS: %w", err)
	}
	client := dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})
	return NewWithClient(client, cfg.Table), nil
}

// NewWithClient é usado pelos testes para injetar um cliente alternativo.
func NewWithClient(db dynamoAPI, table string) *Repository {
	return &Repository{db: db, table: table}
}

// item é o formato gravado no DynamoDB (os rótulos dynamodbav dão o nome dos
// atributos). O timestamp é guardado como texto RFC 3339 em UTC.
type item struct {
	PK          string  `dynamodbav:"pk"`
	SK          string  `dynamodbav:"sk"`
	EventID     string  `dynamodbav:"event_id"`
	DeveloperID string  `dynamodbav:"developer_id"`
	Tool        string  `dynamodbav:"tool"`
	Quantity    float64 `dynamodbav:"quantity"`
	CostUSD     float64 `dynamodbav:"cost_usd"`
	Timestamp   string  `dynamodbav:"timestamp"`
}

func (it item) toEvent(developerID string) (model.Event, error) {
	ts, err := time.Parse(time.RFC3339Nano, it.Timestamp)
	if err != nil {
		return model.Event{}, fmt.Errorf("timestamp corrompido no item %s: %w", it.SK, err)
	}
	return model.Event{
		EventID:     it.EventID,
		DeveloperID: developerID,
		Tool:        model.Tool(it.Tool),
		Quantity:    it.Quantity,
		CostUSD:     it.CostUSD,
		Timestamp:   ts.UTC(),
	}, nil
}

// PutEvent grava o evento e o item de trava numa única transação. Cada Put
// tem a condição attribute_not_exists(pk): se o event_id já foi usado, o item
// de trava existe, a transação inteira é cancelada (nada é gravado) e o erro
// vira model.ErrDuplicate. Isso é o que torna o POST idempotente mesmo com
// requisições concorrentes com o mesmo event_id.
func (r *Repository) PutEvent(ctx context.Context, ev model.Event) error {
	eventItem, err := attributevalue.MarshalMap(item{
		PK:          model.DeveloperPK(ev.DeveloperID),
		SK:          model.SortKey(ev.Timestamp, ev.EventID),
		EventID:     ev.EventID,
		DeveloperID: ev.DeveloperID,
		Tool:        string(ev.Tool),
		Quantity:    ev.Quantity,
		CostUSD:     ev.CostUSD,
		Timestamp:   ev.Timestamp.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return fmt.Errorf("serializando evento: %w", err)
	}
	lockItem := map[string]types.AttributeValue{
		"pk": &types.AttributeValueMemberS{Value: model.EventLockPK(ev.EventID)},
		"sk": &types.AttributeValueMemberS{Value: model.LockSK},
	}

	notExists := aws.String("attribute_not_exists(pk)")
	_, err = r.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{TableName: &r.table, Item: eventItem, ConditionExpression: notExists}},
			{Put: &types.Put{TableName: &r.table, Item: lockItem, ConditionExpression: notExists}},
		},
	})
	if err == nil {
		return nil
	}

	var canceled *types.TransactionCanceledException
	if errors.As(err, &canceled) {
		for _, reason := range canceled.CancellationReasons {
			if aws.ToString(reason.Code) == "ConditionalCheckFailed" {
				return model.ErrDuplicate
			}
		}
	}
	return fmt.Errorf("gravando evento: %w", err)
}

// ListEvents faz UMA Query na partição da pessoa, em ordem decrescente de sk
// (mais recente primeiro). Pede limit+1 itens: se vier o item extra, há mais
// páginas, e o next_token aponta para o último item devolvido. Assim nunca
// existe uma "última página vazia".
func (r *Repository) ListEvents(ctx context.Context, developerID string, limit int, startSK string) ([]model.Event, string, error) {
	in := &dynamodb.QueryInput{
		TableName:              &r.table,
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":     &types.AttributeValueMemberS{Value: model.DeveloperPK(developerID)},
			":prefix": &types.AttributeValueMemberS{Value: model.EventSKPrefix()},
		},
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int32(int32(limit + 1)),
		// Leitura fortemente consistente: quem acabou de gravar enxerga o dado.
		ConsistentRead: aws.Bool(true),
	}
	if startSK != "" {
		in.ExclusiveStartKey = map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: model.DeveloperPK(developerID)},
			"sk": &types.AttributeValueMemberS{Value: startSK},
		}
	}

	out, err := r.db.Query(ctx, in)
	if err != nil {
		return nil, "", fmt.Errorf("listando eventos: %w", err)
	}
	var items []item
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
		return nil, "", fmt.Errorf("lendo itens: %w", err)
	}

	nextSK := ""
	if len(items) > limit {
		items = items[:limit]
		nextSK = items[len(items)-1].SK
	}
	events := make([]model.Event, 0, len(items))
	for _, it := range items {
		ev, err := it.toEvent(developerID)
		if err != nil {
			return nil, "", err
		}
		events = append(events, ev)
	}
	return events, nextSK, nil
}

// EventsInMonth traz todos os eventos do mês com begins_with(sk, "TS#AAAA-MM-")
// e segue a paginação interna do DynamoDB (cada resposta tem no máximo 1 MB).
// A projeção devolve só os atributos necessários para o resumo, reduzindo o
// tráfego. O resumo é calculado na leitura (veja "Limitações" no README).
func (r *Repository) EventsInMonth(ctx context.Context, developerID string, month time.Time) ([]model.Event, error) {
	in := &dynamodb.QueryInput{
		TableName:              &r.table,
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :prefix)"),
		ProjectionExpression:   aws.String("#e, #t, #q, #c, #ts"),
		ExpressionAttributeNames: map[string]string{
			"#e": "event_id", "#t": "tool", "#q": "quantity", "#c": "cost_usd", "#ts": "timestamp",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":     &types.AttributeValueMemberS{Value: model.DeveloperPK(developerID)},
			":prefix": &types.AttributeValueMemberS{Value: model.MonthSKPrefix(month)},
		},
		ConsistentRead: aws.Bool(true),
	}

	var events []model.Event
	for {
		out, err := r.db.Query(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("consultando eventos do mês: %w", err)
		}
		var items []item
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
			return nil, fmt.Errorf("lendo itens: %w", err)
		}
		for _, it := range items {
			ev, err := it.toEvent(developerID)
			if err != nil {
				return nil, err
			}
			events = append(events, ev)
		}
		if len(out.LastEvaluatedKey) == 0 {
			return events, nil
		}
		in.ExclusiveStartKey = out.LastEvaluatedKey
	}
}

// HasEvents verifica se existe pelo menos um evento da pessoa (Query com Limit 1).
func (r *Repository) HasEvents(ctx context.Context, developerID string) (bool, error) {
	out, err := r.db.Query(ctx, &dynamodb.QueryInput{
		TableName:              &r.table,
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :prefix)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":     &types.AttributeValueMemberS{Value: model.DeveloperPK(developerID)},
			":prefix": &types.AttributeValueMemberS{Value: model.EventSKPrefix()},
		},
		Limit:          aws.Int32(1),
		ConsistentRead: aws.Bool(true),
		Select:         types.SelectCount,
	})
	if err != nil {
		return false, fmt.Errorf("verificando eventos: %w", err)
	}
	return out.Count > 0, nil
}

// Ping confirma que a tabela existe e está ativa (usado pelo /health).
func (r *Repository) Ping(ctx context.Context) error {
	out, err := r.db.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: &r.table})
	if err != nil {
		return fmt.Errorf("describe table: %w", err)
	}
	if out.Table == nil || out.Table.TableStatus != types.TableStatusActive {
		return errors.New("tabela não está ativa")
	}
	return nil
}
