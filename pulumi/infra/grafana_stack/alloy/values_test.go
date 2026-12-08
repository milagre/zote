package alloy

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/util/profile"
)

// Scrapes that enable clustering split their targets only between replicas that run in cluster
// mode; without it, each replica scrapes every target.
func TestChartValues_clustering(t *testing.T) {
	t.Parallel()

	values, err := chartValues(pulumi.String(""), Config{})
	if err != nil {
		t.Fatal(err)
	}

	alloyBlock, _ := values["alloy"].(pulumi.Map)
	clustering, _ := alloyBlock["clustering"].(pulumi.Map)
	if clustering["enabled"] != pulumi.Bool(true) {
		t.Errorf("alloy.clustering: %#v", clustering)
	}
}

func TestK8sResources_fromProfile(t *testing.T) {
	t.Parallel()

	prof, err := profile.New(profile.Raw{
		CPU: profile.RawRange{Min: "50m", Max: "100m"},
		Mem: profile.RawRange{Min: "64M", Max: "128M"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := k8sResources(prof)
	if got["requests"]["cpu"] != "50m" || got["requests"]["memory"] != "64Mi" {
		t.Errorf("requests: %#v", got["requests"])
	}
	if got["limits"]["cpu"] != "100m" || got["limits"]["memory"] != "128Mi" {
		t.Errorf("limits: %#v", got["limits"])
	}
}
