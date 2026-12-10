package infra

import "testing"

func TestCluster_PodPriority(t *testing.T) {
	t.Parallel()

	installed := &Cluster{}
	installed.SetPriority(&Priority{
		Classes:  []string{"high", "low"},
		Purposes: map[Purpose]string{PurposeWorker: "low"},
	})

	tests := []struct {
		name     string
		cluster  *Cluster
		purpose  Purpose
		override string
		want     string
		wantErr  bool
	}{
		{"a purpose runs at its class", installed, PurposeWorker, "", "low", false},
		{"an override wins over the purpose", installed, PurposeWorker, "high", "high", false},
		{"a purpose without a class runs at the cluster default", installed, PurposePublic, "", "", false},
		{"an unknown override is an error", installed, PurposeWorker, "missing", "", true},
		{"no scheme runs at the cluster default", &Cluster{}, PurposeWorker, "", "", false},
		{"no cluster runs at the cluster default", nil, PurposeWorker, "", "", false},
		{"an override without a scheme is an error", &Cluster{}, PurposeWorker, "high", "", true},
		{"an override without a cluster is an error", nil, PurposeWorker, "high", "", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.cluster.PodPriority(tc.purpose, tc.override)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got.Class != tc.want {
				t.Errorf("class = %q, want %q", got.Class, tc.want)
			}
		})
	}
}
