.PHONY: up down seed test test-api test-web test-integration vet logs

up:               ## sobe tudo (LocalStack, API e Frontend)
	docker compose up --build

down:             ## derruba tudo
	docker compose down

seed:             ## popula a API com dados de demonstração
	./scripts/seed.sh

vet:              ## análise estática do Go
	cd api && go vet ./...

test-api:         ## testes unitários do backend
	cd api && go test -race ./...

test-web:         ## testes do frontend
	cd frontend && npm test

test: test-api test-web

test-integration: ## testes contra o LocalStack (com o compose no ar)
	cd api && DYNAMODB_ENDPOINT=http://localhost:4566 AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test \
		go test -tags=integration -count=1 ./internal/repository/...

logs:
	docker compose logs -f api
