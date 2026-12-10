package job_test

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/env"
	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/internal/pulumitest"
	"github.com/milagre/zote/pulumi/k8s/job"
)

func TestNew_runningPodHoldsItsNode(t *testing.T) {
	t.Parallel()

	e, err := env.New("zote", "remote", "prod", "us-e1", "example.com", "z")
	if err != nil {
		t.Fatalf("env.New: %v", err)
	}

	rs := pulumitest.Run(t, func(ctx *pulumi.Context) error {
		_, err := job.New(ctx, "my-job", &job.Args{
			Env:       e,
			Namespace: "apps",
			Name:      "my-job",
			Image:     "my-job",
			Tag:       "1.0.0",
		})

		return err
	})

	jobs := pulumitest.OfType(rs, "kubernetes:batch/v1:Job")
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}

	key := "cluster-autoscaler.kubernetes.io/safe-to-evict"
	if got := pulumitest.Lookup(jobs[0].Inputs, "spec", "template", "metadata", "annotations", key); got != "false" {
		t.Errorf("pod %s = %v, want \"false\"", key, got)
	}
}

func TestNew_priorityClass(t *testing.T) {
	t.Parallel()

	scheme := &infra.Cluster{}
	scheme.SetPriority(&infra.Priority{
		Classes:  []string{"scheduled", "urgent"},
		Purposes: map[infra.Purpose]string{infra.PurposeJob: "scheduled"},
	})

	for override, want := range map[string]string{"": "scheduled", "urgent": "urgent"} {
		e, err := env.New("zote", "remote", "prod", "us-e1", "example.com", "z")
		if err != nil {
			t.Fatalf("env.New: %v", err)
		}

		rs := pulumitest.Run(t, func(ctx *pulumi.Context) error {
			_, err := job.New(ctx, "my-job", &job.Args{
				Env:       e,
				Namespace: "apps",
				Name:      "my-job",
				Image:     "my-job",
				Tag:       "1.0.0",
				Cluster:   scheme,
				Priority:  override,
			})

			return err
		})

		if got := pulumitest.Lookup(pulumitest.OfType(rs, "kubernetes:batch/v1:Job")[0].Inputs, "spec", "template", "spec", "priorityClassName"); got != want {
			t.Errorf("override %q: priorityClassName = %v, want %v", override, got, want)
		}
	}
}
