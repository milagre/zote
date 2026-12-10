// Package prometheus installs kube-prometheus-stack; Prometheus scrapes all PodMonitors cluster-wide (not release-scoped).
package prometheus

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/helm"
	"github.com/milagre/zote/pulumi/util/tokens"
)

const servicePort = 9090

var spec = helm.ChartSpec{
	TypeToken:      tokens.Token("infra", "Prometheus"),
	Chart:          "kube-prometheus-stack",
	Repository:     "https://prometheus-community.github.io/helm-charts",
	DefaultVersion: "80.14.4",
}

type Args struct {
	Namespace string

	Config Config

	Cluster *infra.Cluster
}

type Service struct {
	Name      pulumi.StringOutput
	Namespace pulumi.StringOutput
	Port      pulumi.IntOutput
}

type Prometheus struct {
	helm.ChartComponent

	Service Service
}

func New(ctx *pulumi.Context, name string, args *Args, opts ...pulumi.ResourceOption) (*Prometheus, error) {
	if args == nil {
		return nil, fmt.Errorf("prometheus: args is required")
	}
	if args.Namespace == "" {
		return nil, fmt.Errorf("prometheus: Namespace is required")
	}
	if err := args.Config.Validate(); err != nil {
		return nil, fmt.Errorf("prometheus: config: %w", err)
	}

	prio, err := args.Cluster.PodPriority(infra.PurposeInfra, args.Config.Priority)
	if err != nil {
		return nil, fmt.Errorf("prometheus: %w", err)
	}

	chartArgs := &helm.ChartArgs{
		Namespace: args.Namespace,
		Version:   helm.OptionalChartVersion(args.Config.Version),
		Values: helm.Values(map[string]any{
			"prometheus": map[string]any{
				"prometheusSpec": map[string]any{
					"podMonitorNamespaceSelector": map[string]any{},
					"podMonitorSelector": map[string]any{
						"matchLabels": map[string]any{},
					},
				},
			},
		}),
	}
	// The stack has no global class: each component and subchart takes its own.
	if err := chartArgs.Priority(prio,
		"prometheusOperator.priorityClassName",
		"prometheusOperator.admissionWebhooks.patch.priorityClassName",
		"prometheusOperator.admissionWebhooks.deployment.priorityClassName",
		"prometheus.prometheusSpec.priorityClassName",
		"alertmanager.alertmanagerSpec.priorityClassName",
		"thanosRuler.thanosRulerSpec.priorityClassName",
		"grafana.priorityClassName",
		"grafana.imageRenderer.priorityClassName",
		"kube-state-metrics.priorityClassName",
		"prometheus-node-exporter.priorityClassName",
		"prometheus-windows-exporter.priorityClassName",
	); err != nil {
		return nil, fmt.Errorf("prometheus: %w", err)
	}

	comp := &Prometheus{}
	if err := helm.RegisterChart(ctx, name, spec, chartArgs, &comp.ChartComponent, opts...); err != nil {
		return nil, fmt.Errorf("prometheus: %w", err)
	}

	comp.Service = Service{
		Name:      pulumi.String(name).ToStringOutput(),
		Namespace: pulumi.String(args.Namespace).ToStringOutput(),
		Port:      pulumi.Int(servicePort).ToIntOutput(),
	}

	return comp, nil
}
