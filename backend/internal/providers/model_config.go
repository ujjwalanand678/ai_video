package providers

import (
	"encoding/json"
	"fmt"
	"os"
)

type modelConfig struct {
	RoutingRules map[string]map[string]modelRoute `json:"routing_rules"`
}

type modelRoute struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Endpoint string `json:"endpoint"`
}

// LoadRoute reads the single worker routing configuration. The demo currently
// uses free_tier for all jobs, until subscriptions are included in queue data.
func LoadRoute(path, tier, jobType string) (modelRoute, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return modelRoute{}, fmt.Errorf("read model config: %w", err)
	}
	var cfg modelConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return modelRoute{}, fmt.Errorf("parse model config: %w", err)
	}
	route, ok := cfg.RoutingRules[tier][jobType]
	if !ok {
		return modelRoute{}, fmt.Errorf("no %s route for %s", tier, jobType)
	}
	if route.Provider != "self-hosted" || route.Endpoint == "" {
		return modelRoute{}, fmt.Errorf("route %s/%s is not a self-hosted inference route", tier, jobType)
	}
	return route, nil
}
