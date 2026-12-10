// Package container provisions in-cluster Silo, deployed with the MinIO Helm chart, and returns S3-compatible access details.
package container

import (
	"fmt"

	corev1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/core/v1"
	helmv3 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/helm/v3"
	metav1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/meta/v1"
	networkingv1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/networking/v1"
	"github.com/pulumi/pulumi-random/sdk/v4/go/random"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/env"
	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/helm"
	"github.com/milagre/zote/pulumi/svc/objectstorage/internal/types"
	"github.com/milagre/zote/pulumi/util/annotations"
	"github.com/milagre/zote/pulumi/util/profile"
	"github.com/milagre/zote/pulumi/util/stringdata"
)

type Args struct {
	Env       env.Env
	Namespace string
	Name      string

	Config *Config

	// PublicDomains publishes the S3 API at <name>.objectstorage.<namespace>.<domain> for each,
	// through the cluster's tunnel ingress class. It is published only in a local environment
	// whose cluster has a tunnel; otherwise nothing is.
	PublicDomains []string
	Cluster       *infra.Cluster
}

// apiPort is the port Silo serves the S3 API on.
const apiPort = 9000

const (
	defaultSize              = "20Gi"
	defaultMinIOChartVersion = "5.4.0"

	// The chart's default quay.io/minio images are not publicly pullable. Silo is a
	// maintained MinIO fork whose image also ships mc, and whose entrypoint accepts
	// the chart's `minio server` invocation.
	imageRepository = "pgsty/silo"
	imageTag        = "RELEASE.2026-11-12T00-00-00Z"
)

func Setup(ctx *pulumi.Context, parent pulumi.Resource, a *Args) (*types.Result, error) {
	if a == nil {
		return nil, fmt.Errorf("args is required")
	}
	if err := a.Env.Validate(); err != nil {
		return nil, fmt.Errorf("env: %w", err)
	}
	if a.Namespace == "" {
		return nil, fmt.Errorf("Namespace is required")
	}
	if a.Name == "" {
		return nil, fmt.Errorf("Name is required")
	}
	if a.Config == nil {
		return nil, fmt.Errorf("Config is required")
	}
	if err := a.Config.Validate(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}

	cfg := a.Config

	prio, err := a.Cluster.PodPriority(infra.PurposeData, cfg.Priority)
	if err != nil {
		return nil, fmt.Errorf("priority: %w", err)
	}

	var prof *profile.Profile
	if cfg.Profile != nil {
		p, err := profile.New(*cfg.Profile)
		if err != nil {
			return nil, fmt.Errorf("profile: %w", err)
		}

		prof = &p
	}

	release := fmt.Sprintf("objectstorage-%s", a.Name)
	authSecretName := release + "-auth"
	host := fmt.Sprintf("%s.%s.svc.cluster.local", release, a.Namespace)
	port := fmt.Sprintf("%d", apiPort)

	pw, err := random.NewRandomPassword(ctx, a.Name+"-minio-password", &random.RandomPasswordArgs{
		Length:          pulumi.Int(48),
		Numeric:         pulumi.Bool(true),
		Upper:           pulumi.Bool(true),
		Lower:           pulumi.Bool(true),
		Special:         pulumi.Bool(false),
		MinNumeric:      pulumi.Int(8),
		MinLower:        pulumi.Int(8),
		MinUpper:        pulumi.Int(8),
		OverrideSpecial: pulumi.String("$%&*()-_=+[]{}<>:?"),
		Keepers:         a.Env.RandomKeepers(nil),
	}, pulumi.Parent(parent), pulumi.IgnoreChanges([]string{"*"}))
	if err != nil {
		return nil, fmt.Errorf("minio password: %w", err)
	}

	rootUser := cfg.User
	if rootUser == "" {
		rootUser = "minio"
	}

	sec, err := corev1.NewSecret(ctx, authSecretName, &corev1.SecretArgs{
		Metadata: &metav1.ObjectMetaArgs{
			Name:      pulumi.String(authSecretName),
			Namespace: pulumi.String(a.Namespace),
		},
		Type: pulumi.String("Opaque"),
		Data: stringdata.SecretData(map[string]pulumi.StringOutput{
			"rootUser":     pulumi.String(rootUser).ToStringOutput(),
			"rootPassword": pw.Result,
		}),
	}, pulumi.Parent(parent))
	if err != nil {
		return nil, fmt.Errorf("minio auth secret: %w", err)
	}

	size := defaultSize
	if cfg.Size != nil {
		size = *cfg.Size
	}

	finalBuckets := make(map[string]string, len(cfg.Buckets))
	buckets := make([]any, 0, len(cfg.Buckets))
	for _, b := range cfg.Buckets {
		finalBuckets[b.Name] = b.Name
		buckets = append(buckets, map[string]any{
			"name":       b.Name,
			"policy":     "none",
			"purge":      false,
			"versioning": false,
		})
	}

	// Chart defaults are mode=distributed and replicas=16; in-cluster object storage
	// for this stack is a single Silo server (standalone, one StatefulSet replica).
	// fullnameOverride makes Service/StatefulSet names match the Helm release name
	// (no default "{release}-minio" suffix).
	vals := map[string]any{
		"fullnameOverride": release,
		"mode":             "standalone",
		"replicas":         1,
		"existingSecret":   authSecretName,
		"image": map[string]any{
			"repository": imageRepository,
			"tag":        imageTag,
		},
		"mcImage": map[string]any{
			"repository": imageRepository,
			"tag":        imageTag,
		},
		"podLabels": map[string]string{
			"service": "objectstorage",
			"name":    a.Name,
		},
		"persistence": map[string]any{
			"enabled": true,
			"size":    size,
		},
		"buckets": buckets,
	}
	if prof != nil {
		p := prof
		vals["resources"] = map[string]any{
			"requests": map[string]any{
				"cpu":    p.MinCoresMilli(),
				"memory": p.MinMemMiB(),
			},
			"limits": map[string]any{
				"cpu":    p.MaxCoresMilli(),
				"memory": p.MaxMemMiB(),
			},
		}
	}
	// The chart's post-install bucket Job takes no class; it runs at the
	// cluster default.
	if prio.Class != "" {
		vals["priorityClassName"] = prio.Class
	}

	values := helm.Values(vals)

	ver := defaultMinIOChartVersion
	if v := helm.OptionalChartVersion(cfg.Version); v != nil {
		ver = *v
	}

	chartPath, err := helm.LocalChart(ctx, "https://charts.min.io/", "minio", ver)
	if err != nil {
		return nil, fmt.Errorf("minio helm release: %w", err)
	}

	rel, err := helmv3.NewRelease(ctx, release, &helmv3.ReleaseArgs{
		Chart:     chartPath,
		Name:      pulumi.String(release).ToStringPtrOutput(),
		Namespace: pulumi.String(a.Namespace).ToStringPtrOutput(),
		Version:   pulumi.String(ver).ToStringPtrOutput(),
		Values:    values,
		SkipAwait: pulumi.Bool(true),
	}, pulumi.Parent(parent), pulumi.DependsOn(append([]pulumi.Resource{sec}, prio.Ready...)))
	if err != nil {
		return nil, fmt.Errorf("minio helm release: %w", err)
	}

	deps := []pulumi.Resource{sec, rel}
	publicURL := pulumi.String("").ToStringOutput()

	hosts := publicHosts(a.Name, a.Namespace, a.PublicDomains)
	if className := tunnelIngressClassName(a.Cluster); a.Env.IsLocal() && className != nil && len(hosts) > 0 {
		ing, err := registerTunnelIngress(ctx, parent, release, a.Namespace, *className, hosts, rel)
		if err != nil {
			return nil, err
		}

		deps = append(deps, ing)
		publicURL = pulumi.String("https://" + hosts[0]).ToStringOutput()
	}

	return &types.Result{
		S3: types.Endpoint{
			URL:  pulumi.String(fmt.Sprintf("http://%s:%s", host, port)).ToStringOutput(),
			Host: pulumi.String(host).ToStringOutput(),
			Port: pulumi.String(port).ToStringOutput(),
		},
		PublicURL: publicURL,
		Creds: types.Credentials{
			AccessKey: pulumi.String(rootUser).ToStringOutput(),
			SecretKey: pw.Result,
		},
		Insecure: pulumi.Bool(true).ToBoolOutput(),
		Buckets:  finalBuckets,
		Deps:     deps,
	}, nil
}

// registerTunnelIngress serves the S3 API at hosts through the tunnel, which terminates TLS.
func registerTunnelIngress(
	ctx *pulumi.Context,
	parent pulumi.Resource,
	release string,
	namespace string,
	className string,
	hosts []string,
	rel pulumi.Resource,
) (*networkingv1.Ingress, error) {
	rules := make(networkingv1.IngressRuleArray, 0, len(hosts))
	for _, h := range hosts {
		rules = append(rules, &networkingv1.IngressRuleArgs{
			Host: pulumi.String(h),
			Http: &networkingv1.HTTPIngressRuleValueArgs{
				Paths: networkingv1.HTTPIngressPathArray{
					&networkingv1.HTTPIngressPathArgs{
						Path:     pulumi.String("/"),
						PathType: pulumi.String("Prefix"),
						Backend: &networkingv1.IngressBackendArgs{
							Service: &networkingv1.IngressServiceBackendArgs{
								Name: pulumi.String(release),
								Port: &networkingv1.ServiceBackendPortArgs{
									Number: pulumi.Int(apiPort),
								},
							},
						},
					},
				},
			},
		})
	}

	name := release + "-tunnel"

	ing, err := networkingv1.NewIngress(ctx, namespace+"-"+name, &networkingv1.IngressArgs{
		Metadata: &metav1.ObjectMetaArgs{
			Name:      pulumi.String(name),
			Namespace: pulumi.String(namespace),
			Annotations: pulumi.StringMap{
				annotations.WaitForKey:        pulumi.String(annotations.WaitForValueImmediate),
				"kubernetes.io/ingress.class": pulumi.String(className),
			},
		},
		Spec: &networkingv1.IngressSpecArgs{
			IngressClassName: pulumi.String(className),
			Rules:            rules,
		},
	}, pulumi.Parent(parent), pulumi.DependsOn([]pulumi.Resource{rel}))
	if err != nil {
		return nil, fmt.Errorf("tunnel ingress: %w", err)
	}

	return ing, nil
}

// publicHosts are the hostnames the S3 API is published at, one per domain.
func publicHosts(name, namespace string, domains []string) []string {
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		out = append(out, fmt.Sprintf("%s.objectstorage.%s.%s", name, namespace, d))
	}

	return out
}

func tunnelIngressClassName(cluster *infra.Cluster) *string {
	if cluster == nil {
		return nil
	}

	return cluster.TunnelIngressClassName
}
