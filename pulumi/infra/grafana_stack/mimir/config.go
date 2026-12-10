package mimir

import (
	"fmt"
)

// Config is the YAML-decoded mimir configuration.
type Config struct {
	Version    string `yaml:"version"`
	Monolithic bool   `yaml:"monolithic"`
	Bucket     string `yaml:"bucket"`

	// Storage sizes the monolithic ingester's TSDB volume. Empty uses the
	// baked-in default; ignored when Monolithic is false.
	Storage string `yaml:"storage"`

	Priority string `yaml:"priority,omitempty"`
}

func (c *Config) Validate() error {
	if c == nil {
		return fmt.Errorf("config is nil")
	}
	if c.Bucket == "" {
		return fmt.Errorf("bucket is required")
	}
	return nil
}
