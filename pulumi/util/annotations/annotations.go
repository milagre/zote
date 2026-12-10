// Package annotations holds Pulumi Kubernetes metadata annotation keys and values.
package annotations

const (
	PatchForceKey = "pulumi.com/patchForce"

	SkipAwaitKey      = "pulumi.com/skipAwait"
	SkipAwaitValueAll = "true"

	WaitForKey            = "pulumi.com/waitFor"
	WaitForValueImmediate = "jsonpath={.metadata.uid}"

	// SafeToEvictKey on a pod tells the cluster autoscaler whether it may evict
	// the pod to remove its node; "false" keeps the node while the pod runs.
	SafeToEvictKey        = "cluster-autoscaler.kubernetes.io/safe-to-evict"
	SafeToEvictValueNever = "false"
)
