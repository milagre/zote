package backup_test

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/internal/pulumitest"
	"github.com/milagre/zote/pulumi/svc/internal/backup"
	"github.com/milagre/zote/pulumi/svc/objectstorage"
	"github.com/milagre/zote/pulumi/util/nodepool"
	"github.com/milagre/zote/pulumi/util/profile"
)

func validSpec() backup.Spec {
	return backup.Spec{
		Storage:  objectstorage.ObjectStorage{Buckets: map[string]string{"dumps": "app-dev-apps-backups-dumps"}},
		Bucket:   "dumps",
		Schedule: "0 7 * * *",
		Profile: profile.Profile{
			CPUCores: profile.FloatRange{Min: 0.1, Max: 0.5},
			MemMB:    profile.IntRange{Min: 128, Max: 512},
		},
	}
}

func TestSpec_Validate_ok(t *testing.T) {
	t.Parallel()

	s := validSpec()
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestSpec_Validate_errors(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*backup.Spec){
		"no schedule":       func(s *backup.Spec) { s.Schedule = "" },
		"no bucket":         func(s *backup.Spec) { s.Bucket = "" },
		"unprovisioned":     func(s *backup.Spec) { s.Bucket = "other" },
		"no memory request": func(s *backup.Spec) { s.Profile.MemMB = profile.IntRange{} },
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := validSpec()
			mutate(&s)
			if err := s.Validate(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestNew_runMayUseEphemeralNodesAndHoldsItsNode(t *testing.T) {
	t.Parallel()

	rs := pulumitest.Run(t, func(ctx *pulumi.Context) error {
		parent := &struct{ pulumi.ResourceState }{}
		if err := ctx.RegisterComponentResource("test:index:Parent", "parent", parent); err != nil {
			return err
		}

		spec := validSpec()
		spec.Storage.S3.URL = pulumi.String("http://storage.apps:9000").ToStringOutput()
		spec.Storage.Creds = objectstorage.Credentials{
			AccessKey: pulumi.String("access").ToStringOutput(),
			SecretKey: pulumi.String("secret").ToStringOutput(),
		}

		return backup.New(ctx, "my-db", parent, backup.Args{
			Namespace: "apps",
			Name:      "my-db",
			Spec:      spec,
			Dumper:    backup.Dumper{Image: "my-db", Shell: "/bin/sh", Script: "true", Ext: ".gz"},
		})
	})

	cronJobs := pulumitest.OfType(rs, "kubernetes:batch/v1:CronJob")
	if len(cronJobs) != 1 {
		t.Fatalf("cronjobs = %d, want 1", len(cronJobs))
	}
	pod := pulumitest.Lookup(cronJobs[0].Inputs, "spec", "jobTemplate", "spec", "template")

	key := "cluster-autoscaler.kubernetes.io/safe-to-evict"
	if got := pulumitest.Lookup(pod, "metadata", "annotations", key); got != "false" {
		t.Errorf("pod %s = %v, want \"false\"", key, got)
	}

	tolerations, _ := pulumitest.Lookup(pod, "spec", "tolerations").([]any)
	for _, tol := range tolerations {
		if pulumitest.Tolerates(tol, nodepool.EphemeralTaintKey, nodepool.EphemeralTaintValue, nodepool.EphemeralTaintEffect) {
			return
		}
	}
	t.Errorf("tolerations = %v, want one for the ephemeral taint", tolerations)
}
