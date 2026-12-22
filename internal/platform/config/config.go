package config

import (
	"fmt"

	"github.com/caarlos0/env/v11"
)

type Environment string

const (
	Development Environment = "development"
	Staging     Environment = "staging"
	Production  Environment = "production"
)

func (e *Environment) UnmarshalText(text []byte) error {
	switch value := Environment(text); value {
	case Development, Staging, Production:
		*e = value
		return nil
	default:
		return fmt.Errorf("%q is not development, staging or production", text)
	}
}

type Config struct {
	Environment    Environment `env:"APP_ENV" envDefault:"production"`
	Port           uint16      `env:"PORT" envDefault:"8080"`
	DatabaseURL    string      `env:"DATABASE_URL,required,notEmpty"`
	DevToken       string      `env:"DEV_TOKEN"`
	TrustedProxies []string    `env:"TRUSTED_PROXIES"`
	OTLPEndpoint   string      `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
}

func Load() (Config, error) {
	return env.ParseAs[Config]()
}

func (c Config) DevRoutes() bool {
	return c.DevToken != "" && (c.Environment == Development || c.Environment == Staging)
}
