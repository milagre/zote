// Package metrics_server installs upstream metrics-server (default chart values).
package metrics_server

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/helm"
	"github.com/milagre/zote/pulumi/util/tokens"
)

var spec = helm.ChartSpec{
	TypeToken:      tokens.Token("infra", "MetricsServer"),
	Chart:          "metrics-server",
	Repository:     "https://kubernetes-sigs.github.io/metrics-server",
	DefaultVersion: "3.14.0",
}

type Args struct {
	Namespace string

	Config Config

	// Cluster registers deployed capabilities when non-nil.
	Cluster *infra.Cluster
}

type MetricsServer struct {
	helm.ChartComponent
}

func New(ctx *pulumi.Context, name string, args *Args, opts ...pulumi.ResourceOption) (*MetricsServer, error) {
	if args == nil {
		return nil, fmt.Errorf("metrics_server: args is required")
	}
	if args.Namespace == "" {
		return nil, fmt.Errorf("metrics_server: Namespace is required")
	}
	if err := args.Config.Validate(); err != nil {
		return nil, fmt.Errorf("metrics_server: config: %w", err)
	}

	chartArgs, err := newChartArgs(args)
	if err != nil {
		return nil, fmt.Errorf("metrics_server: %w", err)
	}

	comp := &MetricsServer{}
	if err := helm.RegisterChart(ctx, name, spec, chartArgs, &comp.ChartComponent, opts...); err != nil {
		return nil, fmt.Errorf("metrics_server: %w", err)
	}

	return comp, nil
}

// newChartArgs leaves the chart's own system-cluster-critical class in place
// unless Config.Priority replaces it, rather than taking the infra purpose's:
// CPU and memory autoscaling stop without metrics-server.
func newChartArgs(args *Args) (*helm.ChartArgs, error) {
	chartArgs := &helm.ChartArgs{
		Namespace: args.Namespace,
		Version:   helm.OptionalChartVersion(args.Config.Version),
	}
	if args.Config.Priority == "" {
		return chartArgs, nil
	}

	prio, err := args.Cluster.PodPriority(infra.PurposeInfra, args.Config.Priority)
	if err != nil {
		return nil, fmt.Errorf("priority: %w", err)
	}
	if err := chartArgs.Priority(prio, "priorityClassName"); err != nil {
		return nil, fmt.Errorf("priority: %w", err)
	}

	return chartArgs, nil
}
