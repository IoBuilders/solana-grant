package config

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/infrastructure/config"
)

// EnvironmentProperties is the server module's own slice of the shared naryo.* YAML tree: just
// the HTTP server settings and OTEL, loaded the same way core and persistence-gorm load theirs.
type EnvironmentProperties struct {
	Server  *ServerProperties  `mapstructure:"server"`
	Logging *LoggingProperties `mapstructure:"logging"`
	Otel    *OtelProperties    `mapstructure:"otel"`
}

type ServerProperties struct {
	Port             int               `mapstructure:"port"`
	HealthProperties *HealthProperties `mapstructure:"health"`
}

type HealthProperties struct {
	SubscriptionThreshold time.Duration `mapstructure:"subscriptionThreshold"`
	// CheckTimeout bounds how long /health/status waits for its checks; zero
	// or negative disables the deadline.
	CheckTimeout time.Duration `mapstructure:"checkTimeout"`
}

type LoggingProperties struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"` // "text|json"
}

type OtelProperties struct {
	Service  *ServiceOtelProperties  `mapstructure:"service"`
	Resource *ResourceOtelProperties `mapstructure:"resource"`
	Global   *GlobalOtelProperties   `mapstructure:"global"`
	Logs     *LogsOtelProperties     `mapstructure:"logs"`
	Traces   *TracesOtelProperties   `mapstructure:"traces"`
	Metrics  *MetricsOtelProperties  `mapstructure:"metrics"`
}

type ServiceOtelProperties struct {
	Name string `mapstructure:"name" otel_env_name:"OTEL_SERVICE_NAME"`
}

type ResourceOtelProperties struct {
	Attributes string `mapstructure:"attributes" otel_env_name:"OTEL_RESOURCE_ATTRIBUTES"`
}

type GlobalOtelProperties struct {
	Endpoint string `mapstructure:"endpoint" otel_env_name:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	Protocol string `mapstructure:"protocol" otel_env_name:"OTEL_EXPORTER_OTLP_PROTOCOL"`
	Headers  string `mapstructure:"headers" otel_env_name:"OTEL_EXPORTER_OTLP_HEADERS"`
	Insecure string `mapstructure:"insecure" otel_env_name:"OTEL_EXPORTER_OTLP_INSECURE"`
}

type LogsOtelProperties struct {
	Exporter string `mapstructure:"exporter" otel_env_name:"OTEL_LOGS_EXPORTER"`
	Endpoint string `mapstructure:"endpoint" otel_env_name:"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"`
	Protocol string `mapstructure:"protocol" otel_env_name:"OTEL_EXPORTER_OTLP_LOGS_PROTOCOL"`
	Headers  string `mapstructure:"headers" otel_env_name:"OTEL_EXPORTER_OTLP_LOGS_HEADERS"`
	Insecure string `mapstructure:"insecure" otel_env_name:"OTEL_EXPORTER_OTLP_LOGS_INSECURE"`
}

type TracesOtelProperties struct {
	Exporter string `mapstructure:"exporter" otel_env_name:"OTEL_TRACES_EXPORTER"`
	Endpoint string `mapstructure:"endpoint" otel_env_name:"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"`
	Protocol string `mapstructure:"protocol" otel_env_name:"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"`
	Headers  string `mapstructure:"headers" otel_env_name:"OTEL_EXPORTER_OTLP_TRACES_HEADERS"`
	Insecure string `mapstructure:"insecure" otel_env_name:"OTEL_EXPORTER_OTLP_TRACES_INSECURE"`
}

type MetricsOtelProperties struct {
	Exporter       string `mapstructure:"exporter" otel_env_name:"OTEL_METRICS_EXPORTER"`
	Endpoint       string `mapstructure:"endpoint" otel_env_name:"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"`
	Protocol       string `mapstructure:"protocol" otel_env_name:"OTEL_EXPORTER_OTLP_METRICS_PROTOCOL"`
	Headers        string `mapstructure:"headers" otel_env_name:"OTEL_EXPORTER_OTLP_METRICS_HEADERS"`
	Insecure       string `mapstructure:"insecure" otel_env_name:"OTEL_EXPORTER_OTLP_METRICS_INSECURE"`
	Interval       uint   `mapstructure:"interval" otel_env_name:"OTEL_METRIC_EXPORT_INTERVAL"`
	PrometheusHost string `mapstructure:"prometheusHost" otel_env_name:"OTEL_EXPORTER_PROMETHEUS_HOST"`
	PrometheusPort string `mapstructure:"prometheusPort" otel_env_name:"OTEL_EXPORTER_PROMETHEUS_PORT"`
}

func LoadConfig(ctx context.Context, applicationYml string, rootProperty string) (*EnvironmentProperties, error) {
	serverProperties, err := config.LoadConfig[EnvironmentProperties](ctx, applicationYml, rootProperty)
	if err != nil {
		return nil, err
	}

	if err := loadOtelEnvVars(serverProperties); err != nil {
		return nil, err
	}

	return serverProperties, nil
}

// Otel sdk works with environment variables, so if a yml is provided, otel environment variables are loaded based on otel_env_name tag
// so otel sdk can config properly
func loadOtelEnvVars(baseConfig *EnvironmentProperties) error {
	sections := []struct {
		cfg  any
		name string
	}{
		{baseConfig.Otel.Service, "service"},
		{baseConfig.Otel.Logs, "logs"},
		{baseConfig.Otel.Resource, "resource"},
		{baseConfig.Otel.Traces, "otel traces"},
		{baseConfig.Otel.Metrics, "metrics"},
		{baseConfig.Otel.Global, "global config"},
	}

	for _, s := range sections {
		if s.cfg != nil {
			if err := loadEnvVars(s.cfg, "otel_env_name"); err != nil {
				return fmt.Errorf("[OTEL] Failed to load otel_env_name variable '%s' %v", s.name, err)
			}
		}
	}
	return nil
}

func loadEnvVars(config any, tagName string) error {
	v := reflect.ValueOf(config)
	if !v.IsValid() {
		return fmt.Errorf("config is nil/invalid")
	}
	skip := v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct

	if skip {
		return nil
	}

	v = v.Elem()
	t := v.Type()

	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)

		if f.PkgPath != "" {
			continue
		}

		key := f.Tag.Get(tagName)
		if key == "" || key == "-" {
			continue
		}

		fv := v.Field(i)

		for fv.Kind() == reflect.Pointer {
			if fv.IsNil() {
				fv = reflect.Value{} // mark invalid
				break
			}
			fv = fv.Elem()
		}
		if !fv.IsValid() {
			continue
		}

		val, err := valueToString(fv)
		if err != nil {
			return fmt.Errorf("field %s: %w", f.Name, err)
		}

		if err := os.Setenv(key, val); err != nil {
			return fmt.Errorf("setenv %q from field %s: %w", key, f.Name, err)
		}
	}

	return nil
}

func valueToString(v reflect.Value) (string, error) {
	//No need to check all reflect types
	//exhaustive:ignore
	switch v.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Bool:
		if v.Bool() {
			return "true", nil
		}
		return "false", nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("unsupported kind %s", v.Kind())
	}
}
