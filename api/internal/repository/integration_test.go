//go:build integration

// Testes de integração contra um DynamoDB de verdade (LocalStack). Não rodam
// no `go test ./...` comum. Para executar, com o compose no ar:
//
//	DYNAMODB_ENDPOINT=http://localhost:4566 AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test \
//	  go test -tags=integration ./internal/repository/...
//
// Cada execução cria (e apaga no final) uma tabela própria, sem tocar na
// tabela usage_events.
package repository_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/isa/ai-usage-tracker/api/internal/config"
	"github.com/isa/ai-usage-tracker/api/internal/model"
	"github.com/isa/ai-usage-tracker/api/internal/repository"
	"github.com/isa/ai-usage-tracker/api/internal/service"
)

// adminClient devolve um cliente completo do DynamoDB, só para criar e apagar
// a tabela de teste.
func adminClient(ctx context.Context, cfg config.Config) *dynamodb.Client {
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(cfg.Region))
	if err != nil {
		panic(err)
	}
	return dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) { o.BaseEndpoint = aws.String(cfg.Endpoint) })
}

func setup(t *testing.T) *service.Service {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_ENDPOINT não definido")
	}
	ctx := context.Background()
	table := fmt.Sprintf("it_%d", time.Now().UnixNano())
	cfg := config.Config{Endpoint: endpoint, Region: "us-east-1", Table: table}

	repo, err := repository.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Cliente extra, só para criar/apagar a tabela de teste.
	admin := adminClient(ctx, cfg)
	_, err = admin.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(table), BillingMode: types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(table)}) })
	return service.New(repo, time.Now)
}

func body(n int, dev, tool string, qty float64, ts string) []byte {
	return []byte(fmt.Sprintf(`{"event_id":"00000000-0000-4000-8000-%012d","developer_id":%q,"tool":%q,
	  "quantity":%v,"cost_usd":1.5,"timestamp":%q}`, n, dev, tool, qty, ts))
}

func TestEndToEndAgainstDynamoDB(t *testing.T) {
	svc := setup(t)
	ctx := context.Background()

	if err := svc.Health(ctx); err != nil {
		t.Fatalf("health: %v", err)
	}
	for i := 1; i <= 5; i++ {
		ts := fmt.Sprintf("2026-12-%02dT10:00:00Z", i)
		if _, err := svc.CreateEvent(ctx, body(i, "dev-1", "copilot", float64(i), ts)); err != nil {
			t.Fatalf("evento %d: %v", i, err)
		}
	}
	if _, err := svc.CreateEvent(ctx, body(6, "dev-1", "devin", 2, "2026-11-30T23:59:59Z")); err != nil {
		t.Fatal(err)
	}

	// Duplicado (mesmo event_id) é rejeitado e não altera o resumo.
	if _, err := svc.CreateEvent(ctx, body(1, "dev-1", "copilot", 99, "2026-12-01T10:00:00Z")); !errors.Is(err, model.ErrDuplicate) {
		t.Fatalf("esperava ErrDuplicate, veio %v", err)
	}

	// Paginação do mais recente para o mais antigo, sem página vazia no final.
	p1, err := svc.ListEvents(ctx, "dev-1", "2", "")
	if err != nil || len(p1.Items) != 2 || p1.Items[0].Quantity != 5 || p1.NextToken == "" {
		t.Fatalf("página 1: %v %+v", err, p1)
	}
	p2, _ := svc.ListEvents(ctx, "dev-1", "2", p1.NextToken)
	p3, _ := svc.ListEvents(ctx, "dev-1", "2", p2.NextToken)
	if len(p2.Items) != 2 || len(p3.Items) != 2 || p3.NextToken != "" {
		t.Fatalf("páginas: %+v %+v", p2, p3)
	}
	if p3.Items[1].Tool != model.ToolDevin { // o evento de novembro é o mais antigo
		t.Errorf("último item deveria ser o de novembro: %+v", p3.Items)
	}

	// Resumo de dezembro ignora o evento de novembro e o duplicado.
	s, err := svc.Summary(ctx, "dev-1", "2026-12")
	if err != nil || s.TotalEvents != 5 || s.TotalCostUSD != 7.5 || s.ByTool[model.ToolCopilot].Quantity != 15 {
		t.Fatalf("resumo: %v %+v", err, s)
	}
	if _, err := svc.Summary(ctx, "ninguem", "2026-12"); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("esperava ErrNotFound, veio %v", err)
	}
}
