// Package cloudflare_tunnel installs strrl.dev cloudflare-tunnel-ingress-controller.
package cloudflare_tunnel

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/helm"
	"github.com/milagre/zote/pulumi/util/tokens"
)

var spec = helm.ChartSpec{
	TypeToken:      tokens.Token("infra", "CloudflareTunnel"),
	Chart:          "cloudflare-tunnel-ingress-controller",
	Repository:     "https://helm.strrl.dev/",
	DefaultVersion: "0.1.0",
}

const IngressClassName = "cloudflare-tunnel" // chart-fixed IngressClass

type Args struct {
	Namespace  string
	AccountID  string
	APIToken   string
	TunnelName string

	Config Config

	// Cluster registers deployed capabilities when non-nil.
	Cluster *infra.Cluster
}

type CloudflareTunnel struct {
	helm.ChartComponent

	IngressClassName pulumi.StringOutput
}

func New(ctx *pulumi.Context, name string, args *Args, opts ...pulumi.ResourceOption) (*CloudflareTunnel, error) {
	if args == nil {
		return nil, fmt.Errorf("cloudflare_tunnel: args is required")
	}
	if args.Namespace == "" {
		return nil, fmt.Errorf("cloudflare_tunnel: Namespace is required")
	}
	if args.AccountID == "" || args.APIToken == "" || args.TunnelName == "" {
		return nil, fmt.Errorf("cloudflare_tunnel: AccountID, APIToken, TunnelName are required")
	}
	if err := args.Config.Validate(); err != nil {
		return nil, fmt.Errorf("cloudflare_tunnel: config: %w", err)
	}

	prio, err := args.Cluster.PodPriority(infra.PurposeInfra, args.Config.Priority)
	if err != nil {
		return nil, fmt.Errorf("cloudflare_tunnel: %w", err)
	}

	chartArgs := &helm.ChartArgs{
		Namespace: args.Namespace,
		Version:   helm.OptionalChartVersion(args.Config.Version),
		Values:    chartValues(args),
	}
	// The controller starts the cloudflared connectors itself, at the class in
	// cloudflared.priorityClassName.
	if err := chartArgs.Priority(prio, "priorityClassName", "cloudflared.priorityClassName"); err != nil {
		return nil, fmt.Errorf("cloudflare_tunnel: %w", err)
	}

	comp := &CloudflareTunnel{}
	if err := helm.RegisterChart(ctx, name, spec, chartArgs, &comp.ChartComponent, opts...); err != nil {
		return nil, fmt.Errorf("cloudflare_tunnel: %w", err)
	}

	comp.IngressClassName = pulumi.String(IngressClassName).ToStringOutput()

	args.Cluster.SetTunnelIngressClass(IngressClassName)

	return comp, nil
}

func chartValues(args *Args) pulumi.Map {
	return pulumi.Map{
		"cloudflare": pulumi.Map{
			"apiToken":   pulumi.String(args.APIToken),
			"accountId":  pulumi.String(args.AccountID),
			"tunnelName": pulumi.String(args.TunnelName),
		},
		// The chart's default connector image (strrl's host-metrics fork) trusts the
		// compromised eMudhra intermediates. The controller passes cloudflared only
		// stock flags, so upstream runs in its place without the fork's host metrics.
		"cloudflared": pulumi.Map{
			"image": pulumi.Map{
				"repository": pulumi.String("cloudflare/cloudflared"),
				"tag":        pulumi.String("2026.10.4"),
			},
		},
	}
}
