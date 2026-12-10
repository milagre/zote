package metrics_server

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
)

func TestNewChartArgs_keepsTheChartsClass(t *testing.T) {
	t.Parallel()

	cluster := &infra.Cluster{}
	cluster.SetPriority(&infra.Priority{
		Classes:  []string{"high", "higher"},
		Purposes: map[infra.Purpose]string{infra.PurposeInfra: "high"},
	})

	tests := []struct {
		name     string
		override string
		want     any
	}{
		{"its purpose's class does not replace the chart's", "", nil},
		{"its own class does", "higher", pulumi.String("higher")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			args, err := newChartArgs(&Args{Namespace: "infra", Config: Config{Priority: tc.override}, Cluster: cluster})
			if err != nil {
				t.Fatalf("newChartArgs: %v", err)
			}
			if got := args.Values["priorityClassName"]; got != tc.want {
				t.Errorf("priorityClassName = %v, want %v", got, tc.want)
			}
		})
	}
}
