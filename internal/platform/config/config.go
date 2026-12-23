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

	JWTSecret       string     `env:"JWT_SECRET"`
	GoogleClientIDs []string   `env:"GOOGLE_CLIENT_IDS"`
	Apple           Apple      `envPrefix:"APPLE_"`
	AndroidPackage  string     `env:"ANDROID_PACKAGE" envDefault:"com.filloft.gongbook"`
	Storage         Storage    `envPrefix:"STORAGE_"`
	RevenueCat      RevenueCat `envPrefix:"REVENUECAT_"`
}

type Apple struct {
	BundleID    string `env:"BUNDLE_ID"`
	ServicesID  string `env:"SERVICES_ID"`
	RedirectURL string `env:"REDIRECT_URL"`
	TeamID      string `env:"TEAM_ID"`
	KeyID       string `env:"KEY_ID"`
	PrivateKey  string `env:"PRIVATE_KEY"`
}

type Storage struct {
	Endpoint  string `env:"ENDPOINT"`
	Bucket    string `env:"BUCKET"`
	Region    string `env:"REGION" envDefault:"us-east-1"`
	AccessKey string `env:"ACCESS_KEY"`
	SecretKey string `env:"SECRET_KEY"`
}

type RevenueCat struct {
	SecretKey   string `env:"SECRET_KEY"`
	WebhookAuth string `env:"WEBHOOK_AUTH"`
}

func Load() (Config, error) {
	return env.ParseAs[Config]()
}

func (c Config) DevRoutes() bool {
	return c.DevToken != "" && (c.Environment == Development || c.Environment == Staging)
}
