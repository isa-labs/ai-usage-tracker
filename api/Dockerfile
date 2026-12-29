# Estágio 1: compila um binário estático.
FROM golang:1.24-alpine AS build
WORKDIR /src
# Copia só go.mod/go.sum primeiro: a camada de dependências fica em cache
# enquanto elas não mudarem.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# Estágio 2: imagem mínima, sem shell e sem gerenciador de pacotes, rodando
# como usuário sem privilégios.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]
