// Package config lê a configuração da API a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
)

// Config reúne tudo que a API precisa para subir.
type Config struct {
	Port     string // PORT              (padrão 8080)
	Table    string // DYNAMODB_TABLE    (padrão usage_events)
	Endpoint string // DYNAMODB_ENDPOINT (vazio = AWS real; LocalStack: http://localstack:4566)
	Region   string // AWS_REGION        (padrão us-east-1)
	LogLevel string // LOG_LEVEL         (debug|info|warn|error, padrão info)
}

var tableNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,255}$`)

// Load lê e valida as variáveis de ambiente.
func Load() (Config, error) {
	cfg := Config{
		Port:     getenv("PORT", "8080"),
		Table:    getenv("DYNAMODB_TABLE", "usage_events"),
		Endpoint: os.Getenv("DYNAMODB_ENDPOINT"),
		Region:   getenv("AWS_REGION", "us-east-1"),
		LogLevel: getenv("LOG_LEVEL", "info"),
	}

	if p, err := strconv.Atoi(cfg.Port); err != nil || p < 1 || p > 65535 {
		return Config{}, fmt.Errorf("PORT inválida: %q", cfg.Port)
	}
	if !tableNamePattern.MatchString(cfg.Table) {
		return Config{}, fmt.Errorf("DYNAMODB_TABLE inválida: %q", cfg.Table)
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
