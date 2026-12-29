package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/isa/ai-usage-tracker/api/internal/model"
)

// fakeDB devolve respostas fixas, sem rede. Serve para testar a tradução de
// erros e a lógica de paginação do repository.
type fakeDB struct {
	txErr    error
	txInput  *dynamodb.TransactWriteItemsInput
	queryOut *dynamodb.QueryOutput
	queryIn  *dynamodb.QueryInput
}

func (f *fakeDB) TransactWriteItems(_ context.Context, in *dynamodb.TransactWriteItemsInput, _ ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error) {
	f.txInput = in
	return &dynamodb.TransactWriteItemsOutput{}, f.txErr
}

func (f *fakeDB) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	f.queryIn = in
	return f.queryOut, nil
}

func (f *fakeDB) DescribeTable(context.Context, *dynamodb.DescribeTableInput, ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	return &dynamodb.DescribeTableOutput{Table: &types.TableDescription{TableStatus: types.TableStatusCreating}}, nil
}

var sample = model.Event{
	EventID: "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c", DeveloperID: "dev-1", Tool: model.ToolDevin,
	Quantity: 2, CostUSD: 4.5, Timestamp: time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC),
}

func TestPutEvent_WritesEventAndLockAtomically(t *testing.T) {
	db := &fakeDB{}
	if err := NewWithClient(db, "t").PutEvent(context.Background(), sample); err != nil {
		t.Fatal(err)
	}
	items := db.txInput.TransactItems
	if len(items) != 2 {
		t.Fatalf("esperava 2 itens na transação, veio %d", len(items))
	}
	for i, ti := range items {
		if aws.ToString(ti.Put.ConditionExpression) != "attribute_not_exists(pk)" {
			t.Errorf("item %d sem condição de não-existência", i)
		}
	}
	pk := items[0].Put.Item["pk"].(*types.AttributeValueMemberS).Value
	sk := items[0].Put.Item["sk"].(*types.AttributeValueMemberS).Value
	if pk != "DEV#dev-1" || sk != "TS#2026-12-15T10:30:00.000000000Z#8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c" {
		t.Errorf("chaves inesperadas: %s / %s", pk, sk)
	}
	if lockPK := items[1].Put.Item["pk"].(*types.AttributeValueMemberS).Value; lockPK != "EVENT#8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c" {
		t.Errorf("pk do item de trava = %s", lockPK)
	}
}

func TestPutEvent_MapsConditionFailureToDuplicate(t *testing.T) {
	db := &fakeDB{txErr: &types.TransactionCanceledException{CancellationReasons: []types.CancellationReason{
		{Code: aws.String("None")}, {Code: aws.String("ConditionalCheckFailed")},
	}}}
	if err := NewWithClient(db, "t").PutEvent(context.Background(), sample); !errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("esperava ErrDuplicate, veio %v", err)
	}
}

func TestPutEvent_OtherErrorsAreNotDuplicates(t *testing.T) {
	db := &fakeDB{txErr: &types.TransactionCanceledException{CancellationReasons: []types.CancellationReason{
		{Code: aws.String("ThrottlingError")},
	}}}
	err := NewWithClient(db, "t").PutEvent(context.Background(), sample)
	if err == nil || errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("throttling não pode virar 409: %v", err)
	}
}

func TestListEvents_UsesLimitPlusOneForNextToken(t *testing.T) {
	mk := func(sk string) map[string]types.AttributeValue {
		return map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "DEV#dev-1"}, "sk": &types.AttributeValueMemberS{Value: sk},
			"event_id": &types.AttributeValueMemberS{Value: "x"}, "tool": &types.AttributeValueMemberS{Value: "devin"},
			"quantity": &types.AttributeValueMemberN{Value: "1"}, "cost_usd": &types.AttributeValueMemberN{Value: "1"},
			"timestamp": &types.AttributeValueMemberS{Value: "2026-12-15T10:30:00Z"},
		}
	}
	db := &fakeDB{queryOut: &dynamodb.QueryOutput{Items: []map[string]types.AttributeValue{mk("sk3"), mk("sk2"), mk("sk1")}}}

	events, next, err := NewWithClient(db, "t").ListEvents(context.Background(), "dev-1", 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := aws.ToInt32(db.queryIn.Limit); got != 3 {
		t.Errorf("Limit enviado = %d, esperado limit+1 = 3", got)
	}
	if aws.ToBool(db.queryIn.ScanIndexForward) {
		t.Errorf("deveria consultar em ordem decrescente")
	}
	if len(events) != 2 || next != "sk2" {
		t.Errorf("eventos=%d next=%q, esperado 2 e sk2", len(events), next)
	}

	// Sem item extra, não há próxima página.
	db.queryOut = &dynamodb.QueryOutput{Items: []map[string]types.AttributeValue{mk("sk2"), mk("sk1")}}
	events, next, _ = NewWithClient(db, "t").ListEvents(context.Background(), "dev-1", 2, "")
	if len(events) != 2 || next != "" {
		t.Errorf("eventos=%d next=%q, esperado 2 e vazio", len(events), next)
	}
}

func TestPing_RequiresActiveTable(t *testing.T) {
	if err := NewWithClient(&fakeDB{}, "t").Ping(context.Background()); err == nil {
		t.Error("tabela em CREATING não deveria ser considerada saudável")
	}
}
