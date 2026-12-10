package helm

import (
	"fmt"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/milagre/zote/pulumi/infra"
)

// Values builds [pulumi.Map] from nested map/slice literals. Leaves may be plain Go
// scalars (string, int, int64, float64, bool, nil) or any value satisfying pulumi.Input
// (for example StringOutput or BoolOutput from other resources).
func Values(m map[string]any) pulumi.Map {
	out := pulumi.Map{}
	for k, v := range m {
		out[k] = valueInput(v)
	}

	return out
}

func valueInput(v any) pulumi.Input {
	switch x := v.(type) {
	case map[string]any:
		return Values(x)

	case map[string]string:
		out := pulumi.StringMap{}
		for k, v := range x {
			out[k] = pulumi.String(v)
		}

		return out

	case []any:
		arr := make(pulumi.Array, 0, len(x))
		for _, el := range x {
			arr = append(arr, valueInput(el))
		}

		return arr

	case string:
		return pulumi.String(x)
	case int:
		return pulumi.Int(x)
	case int64:
		return pulumi.Int(int(x))
	case float64:
		return pulumi.Float64(x)
	case bool:
		return pulumi.Bool(x)
	case nil:
		return nil

	case pulumi.Input:
		return x

	default:
		panic(fmt.Sprintf("helm.Values: unsupported type %T for value %v", v, v))
	}
}

// Priority has the chart's pods run at prio: SetPriority on its values, and
// the release waits on the class.
func (a *ChartArgs) Priority(prio infra.PodPriority, paths ...string) error {
	if prio.Class == "" {
		return nil
	}

	if a.Values == nil {
		a.Values = pulumi.Map{}
	}
	if err := SetPriority(a.Values, prio, paths...); err != nil {
		return err
	}
	a.DependsOn = append(a.DependsOn, prio.Ready...)

	return nil
}

// SetPriority sets prio.Class at each dotted values path, creating maps along
// the way and keeping what is already there. A pod at the cluster default
// leaves the values alone, so the chart keeps its own default.
func SetPriority(values pulumi.Map, prio infra.PodPriority, paths ...string) error {
	if prio.Class == "" {
		return nil
	}

	for _, path := range paths {
		if err := setAt(values, strings.Split(path, "."), pulumi.String(prio.Class)); err != nil {
			return fmt.Errorf("priority class at %s: %w", path, err)
		}
	}

	return nil
}

func setAt(m pulumi.Map, keys []string, value pulumi.Input) error {
	if len(keys) == 1 {
		m[keys[0]] = value

		return nil
	}

	child := pulumi.Map{}
	if next, ok := m[keys[0]]; ok {
		existing, ok := next.(pulumi.Map)
		if !ok {
			return fmt.Errorf("%s holds %T, not a map", keys[0], next)
		}
		child = existing
	}
	m[keys[0]] = child

	if err := setAt(child, keys[1:], value); err != nil {
		return fmt.Errorf("%s: %w", keys[0], err)
	}

	return nil
}
