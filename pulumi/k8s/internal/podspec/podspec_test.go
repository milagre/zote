package podspec

import (
	"testing"

	corev1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/core/v1"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/env"
	"github.com/milagre/zote/pulumi/internal/pulumitest"
	"github.com/milagre/zote/pulumi/util/nodepool"
	"github.com/milagre/zote/pulumi/util/profile"
)

func TestBuild_mayRunOnEphemeralNodes(t *testing.T) {
	t.Parallel()

	e, err := env.New("zote", "remote", "prod", "us-e1", "example.com", "z")
	if err != nil {
		t.Fatalf("env.New: %v", err)
	}

	spec, err := Build(Args{
		Env:             e,
		Name:            "my-worker",
		Namespace:       "apps",
		Image:           "my-worker",
		Tag:             "1.0.0",
		ImagePullPolicy: "IfNotPresent",
		Profile:         profile.Profile{Num: &profile.IntRange{Min: 1, Max: 1}},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	rs := pulumitest.Run(t, func(ctx *pulumi.Context) error {
		_, err := corev1.NewPod(ctx, "my-worker", &corev1.PodArgs{Spec: spec})

		return err
	})

	tolerations, _ := pulumitest.Lookup(rs[0].Inputs, "spec", "tolerations").([]any)
	for _, tol := range tolerations {
		if pulumitest.Tolerates(tol, nodepool.EphemeralTaintKey, nodepool.EphemeralTaintValue, nodepool.EphemeralTaintEffect) {
			return
		}
	}
	t.Errorf("tolerations = %v, want one for the ephemeral taint", tolerations)
}
