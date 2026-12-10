// Package priority installs a priority scheme: the PriorityClasses a caller
// defines, and the class each kind of pod zote creates runs at.
//
// Pods take their priority when they are created, so pods running before a
// scheme is installed or changed keep their old priority until replaced.
package priority

import (
	"fmt"

	metav1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/meta/v1"
	schedulingv1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/scheduling/v1"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
	"github.com/milagre/zote/pulumi/util/tokens"
)

var typeToken = tokens.Token("infra", "Priority")

type Args struct {
	Config Config

	// Cluster records the scheme for the components that run at it.
	Cluster *infra.Cluster
}

type Priority struct {
	pulumi.ResourceState
}

func New(ctx *pulumi.Context, name string, args *Args, opts ...pulumi.ResourceOption) (*Priority, error) {
	if args == nil {
		return nil, fmt.Errorf("%s: args is required", typeToken)
	}
	if args.Cluster == nil {
		return nil, fmt.Errorf("%s: Cluster is required", typeToken)
	}
	if err := args.Config.Validate(); err != nil {
		return nil, fmt.Errorf("%s: config: %w", typeToken, err)
	}

	comp := &Priority{}
	if err := ctx.RegisterComponentResource(typeToken, name, comp, opts...); err != nil {
		return nil, fmt.Errorf("registering %s: %w", typeToken, err)
	}

	ready := make([]pulumi.Resource, 0, len(args.Config.Classes))
	for _, class := range args.Config.Classes {
		res, err := registerClass(ctx, name, class, comp)
		if err != nil {
			return nil, err
		}
		ready = append(ready, res)
	}

	p := args.Config.Purposes
	args.Cluster.SetPriority(&infra.Priority{
		Classes: args.Config.known(),
		Purposes: map[infra.Purpose]string{
			infra.PurposeInfra:   p.Infra,
			infra.PurposeData:    p.Data,
			infra.PurposePublic:  p.Public,
			infra.PurposeServe:   p.Serve,
			infra.PurposeWorker:  p.Worker,
			infra.PurposeJob:     p.Job,
			infra.PurposeCronJob: p.CronJob,
		},
		Ready: ready,
	})

	if err := ctx.RegisterResourceOutputs(comp, pulumi.Map{}); err != nil {
		return nil, fmt.Errorf("%s: registering outputs: %w", typeToken, err)
	}

	return comp, nil
}

func registerClass(ctx *pulumi.Context, name string, class Class, parent pulumi.Resource) (*schedulingv1.PriorityClass, error) {
	classArgs := &schedulingv1.PriorityClassArgs{
		Metadata: &metav1.ObjectMetaArgs{
			Name: pulumi.String(class.Name),
		},
		Value: pulumi.Int(class.Value),
	}
	if class.Default {
		classArgs.GlobalDefault = pulumi.BoolPtr(true)
	}
	if class.Preempts != nil && !*class.Preempts {
		classArgs.PreemptionPolicy = pulumi.StringPtr("Never")
	}
	if class.Description != "" {
		classArgs.Description = pulumi.StringPtr(class.Description)
	}

	res, err := schedulingv1.NewPriorityClass(ctx, name+"-"+class.Name, classArgs, pulumi.Parent(parent))
	if err != nil {
		return nil, fmt.Errorf("%s: class %s: %w", typeToken, class.Name, err)
	}

	return res, nil
}
