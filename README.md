# AI Usage Tracker

Versão simplificada de um controle de consumo de ferramentas de IA para desenvolvimento (Devin, GitHub Copilot e Amazon Bedrock).

- A **API**, escrita em Go, recebe os registros de consumo (chamados de "eventos"), confere se estão corretos, guarda no banco de dados e responde às consultas.
- Uma **tela web**, feita em Angular, mostra o consumo de cada pessoa desenvolvedora.
- O **banco de dados** é o DynamoDB, rodando no seu computador por meio do LocalStack (um simulador gratuito da AWS).

```
Gravar    curl / seed.sh ──▶ API (Go, porta 8080) ──▶ DynamoDB (LocalStack, porta 4566)
Consultar Tela (Angular, porta 4200) ──/api──▶ API (Go, porta 8080) ──▶ DynamoDB
```

## Como rodar

Pré-requisito: Docker com Docker Compose v2.

```bash
docker compose up --build     # sobe o banco, a API e a tela
./scripts/seed.sh             # em outro terminal: carrega dados de exemplo
```

| Serviço | Endereço              |
|---------|-----------------------|
| Tela    | http://localhost:4200 |
| API     | http://localhost:8080 |
| Banco   | http://localhost:4566 |

A tabela do banco é criada sozinha quando o ambiente sobe (`infra/localstack/init-aws.sh`).

Os dados ficam **na memória do LocalStack**. Quando o ambiente é desligado (`docker compose down`), eles somem. Basta rodar o `seed.sh` de novo. Ele pode ser repetido sem problema: eventos que já existem são apenas ignorados.

Na tela, consulte `dev-ana`, `dev-bruno` ou `dev-carla`, que são as pessoas criadas pelo `seed.sh`.

### Testes

```bash
cd api && go test -race ./...         # testes da API (não precisam do Docker)
cd frontend && npm ci && npm test     # testes da tela

# testes que usam o banco de verdade, com o ambiente já no ar:
make test-integration
```

## API

| Método | Rota | O que faz |
|--------|------|-----------|
| `POST` | `/events` | Confere e grava um evento. Responde `201` (gravado), `400` (dados inválidos, com a lista de **todos** os erros) ou `409` (esse `event_id` já foi enviado antes) |
| `GET`  | `/developers/{id}/events?limit=20&next_token=` | Lista os eventos da pessoa, do mais recente para o mais antigo. `limit` vai de 1 a 100 (padrão 20) |
| `GET`  | `/developers/{id}/summary?month=2026-12` | Resumo do mês. Sem `month`, usa o mês atual (em UTC) |
| `GET`  | `/health` | Responde `200` se a API está no ar e consegue falar com o banco, senão `503` |

Exemplos:

```bash
curl -X POST localhost:8080/events -d '{
  "event_id": "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c", "developer_id": "dev-123", "tool": "devin",
  "quantity": 12.5, "cost_usd": 28.13, "timestamp": "2026-12-15T10:30:00Z" }'

curl "localhost:8080/developers/dev-123/events?limit=2"
curl "localhost:8080/developers/dev-123/summary?month=2026-12"
```

Exemplo de resposta quando os dados são inválidos (`400`):

```json
{ "errors": [ { "field": "tool", "message": "deve ser um de: devin, copilot, bedrock" },
              { "field": "quantity", "message": "deve ser maior que 0" } ] }
```

Outros códigos de resposta usados:
- `404`: a pessoa não tem nenhum evento registrado.
- `200` com totais zerados: a pessoa já tem eventos, mas nenhum naquele mês.
- `400`: parâmetro inválido na consulta (por exemplo `month=abc` ou `limit=0`).
- `413`: o envio é grande demais (acima de 16 KB).
- `503`: no `/health`, quando o banco não responde.
- `500` ou `504`: erro interno ou demora excessiva. A resposta traz só uma mensagem genérica, e o detalhe fica no registro (log) do servidor.

## DynamoDB

O DynamoDB guarda cada item com uma **chave de partição** (`pk`) e uma **chave de ordenação** (`sk`). A `pk` define em qual "gaveta" o item fica, e a `sk` define a ordem dentro da gaveta. Usei uma tabela só (`usage_events`).

| Item | `pk` | `sk` |
|------|------|------|
| Evento | `DEV#<developer_id>` | `TS#<data e hora em UTC>#<event_id>` |
| Marca de "evento já recebido" | `EVENT#<event_id>` | `LOCK` |

Como cada pedido do enunciado é atendido:

1. **Gravar um evento.** A API grava dois itens de uma vez: o evento e uma "marca" com o `event_id`. Os dois só são gravados se ainda não existirem. Se a marca já existe, nada é gravado e a API responde `409`. Isso garante que o mesmo evento não entre duas vezes, mesmo que dois envios iguais cheguem ao mesmo tempo.
2. **Listar eventos.** Busca-se só na gaveta da pessoa, do mais novo para o mais antigo. Como a data fica sempre no mesmo formato e em UTC, a ordem alfabética é a ordem do tempo. A página seguinte é pedida com o `next_token`, que aponta para o último evento já mostrado.
3. **Resumo do mês.** Busca-se na gaveta da pessoa só os itens cujo `sk` começa com o mês pedido (por exemplo `TS#2026-12-`). A soma é feita pela API.

**Por que a gaveta é a pessoa:** as duas consultas de leitura sempre informam o `developer_id`, então cada uma lê uma gaveta só e nunca precisa varrer a tabela inteira.

**Por que a marca fica em outra gaveta:** assim o banco consegue conferir, sozinho, se um `event_id` já foi usado por qualquer pessoa, sem precisar de um índice extra.

## Decisões e cuidados com segurança

- **Organização do código**: três camadas. `handler` recebe e responde as chamadas HTTP, `service` aplica as regras (validações e resumo) e `repository` fala com o banco. Nos testes, o banco é trocado por uma versão em memória (`memstore`), por isso eles rodam sem Docker.
- **Validação**: todos os campos do enunciado são conferidos, e todos os erros voltam de uma vez. Valor com tipo errado (por exemplo `"quantity": "12"`) também vira erro naquele campo.
- **Proteção contra injeção de dados**: o banco só recebe consultas com valores separados do texto da consulta, nunca texto montado a partir do que o usuário enviou. O `developer_id` só aceita letras, números, `.`, `_` e `-` (até 64 caracteres), porque o `#` é usado para separar partes da chave. O `event_id` precisa ser um UUID. O `next_token` é conferido contra um formato exato, e a pessoa vem sempre da URL, então um token alterado não dá acesso a dados de outra pessoa.
- **Limites de proteção** (não pedidos no enunciado): `quantity` até 1e12, `cost_usd` até 1e9 e corpo do `POST` até 16 KB. Isso evita números tão grandes que quebrariam a soma e a resposta.
- **Proteções do servidor**: tempo máximo de leitura, escrita e espera; limite de 8 segundos por pedido; cabeçalhos de segurança nas respostas; recuperação automática se o código travar em um pedido; desligamento sem cortar pedidos em andamento (até 10 segundos); e nenhuma resposta mostra detalhes internos.
- **Registros (logs)**: uma linha em JSON por pedido, com identificador, método, caminho, status e duração. O identificador do pedido é criado pelo servidor (não aceito de quem chama) e devolvido no cabeçalho `X-Request-ID`. O conteúdo enviado não é registrado.
- **Velocidade**: uma única consulta ao banco por pedido, reaproveitamento de conexões e no máximo 3 novas tentativas automáticas em caso de falha. A leitura é feita com consistência forte, para que quem acabou de gravar já veja o dado. Isso custa o dobro de capacidade de leitura, o que é aceitável aqui.
- **Containers**: a API roda como usuário sem privilégios, em uma imagem mínima (`distroless`), com sistema de arquivos somente leitura e sem permissões extras. As portas só aceitam conexões do próprio computador (`127.0.0.1`).
- **Tela e API**: o servidor da tela (nginx) repassa as chamadas `/api/*` para a API na mesma origem, então não é preciso configurar CORS. O Angular já protege os textos exibidos, e o `developer_id` é codificado antes de entrar na URL.
- **Versão fixa do LocalStack (3.8.1)**: as versões lançadas a partir de março de 2026 exigem conta e token. A versão fixada não exige nada e atende o DynamoDB. Para usar a mais recente, crie uma conta gratuita em localstack.cloud, gere um token e troque a imagem para `localstack/localstack:latest`, com `LOCALSTACK_AUTH_TOKEN` em `environment`.

## Limitações e o que eu faria com mais tempo

- **O resumo é calculado a cada consulta**: a API lê todos os eventos do mês. Se houvesse muitos eventos, eu guardaria o total de cada mês já somado e o atualizaria a cada novo evento.
- **Não há login nem limite de pedidos**: isso estava fora do escopo. Em produção, a API ficaria atrás de um serviço que exige login e limita a quantidade de pedidos.
- **Os dados do LocalStack não são mantidos** quando o ambiente é recriado, porque guardar dados em disco é um recurso pago dele. Na AWS de verdade, a tabela seria criada por código e teria backup contínuo.
- **O mês usa o horário UTC**, e não o fuso de quem consulta.
- **Evento novo faz duas gravações**, porque além do evento é gravada a marca que evita duplicidade. É o preço de impedir repetição sem usar um índice extra.
- **Melhorias futuras**: métricas, rastreamento de pedidos, e rodar os testes de integração também no CI (hoje o CI roda os testes da API e da tela).

## Itens opcionais do enunciado que foram feitos

`409` para evento repetido · paginação com `next_token` e botão "carregar mais" · logs em JSON · desligamento sem cortar pedidos · Dockerfile em etapas (multi-stage) · CI no GitHub Actions · Makefile · testes de integração com o banco.

## Estrutura do projeto

```
api/            Go: cmd/api (início do programa), internal/{handler,service,repository,model,config,memstore}
frontend/       Angular (um componente, um serviço para chamar a API, testes com Vitest)
infra/localstack/init-aws.sh   cria a tabela no LocalStack
scripts/seed.sh                carrega dados de exemplo (pode ser repetido)
docker-compose.yml  Makefile  .github/workflows/ci.yml
```

## Uso de IA

Usei o Claude (Anthropic) como apoio no desenvolvimento para gerar a primeira versão da estrutura do projeto (API em Go, tela em Angular, Docker Compose, testes e scripts), discutir como organizar os dados no DynamoDB e as medidas de segurança. Depois disso, revisei todo o código, rodei os testes e o ambiente completo, e estudei as partes que eu ainda não conhecia (camadas, interfaces e erros em Go, consultas e transações no DynamoDB, componentes com signals no Angular) para conseguir explicá-las e alterá-las. Segue o prompt principal utilizado:

> Atue como um desenvolvedor experiente e estruture toda a parte de código do projeto descrito no case técnico anexo.
>
> **Escopo**
> - Implemente exatamente o que o case pede, sem sair do escopo.
>
> **Segurança e qualidade**
> - Analise possíveis problemas de segurança e implemente as proteções possíveis.
> - Considere em especial: injeção de dados, persistência dos dados, latência e segurança geral.
>
> **Documentação do código**
> - O código deve ser documentado de forma moderada, sem comentários excessivos: apenas explicações curtas da lógica de cada bloco.
> - Faça também a análise da documentação, do banco de dados e do que mais for necessário.
>
> **Setup**
> - Diga onde baixar cada ferramenta, como acessá-la e onde me cadastrar, quando for necessário.
>
> **Aprendizado**
> - Faça um resumo de como funciona a linguagem Go, com as principais estruturas, comparando com Python, que é a linguagem que eu já uso.
