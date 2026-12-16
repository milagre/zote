package body

import (
	"slices"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/env"
	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/pulumitest"
	"github.com/milagre/zote/pulumi/k8s/deployment/internal/scaledobject"
	"github.com/milagre/zote/pulumi/util/profile"
)

// TestSeedReplicas pins the bootstrap rule: a workload that autoscales to zero
// is *created* with one replica so its first pod can declare the queue its own
// trigger reads. Every other combination is created at the profile floor.
func TestSeedReplicas(t *testing.T) {
	autoscale := &scaledobject.Spec{Queue: &scaledobject.QueueTrigger{Queue: "jobs"}}

	tests := []struct {
		name      string
		autoscale *scaledobject.Spec
		min       int
		want      int
	}{
		{"scale to zero is seeded with one", autoscale, 0, 1},
		{"nonzero floor is untouched", autoscale, 2, 2},
		{"no autoscaler stays at zero floor", nil, 0, 0},
		{"no autoscaler stays at fixed count", nil, 3, 3},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			args := Args{
				Autoscale: tc.autoscale,
				Profile:   profile.Profile{Num: &profile.IntRange{Min: tc.min, Max: 5}},
			}
			if got := seedReplicas(args); got != tc.want {
				t.Fatalf("seedReplicas() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRegister_priorityClass(t *testing.T) {
	t.Parallel()

	scheme := &infra.Cluster{}
	scheme.SetPriority(&infra.Priority{
		Classes: []string{"serving", "batch", "urgent"},
		Purposes: map[infra.Purpose]string{
			infra.PurposeServe:  "serving",
			infra.PurposeWorker: "batch",
		},
	})

	tests := []struct {
		name     string
		purpose  infra.Purpose
		override string
		cluster  *infra.Cluster
		want     any
	}{
		{"it runs at its purpose's class", infra.PurposeServe, "", scheme, "serving"},
		{"another purpose runs at another class", infra.PurposeWorker, "", scheme, "batch"},
		{"its own class wins", infra.PurposeWorker, "urgent", scheme, "urgent"},
		{"no scheme runs at the cluster default", infra.PurposeWorker, "", &infra.Cluster{}, nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pod := registerPod(t, func(a *Args) {
				a.Purpose = tc.purpose
				a.Priority = tc.override
				a.Cluster = tc.cluster
			})
			if got := pulumitest.Lookup(pod, "priorityClassName"); got != tc.want {
				t.Errorf("priorityClassName = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRegister_terminationGracePeriod(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		seconds int
		want    any
	}{
		{"it is given its own grace period", 600, float64(600)},
		{"unset leaves the cluster default", 0, nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pod := registerPod(t, func(a *Args) { a.TerminationGracePeriodSeconds = tc.seconds })
			if got := pulumitest.Lookup(pod, "terminationGracePeriodSeconds"); got != tc.want {
				t.Errorf("terminationGracePeriodSeconds = %v (%T), want %v", got, got, tc.want)
			}
		})
	}
}

func TestRegister_podsPreferSeparateNodes(t *testing.T) {
	t.Parallel()

	deployment := registerDeployment(t, func(*Args) {})
	podLabels, _ := pulumitest.Lookup(deployment, "spec", "template", "metadata", "labels").(map[string]any)
	antiAffinity := pulumitest.Lookup(deployment, "spec", "template", "spec", "affinity", "podAntiAffinity")

	if required := pulumitest.Lookup(antiAffinity, "requiredDuringSchedulingIgnoredDuringExecution"); required != nil {
		t.Errorf("required anti-affinity = %v, want a preference only", required)
	}

	terms, _ := pulumitest.Lookup(antiAffinity, "preferredDuringSchedulingIgnoredDuringExecution").([]any)
	for _, term := range terms {
		if pulumitest.Lookup(term, "podAffinityTerm", "topologyKey") == "kubernetes.io/hostname" &&
			selects(pulumitest.Lookup(term, "podAffinityTerm", "labelSelector"), podLabels) {
			return
		}
	}
	t.Errorf("anti-affinity terms = %v, want one keeping pods labelled %v on separate nodes", terms, podLabels)
}

// registerPod registers a Deployment, adjusted by edit, and returns its pod spec.
func registerPod(t *testing.T, edit func(*Args)) map[string]any {
	t.Helper()

	pod, _ := pulumitest.Lookup(registerDeployment(t, edit), "spec", "template", "spec").(map[string]any)

	return pod
}

// registerDeployment registers a Deployment, adjusted by edit, and returns its
// inputs.
func registerDeployment(t *testing.T, edit func(*Args)) map[string]any {
	t.Helper()

	e, err := env.New("zote", "remote", "prod", "us-e1", "example.com", "z")
	if err != nil {
		t.Fatalf("env.New: %v", err)
	}

	args := Args{
		Env:       e,
		Name:      "my-worker",
		Namespace: "apps",
		Type:      "proc",
		Purpose:   infra.PurposeWorker,
		Image:     "my-worker",
		Tag:       "1.0.0",
		Profile:   profile.Profile{Num: &profile.IntRange{Min: 1, Max: 2}},
	}
	edit(&args)

	rs := pulumitest.Run(t, func(ctx *pulumi.Context) error {
		parent := &struct{ pulumi.ResourceState }{}
		if err := ctx.RegisterComponentResource("test:index:Parent", "parent", parent); err != nil {
			return err
		}

		_, err := Register(ctx, "my-worker", args, parent)

		return err
	})

	deployments := pulumitest.OfType(rs, "kubernetes:apps/v1:Deployment")
	if len(deployments) != 1 {
		t.Fatalf("deployments = %d, want 1", len(deployments))
	}

	return deployments[0].Inputs
}

// selects reports whether a label selector matches labels.
func selects(selector any, labels map[string]any) bool {
	matchLabels, _ := pulumitest.Lookup(selector, "matchLabels").(map[string]any)
	exprs, _ := pulumitest.Lookup(selector, "matchExpressions").([]any)
	if len(matchLabels) == 0 && len(exprs) == 0 {
		return false
	}

	for k, v := range matchLabels {
		if labels[k] != v {
			return false
		}
	}
	for _, e := range exprs {
		key, _ := pulumitest.Lookup(e, "key").(string)
		values, _ := pulumitest.Lookup(e, "values").([]any)
		if pulumitest.Lookup(e, "operator") != "In" || !slices.Contains(values, labels[key]) {
			return false
		}
	}

	return true
}
