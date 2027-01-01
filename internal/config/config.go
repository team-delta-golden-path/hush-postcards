// Package config works out where the app is running.
//
// The platform gives a service no settings for its queue, table or bucket. It does name
// them after the service, and it names the namespace <service>-<environment>, so the
// app reads its namespace and works the rest out.
package config

import (
	"os"
	"strings"
)

const namespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"

// Config is everything the app needs to know.
type Config struct {
	Service     string
	Environment string
	Region      string
	UseAWS      bool // false means everything is kept in memory
}

// Load reads the environment.
func Load() Config { return load(os.Getenv, namespaceFile) }

func load(env func(string) string, file string) Config {
	c := Config{Service: "hush", Environment: "local", Region: "eu-west-2"}
	if raw, err := os.ReadFile(file); err == nil {
		namespace := strings.TrimSpace(string(raw))
		if at := strings.LastIndex(namespace, "-"); at > 0 {
			c.Service, c.Environment = namespace[:at], namespace[at+1:]
		}
		c.UseAWS = true
	}
	if env("AWS_ENDPOINT_URL") != "" { // a fake AWS, for testing
		c.UseAWS = true
	}
	for name, field := range map[string]*string{"SERVICE_NAME": &c.Service, "ENVIRONMENT": &c.Environment, "AWS_REGION": &c.Region} {
		if value := env(name); value != "" {
			*field = value
		}
	}
	return c
}

// ResourceName is what the platform's Terraform calls this service's queue and table.
func (c Config) ResourceName() string { return c.Service + "-" + c.Environment }

// BucketPrefix is the bucket's name without the AWS account ID on the end.
func (c Config) BucketPrefix() string { return "linkly-" + c.ResourceName() + "-" }
