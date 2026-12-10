package infra

import (
	"fmt"
	"slices"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// Purpose is a kind of pod zote creates. A priority scheme may name a class
// for each; a component's own priority setting overrides it.
type Purpose string

const (
	// PurposeInfra is cluster services: the infra/* components.
	PurposeInfra Purpose = "infra"
	// PurposeData is data services: the svc/* components, including the Jobs
	// that bring one up.
	PurposeData Purpose = "data"
	// PurposePublic is Deployments that serve requests from outside the
	// cluster: those with public hostnames.
	PurposePublic Purpose = "public"
	// PurposeServe is Deployments that serve requests from inside the cluster
	// only, reached directly through their Service.
	PurposeServe Purpose = "serve"
	// PurposeWorker is every other Deployment.
	PurposeWorker Purpose = "worker"
	// PurposeJob is Jobs.
	PurposeJob Purpose = "job"
	// PurposeCronJob is CronJobs, including data services' backups.
	PurposeCronJob Purpose = "cronjob"
)

// Priority is an installed priority scheme.
type Priority struct {
	// Classes names every class a pod may run at.
	Classes []string
	// Purposes names the class for each purpose. A purpose left out runs at
	// the cluster default.
	Purposes map[Purpose]string
	// Ready holds the resources a pod naming a class must wait on.
	Ready []pulumi.Resource
}

// PodPriority is the class a pod runs at.
type PodPriority struct {
	// Class is the PriorityClass to name. Empty runs at the cluster default.
	Class string
	// Ready holds the resources a pod naming Class must wait on.
	Ready []pulumi.Resource
}

// ClassName is Class for a pod spec's priorityClassName, nil when the pod runs
// at the cluster default.
func (p PodPriority) ClassName() pulumi.StringPtrInput {
	if p.Class == "" {
		return nil
	}

	return pulumi.StringPtr(p.Class)
}

// SetPriority records the installed priority scheme.
func (c *Cluster) SetPriority(p *Priority) {
	if c == nil {
		return
	}

	c.Priority = p
}

// PodPriority is the class a pod of purpose runs at: override when set,
// otherwise the purpose's class.
func (c *Cluster) PodPriority(purpose Purpose, override string) (PodPriority, error) {
	var p *Priority
	if c != nil {
		p = c.Priority
	}

	if override != "" {
		if p == nil {
			return PodPriority{}, fmt.Errorf("priority class %q set but no priority scheme is installed", override)
		}
		if !slices.Contains(p.Classes, override) {
			return PodPriority{}, fmt.Errorf("priority class %q is not one the scheme knows (%v)", override, p.Classes)
		}

		return PodPriority{Class: override, Ready: p.Ready}, nil
	}

	if p == nil || p.Purposes[purpose] == "" {
		return PodPriority{}, nil
	}

	return PodPriority{Class: p.Purposes[purpose], Ready: p.Ready}, nil
}
