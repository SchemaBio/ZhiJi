// Package config supplies ZhiJi somatic defaults on top of Octopus pkg/config.
package config

import (
	"os"

	octconfig "github.com/SchemaBio/Octopus/pkg/config"
)

const (
	DefaultProduct      = "somatic"
	DefaultServiceName  = "zhiji"
	DefaultServerPort   = "8082"
	DefaultWebPort      = "3002"
	DefaultCORSOrigins  = "http://localhost:3002"
	DefaultDSN          = "host=localhost user=zhiji password=zhiji dbname=zhiji port=5432 sslmode=disable TimeZone=Asia/Shanghai"
	DefaultTemplateDir  = "/home/ubuntu/schema-somatic"
	DefaultJWTIssuer    = "zhiji"
)

// SomaticDefaults returns the canonical Octopus configuration defaults for ZhiJi.
func SomaticDefaults() octconfig.Defaults {
	return octconfig.Defaults{
		Product:     DefaultProduct,
		DefaultDSN:  DefaultDSN,
		TemplateDir: DefaultTemplateDir,
		JWTIssuer:   DefaultJWTIssuer,
	}
}

// ApplyProcessDefaults sets ZhiJi-specific port and CORS defaults before
// Octopus pkg/config.Load reads environment variables, avoiding collisions with
// YiJian when both products run on the same host.
func ApplyProcessDefaults() {
	if os.Getenv("SERVER_PORT") == "" {
		_ = os.Setenv("SERVER_PORT", DefaultServerPort)
	}
	if os.Getenv("CORS_ALLOWED_ORIGINS") == "" {
		_ = os.Setenv("CORS_ALLOWED_ORIGINS", DefaultCORSOrigins)
	}
}

// Load loads ZhiJi runtime configuration using somatic defaults.
func Load() *octconfig.Config {
	ApplyProcessDefaults()
	return octconfig.Load(SomaticDefaults())
}
