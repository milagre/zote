package nginx_gateway

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/env"
	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/util/profile"
)

func chartValues(t *testing.T, typ string, num *profile.IntRange) pulumi.Map {
	t.Helper()

	return chartValuesAt(t, typ, num, infra.PodPriority{})
}

func chartValuesAt(t *testing.T, typ string, num *profile.IntRange, prio infra.PodPriority) pulumi.Map {
	t.Helper()

	e, err := env.New("zote", typ, "prod", "us-e1", "example.com", "z")
	if err != nil {
		t.Fatalf("env.New: %v", err)
	}

	p, err := profile.New(profile.Raw{
		CPU: profile.RawRange{Min: "100m", Max: "200m"},
		Mem: profile.RawRange{Min: "64M", Max: "128M"},
		Num: num,
	})
	if err != nil {
		t.Fatalf("profile.New: %v", err)
	}

	return values(&Args{Env: e}, p, "public", prio)
}

func lookup(t *testing.T, m pulumi.Map, keys ...string) pulumi.Input {
	t.Helper()

	var v pulumi.Input = m
	for _, k := range keys {
		mm, ok := v.(pulumi.Map)
		if !ok {
			t.Fatalf("%v: not a pulumi.Map at %q", keys, k)
		}
		v = mm[k]
	}

	return v
}

func TestValues_serviceType(t *testing.T) {
	t.Parallel()

	for typ, want := range map[string]string{"remote": "LoadBalancer", "local": "NodePort"} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()

			if got := lookup(t, chartValues(t, typ, nil), "nginx", "service", "type"); got != pulumi.String(want) {
				t.Errorf("service type = %v, want %s", got, want)
			}
		})
	}
}

func TestValues_telemetryOff(t *testing.T) {
	t.Parallel()

	if got := lookup(t, chartValues(t, "remote", nil), "nginxGateway", "productTelemetry", "enable"); got != pulumi.Bool(false) {
		t.Errorf("productTelemetry.enable = %v, want false", got)
	}
}

func TestValues_replicasFollowProfile(t *testing.T) {
	t.Parallel()

	v := chartValues(t, "remote", &profile.IntRange{Min: 2, Max: 5})
	if got := lookup(t, v, "nginx", "autoscaling", "minReplicas"); got != pulumi.Int(2) {
		t.Errorf("minReplicas = %v, want 2", got)
	}
	if got := lookup(t, v, "nginx", "autoscaling", "maxReplicas"); got != pulumi.Int(5) {
		t.Errorf("maxReplicas = %v, want 5", got)
	}
}

func TestValues_dataPlaneIsScraped(t *testing.T) {
	t.Parallel()

	patches, ok := lookup(t, chartValues(t, "remote", nil), "nginx", "patches").(pulumi.Array)
	if !ok || len(patches) != 1 {
		t.Fatalf("nginx.patches = %v, want one patch", patches)
	}

	patch, _ := patches[0].(pulumi.Map)
	if patch["type"] != pulumi.String("StrategicMerge") {
		t.Errorf("patch type = %v, want StrategicMerge", patch["type"])
	}

	ann, _ := lookup(t, patch, "value", "spec", "template", "metadata", "annotations").(pulumi.StringMap)
	if ann["prometheus.io/scrape"] != pulumi.String("true") || ann["prometheus.io/port"] != pulumi.String("9113") {
		t.Errorf("pod annotations = %v, want scraping on the agent's metrics port", ann)
	}
}

func TestValues_controlAndDataPlaneRunAtTheClass(t *testing.T) {
	t.Parallel()

	v := chartValuesAt(t, "remote", nil, infra.PodPriority{Class: "edge"})

	if got := lookup(t, v, "nginxGateway", "priorityClassName"); got != pulumi.String("edge") {
		t.Errorf("control plane class = %v, want edge", got)
	}

	// The data plane's pods come from the Deployment the control plane
	// generates, which takes them only through a patch.
	patches, _ := lookup(t, v, "nginx", "patches").(pulumi.Array)
	found := false
	for _, patch := range patches {
		pm, _ := patch.(pulumi.Map)
		if lookup(t, pm, "value", "spec", "template", "spec", "priorityClassName") == pulumi.String("edge") {
			found = true
		}
	}
	if !found {
		t.Errorf("patches = %v, want one setting the data plane's class", patches)
	}
}

func TestValues_noClassLeavesTheChartsDefault(t *testing.T) {
	t.Parallel()

	v := chartValues(t, "remote", nil)
	if _, ok := lookup(t, v, "nginxGateway").(pulumi.Map)["priorityClassName"]; ok {
		t.Error("control plane class set without a scheme")
	}
}
