// Package nodepool describes the kinds of node pool zote workloads run on.
//
// A pool is persistent unless it is marked ephemeral. An ephemeral pool's
// nodes come and go with demand, so the pool carries the ephemeral taint.
// Cluster and data services, including the Jobs that bring one up, stay on
// persistent nodes. Everything else zote creates, data services' backups
// included, may run on either.
package nodepool

import (
	corev1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/core/v1"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// The taint that marks a node pool ephemeral. Apply it to the pool when creating it.
const (
	EphemeralTaintKey    = "zote/ephemeral"
	EphemeralTaintValue  = "true"
	EphemeralTaintEffect = "NoSchedule"
)

// EphemeralToleration lets a pod run on ephemeral nodes.
func EphemeralToleration() *corev1.TolerationArgs {
	return &corev1.TolerationArgs{
		Key:      pulumi.String(EphemeralTaintKey),
		Operator: pulumi.String("Exists"),
		Effect:   pulumi.String(EphemeralTaintEffect),
	}
}
