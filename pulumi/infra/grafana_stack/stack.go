// Package grafana_stack installs the full Grafana observability stack:
// dashboard (Grafana), metrics (Mimir), logs (Loki), and agents (Alloy).
//
// The subpackages under infra/grafana_stack/* remain independently installable.
package grafana_stack

import (
	"fmt"
	"net/url"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	grafanapulumi "github.com/pulumiverse/pulumi-grafana/sdk/go/grafana"

	"github.com/milagre/zote/pulumi/env"
	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/infra/grafana_stack/alloy"
	"github.com/milagre/zote/pulumi/infra/grafana_stack/grafana"
	"github.com/milagre/zote/pulumi/infra/grafana_stack/loki"
	"github.com/milagre/zote/pulumi/infra/grafana_stack/mimir"
	"github.com/milagre/zote/pulumi/svc/objectstorage"
	"github.com/milagre/zote/pulumi/util/tokens"
)

// HonorLabelsAnnotation, set to "true" on a pod that also carries
// prometheus.io/scrape, keeps the labels the pod exports instead of attaching
// its own namespace, name, and service labels. It is for exporters whose series
// describe other objects and label them with that object's namespace.
const HonorLabelsAnnotation = "prometheus.io/honor-labels"

var typeToken = tokens.Token("infra", "GrafanaStack")

// Args configures the Grafana stack. It is intentionally high-level:
// subpackages keep their own config and may be used standalone.
type Args struct {
	Env       env.Env
	Namespace string

	Config        Config
	ObjectStorage objectstorage.ObjectStorage

	// PublicDomains are the public DNS suffixes Grafana is served at.
	PublicDomains []string

	// PublicDeps are resources that serving Grafana publicly must wait on (the
	// TLS issuer, the tunnel controller, …).
	PublicDeps []pulumi.Resource

	// Cluster registers deployed capabilities when non-nil.
	Cluster *infra.Cluster
}

type Credentials struct {
	Username pulumi.StringOutput
	Password pulumi.StringOutput
}

type K8s struct {
	ConfigMap pulumi.StringOutput
	Secret    pulumi.StringOutput
}

type Dashboard struct {
	K8s   K8s
	UI    url.URL
	API   url.URL
	Admin Credentials
}

type GrafanaStack struct {
	pulumi.ResourceState

	Dashboard Dashboard

	Grafana *grafana.Grafana
	Loki    *loki.Loki
	Mimir   *mimir.Mimir
	Alloy   *alloy.Alloy
}

// New is the single entry point for deploying the entire Grafana stack.
func New(ctx *pulumi.Context, name string, args *Args, opts ...pulumi.ResourceOption) (*GrafanaStack, error) {
	if args == nil {
		return nil, fmt.Errorf("%s: args is required", typeToken)
	}
	if args.Namespace == "" {
		return nil, fmt.Errorf("%s: Namespace is required", typeToken)
	}
	if err := args.Env.Validate(); err != nil {
		return nil, fmt.Errorf("%s: env: %w", typeToken, err)
	}
	if err := args.Config.Validate(); err != nil {
		return nil, fmt.Errorf("%s: config: %w", typeToken, err)
	}
	resourceName := tokens.Qualify(args.Namespace, name)
	comp := &GrafanaStack{}
	if err := ctx.RegisterComponentResource(typeToken, resourceName, comp, opts...); err != nil {
		return nil, fmt.Errorf("%s: register: %w", typeToken, err)
	}

	prio, err := priorities(args)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", typeToken, err)
	}

	lk, err := loki.New(ctx, "loki", &loki.Args{
		Env:           args.Env,
		Namespace:     args.Namespace,
		Config:        *args.Config.Loki,
		ObjectStorage: args.ObjectStorage,
		Priority:      prio.loki,
	}, pulumi.Parent(comp))
	if err != nil {
		return nil, fmt.Errorf("%s: loki: %w", typeToken, err)
	}

	mm, err := mimir.New(ctx, "mimir", &mimir.Args{
		Env:           args.Env,
		Namespace:     args.Namespace,
		Config:        *args.Config.Mimir,
		ObjectStorage: args.ObjectStorage,
		Priority:      prio.mimir,
	}, pulumi.Parent(comp))
	if err != nil {
		return nil, fmt.Errorf("%s: mimir: %w", typeToken, err)
	}

	al, err := alloy.New(ctx, "alloy", &alloy.Args{
		Namespace: args.Namespace,
		Config:    *args.Config.Alloy,
		River:     defaultAlloyRiver(lk.PushURL, mm.PushURL),
		Priority:  prio.alloy,
	}, pulumi.Parent(comp))
	if err != nil {
		return nil, fmt.Errorf("%s: alloy: %w", typeToken, err)
	}

	g, err := grafana.New(ctx, "grafana", &grafana.Args{
		Env:           args.Env,
		Namespace:     args.Namespace,
		Config:        *args.Config.Dashboard,
		PublicDomains: args.PublicDomains,
		PublicDeps:    args.PublicDeps,
		Cluster:       args.Cluster,
		Datasources:   defaultGrafanaDatasources(lk.Gateway.String(), mm.Prometheus.String()),
		Priority:      prio.grafana,
	}, pulumi.Parent(comp))
	if err != nil {
		return nil, fmt.Errorf("%s: grafana: %w", typeToken, err)
	}

	comp.Grafana = g
	comp.Loki = lk
	comp.Mimir = mm
	comp.Alloy = al

	comp.Dashboard = Dashboard{
		K8s: K8s{
			ConfigMap: g.K8s.ConfigMap,
			Secret:    g.K8s.Secret,
		},
		UI:  g.UI,
		API: g.API,
		Admin: Credentials{
			Username: g.Admin.Username,
			Password: g.Admin.Password,
		},
	}

	if err := ctx.RegisterResourceOutputs(comp, pulumi.Map{}); err != nil {
		return nil, fmt.Errorf("%s: registering outputs: %w", typeToken, err)
	}

	prov, err := newGrafanaProvider(ctx, resourceName, g, comp)
	if err != nil {
		return nil, fmt.Errorf("%s: grafana provider: %w", typeToken, err)
	}

	args.Cluster.SetGrafana(prov)

	// Publish the Prometheus-compatible query endpoint so app-namespace
	// autoscalers (KEDA prometheus triggers) can resolve the metrics store.
	args.Cluster.SetMetricsQueryURL(mm.Prometheus.String())

	return comp, nil
}

// newGrafanaProvider configures the Pulumiverse Grafana provider against [Grafana.API].
// It depends on the Helm release and whatever carries callers to Grafana so that resources
// using this provider (dashboards) are sequenced after the API is routable.
func newGrafanaProvider(ctx *pulumi.Context, name string, g *grafana.Grafana, parent pulumi.Resource) (*grafanapulumi.Provider, error) {
	auth := pulumi.All(g.Admin.Username, g.Admin.Password).ApplyT(func(vals []any) (string, error) {
		return fmt.Sprintf("%s:%s", vals[0].(string), vals[1].(string)), nil
	}).(pulumi.StringOutput)

	deps := []pulumi.Resource{g.Helm.Release}
	if g.Public != nil {
		deps = append(deps, g.Public)
	}

	return grafanapulumi.NewProvider(ctx, name+"-provider", &grafanapulumi.ProviderArgs{
		Url:  pulumi.String(g.API.String()),
		Auth: auth,
	}, pulumi.Parent(parent), pulumi.DependsOn(deps))
}

// Stable datasource UIDs so provisioned dashboards can bind to these datasources
// by uid (Grafana resolves panel datasource references by uid, not name). Dashboard
// packages hardcode the same uids in their embedded JSON.
const (
	lokiDatasourceUID  = "loki"
	mimirDatasourceUID = "mimir"
)

// scrapeInterval is how often Alloy reads a pod, and what the Mimir datasource
// declares as its timeInterval.
const scrapeInterval = "15s"

func defaultGrafanaDatasources(lokiBaseURL string, mimirPrometheusURL string) map[string]any {
	return map[string]any{
		"datasources.yaml": map[string]any{
			"apiVersion": 1,
			"datasources": []any{
				map[string]any{
					"name":   "Loki",
					"uid":    lokiDatasourceUID,
					"type":   "loki",
					"access": "proxy",
					"url":    lokiBaseURL,
				},
				map[string]any{
					"name":      "Mimir",
					"uid":       mimirDatasourceUID,
					"type":      "prometheus",
					"access":    "proxy",
					"url":       mimirPrometheusURL,
					"isDefault": true,
					"jsonData": map[string]any{
						"timeInterval": scrapeInterval,
					},
				},
			},
		},
	}
}

// defaultAlloyRiver builds Alloy River config from [loki.Loki.PushURL] and [mimir.Mimir.PushURL].
func defaultAlloyRiver(lokiPush, mimirPush pulumi.StringOutput) pulumi.StringOutput {
	return pulumi.All(lokiPush, mimirPush).ApplyT(func(vals []interface{}) string {
		lk := vals[0].(string)
		mm := vals[1].(string)

		return fmt.Sprintf(defaultAlloyRiverTemplate, mm, scrapeInterval, lk)
	}).(pulumi.StringOutput)
}

// defaultAlloyRiverTemplate runs on every Alloy replica, and each replica discovers every target in
// the cluster. Every metrics scrape enables clustering, so the replicas split its targets and each
// series is written once; pod logs are read from each replica's own node instead.
const defaultAlloyRiverTemplate = `logging {
  level  = "info"
  format = "logfmt"
}

prometheus.remote_write "default" {
  endpoint {
    url = "%[1]s"
  }
}

// Prometheus Operator CRDs: PodMonitors + ServiceMonitors.
prometheus.operator.podmonitors "default" {
  forward_to = [prometheus.remote_write.default.receiver]

  clustering {
    enabled = true
  }
}

prometheus.operator.servicemonitors "default" {
  forward_to = [prometheus.remote_write.default.receiver]

  clustering {
    enabled = true
  }
}

// Annotation-based scraping (covers ReplicaSets via pod template annotations):
// - prometheus.io/scrape: "true"
// - prometheus.io/path (optional)
// - prometheus.io/port (optional)
// - prometheus.io/honor-labels: "true" (optional; see HonorLabelsAnnotation)
discovery.kubernetes "pods" {
  role = "pod"
}

discovery.relabel "pods_scrape_targets" {
  targets = discovery.kubernetes.pods.targets

  rule {
    source_labels = ["__meta_kubernetes_pod_annotation_prometheus_io_scrape"]
    action        = "keep"
    regex         = "true"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_annotation_prometheus_io_path"]
    action        = "replace"
    target_label  = "__metrics_path__"
    regex         = "(.+)"
  }

  rule {
    source_labels = ["__address__", "__meta_kubernetes_pod_annotation_prometheus_io_port"]
    action        = "replace"
    target_label  = "__address__"
    regex         = "([^:]+)(?::\\d+)?;(\\d+)"
    replacement   = "$1:$2"
  }
}

discovery.relabel "pods_scrape" {
  targets = discovery.relabel.pods_scrape_targets.output

  rule {
    source_labels = ["__meta_kubernetes_pod_annotation_prometheus_io_honor_labels"]
    action        = "drop"
    regex         = "true"
  }

  rule {
    source_labels = ["__meta_kubernetes_namespace"]
    action        = "replace"
    target_label  = "namespace"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_label_name"]
    action        = "replace"
    target_label  = "name"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_label_service"]
    action        = "replace"
    target_label  = "service"
  }
}

// Pods that honor their own labels get no workload labels attached: the series
// they export describe other objects, and already say which.
discovery.relabel "pods_scrape_honor_labels" {
  targets = discovery.relabel.pods_scrape_targets.output

  rule {
    source_labels = ["__meta_kubernetes_pod_annotation_prometheus_io_honor_labels"]
    action        = "keep"
    regex         = "true"
  }
}

// Zote service-specific metric rewrites (pod label service=..., any name/namespace).
// Add rules here for __name__ prefixes and other per-service relabels.
prometheus.relabel "zote_metrics" {
  forward_to = [prometheus.remote_write.default.receiver]

  rule {
    source_labels = ["service", "__name__"]
    separator     = ";"
    regex         = "influxdb;(.+)"
    target_label  = "__name__"
    replacement   = "influxdb_$1"
  }
}

// The interval is set rather than left to Alloy's 60s default: at 60s the
// narrowest bucket a counting panel can draw is two minutes. See scrapeInterval.
prometheus.scrape "pods_annotations" {
  targets         = discovery.relabel.pods_scrape.output
  forward_to      = [prometheus.relabel.zote_metrics.receiver]
  scrape_interval = "%[2]s"

  clustering {
    enabled = true
  }
}

prometheus.scrape "pods_annotations_honor_labels" {
  targets         = discovery.relabel.pods_scrape_honor_labels.output
  forward_to      = [prometheus.remote_write.default.receiver]
  honor_labels    = true
  scrape_interval = "%[2]s"

  clustering {
    enabled = true
  }
}

// Pod logs (per-node): Grafana Alloy Helm sets HOSTNAME to the node name for field selectors.
discovery.kubernetes "pod_logs" {
  role = "pod"

  selectors {
    role  = "pod"
    field = "spec.nodeName=" + coalesce(sys.env("HOSTNAME"), constants.hostname)
  }
}

discovery.relabel "pod_logs" {
  targets = discovery.kubernetes.pod_logs.targets

  rule {
    source_labels = ["__meta_kubernetes_namespace"]
    action        = "replace"
    target_label  = "namespace"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_name"]
    action        = "replace"
    target_label  = "pod"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_container_name"]
    action        = "replace"
    target_label  = "container"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_node_name"]
    action        = "replace"
    target_label  = "node"
  }

  rule {
    source_labels = ["__meta_kubernetes_pod_label_app_kubernetes_io_name"]
    action        = "replace"
    target_label  = "app"
  }

  rule {
    source_labels = ["__meta_kubernetes_namespace", "__meta_kubernetes_pod_name", "__meta_kubernetes_pod_container_name"]
    separator     = "/"
    regex         = "(.+)"
    replacement   = "$1"
    target_label  = "job"
    action        = "replace"
  }
}

loki.source.kubernetes "pod_logs" {
  targets    = discovery.relabel.pod_logs.output
  forward_to = [loki.write.default.receiver]
}

loki.write "default" {
  endpoint {
    url = "%[3]s"
  }
}
`

type stackPriorities struct {
	loki, mimir, alloy, grafana infra.PodPriority
}

// priorities resolves each component's class: its own when set, otherwise the
// services purpose's.
func priorities(args *Args) (stackPriorities, error) {
	var out stackPriorities
	for _, c := range []struct {
		name     string
		override string
		into     *infra.PodPriority
	}{
		{"loki", args.Config.Loki.Priority, &out.loki},
		{"mimir", args.Config.Mimir.Priority, &out.mimir},
		{"alloy", args.Config.Alloy.Priority, &out.alloy},
		{"dashboard", args.Config.Dashboard.Priority, &out.grafana},
	} {
		prio, err := args.Cluster.PodPriority(infra.PurposeInfra, c.override)
		if err != nil {
			return stackPriorities{}, fmt.Errorf("%s: %w", c.name, err)
		}
		*c.into = prio
	}

	return out, nil
}
