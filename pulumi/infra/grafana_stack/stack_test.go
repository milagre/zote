package grafana_stack

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDefaultAlloyRiverTemplate_includesScrapes(t *testing.T) {
	t.Parallel()

	cfg := fmt.Sprintf(defaultAlloyRiverTemplate, "http://mimir/push", 15*time.Second, "http://loki/push")

	for _, want := range []string{
		"prometheus.operator.podmonitors",
		"prometheus.operator.servicemonitors",
		"discovery.kubernetes",
		"__meta_kubernetes_pod_annotation_prometheus_io_scrape",
		"__meta_kubernetes_pod_label_service",
		`target_label  = "namespace"`,
		`target_label  = "name"`,
		`target_label  = "service"`,
		"prometheus.relabel \"zote_metrics\"",
		`regex         = "influxdb;(.+)"`,
		`replacement   = "influxdb_$1"`,
		`forward_to      = [prometheus.relabel.zote_metrics.receiver]`,
		"prometheus.scrape \"pods_annotations\"",
		"loki.source.kubernetes \"pod_logs\"",
		"discovery.kubernetes \"pod_logs\"",
		"loki.write \"default\"",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config missing %q", want)
		}
	}
}

// Every Alloy replica discovers every target in the cluster, so a metrics scrape that does not
// cluster scrapes, and writes, each target once per replica.
func TestDefaultAlloyRiverTemplate_metricsScrapesCluster(t *testing.T) {
	t.Parallel()

	cfg := fmt.Sprintf(defaultAlloyRiverTemplate, "http://mimir/push", 15*time.Second, "http://loki/push")
	clustered := regexp.MustCompile(`clustering\s*\{\s*enabled\s*=\s*true\s*\}`)

	scrapes := 0
	for header, body := range topLevelBlocks(cfg) {
		if !strings.HasPrefix(header, "prometheus.scrape ") && !strings.HasPrefix(header, "prometheus.operator.") {
			continue
		}

		scrapes++
		if !clustered.MatchString(body) {
			t.Errorf("%s does not enable clustering", header)
		}
	}
	if scrapes == 0 {
		t.Fatal("config has no metrics scrapes")
	}
}

// A pod annotated to honor its own labels is scraped apart from the rest, so
// labels it exports (e.g. the namespace of an object it describes) are not
// overwritten by the labels of the pod that exported them.
func TestDefaultAlloyRiverTemplate_honorLabelsScrape(t *testing.T) {
	t.Parallel()

	cfg := fmt.Sprintf(defaultAlloyRiverTemplate, "http://mimir/push", 15*time.Second, "http://loki/push")

	for _, want := range []string{
		"__meta_kubernetes_pod_annotation_" + strings.NewReplacer(".", "_", "/", "_", "-", "_").Replace(HonorLabelsAnnotation),
		"prometheus.scrape \"pods_annotations_honor_labels\"",
		"honor_labels    = true",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config missing %q", want)
		}
	}
}

// topLevelBlocks maps the header of each top-level River block, such as `prometheus.scrape "x"`,
// to the text inside its braces.
func topLevelBlocks(cfg string) map[string]string {
	blocks := map[string]string{}

	header := ""
	var body strings.Builder
	for _, line := range strings.Split(cfg, "\n") {
		switch {
		case header == "" && strings.HasSuffix(line, "{") && !strings.HasPrefix(line, " "):
			header = strings.TrimSpace(strings.TrimSuffix(line, "{"))
			body.Reset()
		case header != "" && line == "}":
			blocks[header] = body.String()
			header = ""
		case header != "":
			body.WriteString(line)
			body.WriteString("\n")
		}
	}

	return blocks
}
