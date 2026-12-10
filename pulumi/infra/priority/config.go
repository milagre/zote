package priority

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// maxValue is the highest value Kubernetes lets a user-defined class take;
// values above it belong to the system classes.
const maxValue = 1_000_000_000

// systemClasses exist in every cluster. A purpose or component may name them
// without the scheme defining them.
var systemClasses = []string{"system-cluster-critical", "system-node-critical"}

var dnsSubdomain = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

// Config is a priority scheme: the classes to create, and the class each
// purpose runs at.
type Config struct {
	Classes  []Class  `yaml:"classes"`
	Purposes Purposes `yaml:"purposes,omitempty"`
}

// Class is one PriorityClass. When nodes run short, the scheduler evicts pods
// of lower value to place pods of higher value. The Kubernetes Cluster
// Autoscaler never adds a node for a pod below its
// --expendable-pods-priority-cutoff, -10 by default.
type Class struct {
	Name  string `yaml:"name"`
	Value int    `yaml:"value"`

	// Default makes this the cluster default: the class of every pod that
	// names none, including pods zote does not create. At most one class may
	// be the default.
	Default bool `yaml:"default,omitempty"`

	// Preempts false keeps this class's pods from evicting others to make
	// room; they wait instead, still ahead of lower classes. Unset preempts.
	Preempts *bool `yaml:"preempts,omitempty"`

	Description string `yaml:"description,omitempty"`
}

// Purposes names the class each kind of pod runs at unless its component names
// one. A purpose left empty runs at the cluster default. See infra.Purpose for
// what each covers.
type Purposes struct {
	Infra   string `yaml:"infra,omitempty"`
	Data    string `yaml:"data,omitempty"`
	Public  string `yaml:"public,omitempty"`
	Serve   string `yaml:"serve,omitempty"`
	Worker  string `yaml:"worker,omitempty"`
	Job     string `yaml:"job,omitempty"`
	CronJob string `yaml:"cronjob,omitempty"`
}

// Validate reports a scheme Kubernetes would reject, or one that names a class
// it does not define.
func (c Config) Validate() error {
	if len(c.Classes) == 0 {
		return fmt.Errorf("classes: at least one is required")
	}

	defaults := 0
	seen := map[string]bool{}
	for i, class := range c.Classes {
		if err := class.validate(); err != nil {
			return fmt.Errorf("classes[%d]: %w", i, err)
		}
		if seen[class.Name] {
			return fmt.Errorf("classes[%d]: %q is defined twice", i, class.Name)
		}
		seen[class.Name] = true

		if class.Default {
			defaults++
		}
	}
	if defaults > 1 {
		return fmt.Errorf("classes: %d are marked default, at most one may be", defaults)
	}

	known := c.known()
	for purpose, class := range c.Purposes.byName() {
		if class != "" && !slices.Contains(known, class) {
			return fmt.Errorf("purposes.%s: %q is not a defined class", purpose, class)
		}
	}

	return nil
}

func (c Class) validate() error {
	if c.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(c.Name) > 253 || !dnsSubdomain.MatchString(c.Name) {
		return fmt.Errorf("name %q must be a lowercase DNS subdomain", c.Name)
	}
	if strings.HasPrefix(c.Name, "system-") {
		return fmt.Errorf("name %q: the system- prefix is reserved", c.Name)
	}
	if c.Value > maxValue || c.Value < math.MinInt32 {
		return fmt.Errorf("%s: value %d is outside %d..%d", c.Name, c.Value, math.MinInt32, maxValue)
	}

	return nil
}

// known is every class a pod may name: the scheme's own and the system classes.
func (c Config) known() []string {
	out := make([]string, 0, len(c.Classes)+len(systemClasses))
	for _, class := range c.Classes {
		out = append(out, class.Name)
	}

	return append(out, systemClasses...)
}

func (p Purposes) byName() map[string]string {
	return map[string]string{
		"infra":   p.Infra,
		"data":    p.Data,
		"public":  p.Public,
		"serve":   p.Serve,
		"worker":  p.Worker,
		"job":     p.Job,
		"cronjob": p.CronJob,
	}
}
