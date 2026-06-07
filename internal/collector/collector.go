package collector

import (
	"context"

	"sre_agent/internal/common"
	"sre_agent/internal/config"
)

type Collector interface {
	Name() string
	Version() string
	Init(ctx context.Context, cfg config.CollectorConfig) error
	Collect(ctx context.Context) ([]common.Metric, error)
	Shutdown(ctx context.Context) error
}
