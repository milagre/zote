package helm_test

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/helm"
)

func TestValues_acceptsPulumiStringInput(t *testing.T) {
	t.Parallel()

	_ = helm.Values(map[string]any{
		"k": pulumi.String("v"),
	})
}

func TestValues_acceptsPulumiStringOutputLeaf(t *testing.T) {
	t.Parallel()

	out := pulumi.ToOutput("secret").(pulumi.StringOutput)
	_ = helm.Values(map[string]any{
		"token": out,
	})
}

func TestValues_acceptsNestedPulumiInput(t *testing.T) {
	t.Parallel()

	_ = helm.Values(map[string]any{
		"outer": map[string]any{
			"inner": pulumi.String("v"),
		},
	})
}

func TestValues_acceptsPulumiInputInSlice(t *testing.T) {
	t.Parallel()

	_ = helm.Values(map[string]any{
		"list": []any{pulumi.String("a"), "plain"},
	})
}

func TestValues_acceptsStringMap(t *testing.T) {
	t.Parallel()

	_ = helm.Values(map[string]any{
		"podLabels": map[string]string{
			"service": "objectstorage",
			"name":    "observability",
		},
	})
}

func TestChartArgs_Priority(t *testing.T) {
	t.Parallel()

	ready := &struct{ pulumi.CustomResourceState }{}
	args := &helm.ChartArgs{Values: pulumi.Map{
		"controller": pulumi.Map{"replicas": pulumi.Int(2)},
	}}

	err := args.Priority(infra.PodPriority{Class: "high", Ready: []pulumi.Resource{ready}},
		"controller.priorityClassName", "webhook.pod.priorityClassName", "priorityClassName")
	if err != nil {
		t.Fatalf("Priority: %v", err)
	}

	controller, _ := args.Values["controller"].(pulumi.Map)
	if controller["priorityClassName"] != pulumi.String("high") {
		t.Errorf("controller.priorityClassName = %v, want high", controller["priorityClassName"])
	}
	if controller["replicas"] != pulumi.Int(2) {
		t.Errorf("controller.replicas = %v, want the value already there", controller["replicas"])
	}
	webhook, _ := args.Values["webhook"].(pulumi.Map)
	pod, _ := webhook["pod"].(pulumi.Map)
	if pod["priorityClassName"] != pulumi.String("high") {
		t.Errorf("webhook.pod.priorityClassName = %v, want high", pod["priorityClassName"])
	}
	if args.Values["priorityClassName"] != pulumi.String("high") {
		t.Errorf("priorityClassName = %v, want high", args.Values["priorityClassName"])
	}
	if len(args.DependsOn) != 1 {
		t.Errorf("DependsOn = %v, want the class", args.DependsOn)
	}
}

func TestChartArgs_Priority_clusterDefaultKeepsTheChartsOwn(t *testing.T) {
	t.Parallel()

	args := &helm.ChartArgs{}
	if err := args.Priority(infra.PodPriority{}, "priorityClassName"); err != nil {
		t.Fatalf("Priority: %v", err)
	}
	if _, ok := args.Values["priorityClassName"]; ok {
		t.Errorf("values = %v, want the chart's default left alone", args.Values)
	}
}

func TestChartArgs_Priority_pathThroughAScalar(t *testing.T) {
	t.Parallel()

	args := &helm.ChartArgs{Values: pulumi.Map{"controller": pulumi.String("x")}}
	if err := args.Priority(infra.PodPriority{Class: "high"}, "controller.priorityClassName"); err == nil {
		t.Error("Priority() = nil, want an error")
	}
}
