package priority_test

import (
	"slices"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/infra/priority"
	"github.com/milagre/zote/pulumi/internal/pulumitest"
)

const classType = "kubernetes:scheduling.k8s.io/v1:PriorityClass"

func TestNew_createsEachClass(t *testing.T) {
	t.Parallel()

	no := false
	cfg := priority.Config{
		Classes: []priority.Class{
			{Name: "critical", Value: 300},
			{Name: "standard", Value: 200, Default: true},
			{Name: "batch", Value: 100, Preempts: &no},
		},
	}

	classes := map[string]map[string]any{}
	for _, r := range pulumitest.OfType(install(t, cfg, &infra.Cluster{}), classType) {
		name, _ := pulumitest.Lookup(r.Inputs, "metadata", "name").(string)
		classes[name] = r.Inputs
	}
	if len(classes) != 3 {
		t.Fatalf("classes = %v, want critical, standard and batch", classes)
	}

	if got := pulumitest.Lookup(classes["critical"], "value"); got != 300.0 {
		t.Errorf("critical value = %v, want 300", got)
	}
	if got := pulumitest.Lookup(classes["standard"], "globalDefault"); got != true {
		t.Errorf("standard globalDefault = %v, want true", got)
	}
	if got := pulumitest.Lookup(classes["critical"], "globalDefault"); got == true {
		t.Errorf("critical globalDefault = %v, want it left unset", got)
	}
	if got := pulumitest.Lookup(classes["batch"], "preemptionPolicy"); got != "Never" {
		t.Errorf("batch preemptionPolicy = %v, want Never", got)
	}
	if got := pulumitest.Lookup(classes["critical"], "preemptionPolicy"); got == "Never" {
		t.Errorf("critical preemptionPolicy = %v, want it to preempt", got)
	}
}

func TestNew_recordsTheScheme(t *testing.T) {
	t.Parallel()

	c := &infra.Cluster{}
	install(t, priority.Config{
		Classes:  []priority.Class{{Name: "high", Value: 2}, {Name: "low", Value: 1}},
		Purposes: priority.Purposes{Infra: "high", Worker: "low"},
	}, c)

	if c.Priority == nil {
		t.Fatal("no scheme recorded")
	}
	for _, want := range []string{"high", "low", "system-cluster-critical", "system-node-critical"} {
		if !slices.Contains(c.Priority.Classes, want) {
			t.Errorf("known classes %v lack %q", c.Priority.Classes, want)
		}
	}
	if got, _ := c.PodPriority(infra.PurposeInfra, ""); got.Class != "high" {
		t.Errorf("infra class = %q, want high", got.Class)
	}
	if got, _ := c.PodPriority(infra.PurposePublic, ""); got.Class != "" {
		t.Errorf("http class = %q, want the cluster default", got.Class)
	}
	if len(c.Priority.Ready) == 0 {
		t.Error("no resources for pods to wait on")
	}
}

func TestConfig_Validate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  priority.Config
	}{
		{"no classes", priority.Config{}},
		{"a class without a name", priority.Config{Classes: []priority.Class{{Value: 1}}}},
		{"a name Kubernetes rejects", priority.Config{Classes: []priority.Class{{Name: "Not_Valid", Value: 1}}}},
		{"a reserved name", priority.Config{Classes: []priority.Class{{Name: "system-mine", Value: 1}}}},
		{"two classes with one name", priority.Config{Classes: []priority.Class{{Name: "a", Value: 1}, {Name: "a", Value: 2}}}},
		{"a value above the user range", priority.Config{Classes: []priority.Class{{Name: "a", Value: 1_000_000_001}}}},
		{"two defaults", priority.Config{Classes: []priority.Class{{Name: "a", Value: 1, Default: true}, {Name: "b", Value: 2, Default: true}}}},
		{"a purpose naming an unknown class", priority.Config{
			Classes:  []priority.Class{{Name: "a", Value: 1}},
			Purposes: priority.Purposes{Data: "b"},
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if err := tc.cfg.Validate(); err == nil {
				t.Error("Validate() = nil, want an error")
			}
		})
	}

	valid := priority.Config{
		Classes:  []priority.Class{{Name: "a", Value: 1_000_000_000, Default: true}, {Name: "b", Value: -5}},
		Purposes: priority.Purposes{Infra: "a", Data: "system-cluster-critical", CronJob: "b"},
	}
	if err := valid.Validate(); err != nil {
		t.Errorf("Validate() = %v on a valid scheme", err)
	}
}

func install(t *testing.T, cfg priority.Config, c *infra.Cluster) []pulumitest.Resource {
	t.Helper()

	return pulumitest.Run(t, func(ctx *pulumi.Context) error {
		_, err := priority.New(ctx, "priority", &priority.Args{Config: cfg, Cluster: c})

		return err
	})
}
