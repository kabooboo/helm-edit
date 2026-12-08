package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/ktr0731/go-fuzzyfinder"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/common"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/downloader"
	"helm.sh/helm/v4/pkg/getter"
	"helm.sh/helm/v4/pkg/kube"
	"helm.sh/helm/v4/pkg/registry"
	release "helm.sh/helm/v4/pkg/release/v1"
	"sigs.k8s.io/yaml"
)

const usage = `Edit the values of a release in $EDITOR, then upgrade it with the same chart.

Usage:
  helm edit [RELEASE|-] [NAMESPACE] [-n NAMESPACE] [-A]

  RELEASE omitted or "-" opens a fuzzy finder.
  -A, --all   look for releases in all namespaces
`

const errPrefix = "# error: "

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	settings := cli.New()
	var pos []string
	all := false
	for _, a := range args {
		switch a {
		case "-A", "--all", "--all-namespaces":
			all = true
		case "-h", "--help":
			fmt.Print(usage)
			return nil
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) > 2 {
		return errors.New("too many arguments\n\n" + usage)
	}
	if len(pos) == 2 {
		settings.SetNamespace(pos[1])
	}
	name := ""
	if len(pos) > 0 && pos[0] != "-" {
		name = pos[0]
	}

	rel, err := findRelease(settings, name, all)
	if err != nil {
		return err
	}
	settings.SetNamespace(rel.Namespace)
	cfg, err := newConfig(settings, rel.Namespace)
	if err != nil {
		return err
	}

	ch, err := fullChart(settings, rel)
	if err != nil {
		return fmt.Errorf("cannot rebuild chart %s of release %q: %w", chartRef(rel), rel.Name, err)
	}

	vals, path, err := editValues(settings, rel)
	if err != nil || vals == nil {
		return err
	}

	kube.ManagedFieldsManager = "helm"
	up := action.NewUpgrade(cfg)
	up.Namespace = rel.Namespace
	up.ResetValues = true
	up.Timeout = 5 * time.Minute
	up.WaitStrategy = kube.HookOnlyStrategy
	up.MaxHistory = settings.MaxHistory

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(os.Stderr, "Upgrading %s/%s with chart %s\n", rel.Namespace, rel.Name, chartRef(rel))
	res, err := up.RunWithContext(ctx, rel.Name, ch, vals)
	if err != nil {
		return fmt.Errorf("%w\nedited values kept in %s", err, path)
	}
	os.Remove(path)
	if r, ok := res.(*release.Release); ok {
		fmt.Printf("Release %q has been upgraded. Revision: %d\n", r.Name, r.Version)
	}
	return nil
}

func newConfig(settings *cli.EnvSettings, namespace string) (*action.Configuration, error) {
	cfg := action.NewConfiguration()
	return cfg, cfg.Init(settings.RESTClientGetter(), namespace, os.Getenv("HELM_DRIVER"))
}

func chartRef(rel *release.Release) string {
	return rel.Chart.Metadata.Name + "-" + rel.Chart.Metadata.Version
}

func findRelease(settings *cli.EnvSettings, name string, all bool) (*release.Release, error) {
	ns := settings.Namespace()
	if all {
		ns = ""
	}
	cfg, err := newConfig(settings, ns)
	if err != nil {
		return nil, err
	}
	list := action.NewList(cfg)
	list.AllNamespaces = all
	if name != "" {
		list.Filter = "^" + regexp.QuoteMeta(name) + "$"
	}
	list.Deployed, list.Failed = true, true
	list.SetStateMask()
	found, err := list.Run()
	if err != nil {
		return nil, err
	}
	var rels []*release.Release
	for _, r := range found {
		if r, ok := r.(*release.Release); ok {
			rels = append(rels, r)
		}
	}

	where := fmt.Sprintf("namespace %q", ns)
	if all {
		where = "any namespace"
	}
	switch {
	case len(rels) == 0 && name != "":
		return nil, fmt.Errorf("release %q not found in %s", name, where)
	case len(rels) == 0:
		return nil, fmt.Errorf("no releases found in %s", where)
	case len(rels) == 1 && name != "":
		return rels[0], nil
	}

	var b bytes.Buffer
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, r := range rels {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Name, r.Namespace, chartRef(r), r.Info.Status)
	}
	tw.Flush()
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")

	i, err := fuzzyfinder.Find(lines, func(i int) string { return lines[i] },
		fuzzyfinder.WithHeader("Select release (name, namespace, chart, status)"),
		fuzzyfinder.WithPreviewWindow(func(i, _, _ int) string {
			if i < 0 {
				return ""
			}
			out, _ := toYAML(rels[i].Config)
			return string(out)
		}))
	if errors.Is(err, fuzzyfinder.ErrAbort) {
		return nil, errors.New("no release selected")
	}
	if err != nil {
		return nil, err
	}
	return rels[i], nil
}

// The release stores the parent chart only: subcharts are dropped on save.
// Refetch them at the versions pinned in the stored Chart.lock.
func fullChart(settings *cli.EnvSettings, rel *release.Release) (*chart.Chart, error) {
	ch := rel.Chart
	deps := ch.Metadata.Dependencies
	if len(deps) > 0 {
		if ch.Lock == nil || len(ch.Lock.Dependencies) != len(deps) {
			return nil, errors.New("chart has dependencies but no matching Chart.lock")
		}
		for i, d := range deps {
			// Helm overwrote Name with Alias when it processed the chart; the lock keeps the real name.
			locked := ch.Lock.Dependencies[i]
			if d.Name != locked.Name && d.Name != d.Alias {
				return nil, fmt.Errorf("Chart.lock out of sync with dependency %q", d.Name)
			}
			d.Name = locked.Name
		}
		subcharts, err := fetchDependencies(settings, ch.Lock.Dependencies)
		if err != nil {
			return nil, err
		}
		ch.SetDependencies(subcharts...)
	}

	if missing := missingSubcharts(rel, ch); len(missing) > 0 {
		return nil, fmt.Errorf("release has resources from subcharts %v that are not in the rebuilt chart, upgrading would delete them", missing)
	}
	return ch, nil
}

func fetchDependencies(settings *cli.EnvSettings, locked []*chart.Dependency) ([]*chart.Chart, error) {
	dir, err := os.MkdirTemp("", "helm-edit-deps-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	deps := make([]*chart.Dependency, len(locked))
	for i, d := range locked {
		deps[i] = &chart.Dependency{Name: d.Name, Version: d.Version, Repository: d.Repository, Alias: fmt.Sprintf("dep%d", i)}
	}
	chartYAML, err := yaml.Marshal(chart.Metadata{APIVersion: chart.APIVersionV2, Name: "deps", Version: "0.0.0", Dependencies: deps})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "Chart.yaml"), chartYAML, 0o600); err != nil {
		return nil, err
	}

	rc, err := registry.NewClient(
		registry.ClientOptEnableCache(true),
		registry.ClientOptWriter(os.Stderr),
		registry.ClientOptCredentialsFile(settings.RegistryConfig),
	)
	if err != nil {
		return nil, err
	}
	m := &downloader.Manager{
		Out:              io.Discard,
		ChartPath:        dir,
		SkipUpdate:       true,
		Getters:          getter.All(settings),
		RegistryClient:   rc,
		RepositoryConfig: settings.RepositoryConfig,
		RepositoryCache:  settings.RepositoryCache,
		ContentCache:     settings.ContentCache,
	}
	if err := m.Update(); err != nil {
		m.Out, m.SkipUpdate = os.Stderr, false
		if err := m.Update(); err != nil {
			return nil, err
		}
	}

	c, err := loader.Load(dir)
	if err != nil {
		return nil, err
	}
	for _, want := range locked {
		if !slices.ContainsFunc(c.Dependencies(), func(got *chart.Chart) bool {
			return got.Name() == want.Name && got.Metadata.Version == want.Version
		}) {
			return nil, fmt.Errorf("dependency %s-%s not fetched", want.Name, want.Version)
		}
	}
	return c.Dependencies(), nil
}

var subchartSource = regexp.MustCompile(`(?m)^# Source: [^/]+/charts/([^/]+)/`)

func missingSubcharts(rel *release.Release, ch *chart.Chart) []string {
	have := map[string]bool{}
	for _, d := range ch.Metadata.Dependencies {
		have[cmp.Or(d.Alias, d.Name)] = true
	}
	sources := rel.Manifest
	for _, h := range rel.Hooks {
		sources += "\n# Source: " + h.Path + "\n"
	}
	var missing []string
	for _, m := range subchartSource.FindAllStringSubmatch(sources, -1) {
		if !have[m[1]] && !slices.Contains(missing, m[1]) {
			missing = append(missing, m[1])
		}
	}
	return missing
}

func editValues(settings *cli.EnvSettings, rel *release.Release) (common.Values, string, error) {
	current, err := toYAML(rel.Config)
	if err != nil {
		return nil, "", err
	}
	header := fmt.Sprintf("# Values of release %q in namespace %q, context %q, chart %s.\n"+
		"# Save and quit to upgrade, leave the values unchanged to cancel.\n",
		rel.Name, rel.Namespace, kubeContext(settings), chartRef(rel))

	f, err := os.CreateTemp("", "helm-edit-"+rel.Name+"-*.yaml")
	if err != nil {
		return nil, "", err
	}
	f.Close()
	path := f.Name()

	content := header + string(current)
	for {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return nil, path, err
		}
		if err := openEditor(path); err != nil {
			return nil, path, fmt.Errorf("editor: %w", err)
		}
		edited, err := os.ReadFile(path)
		if err != nil {
			return nil, path, err
		}

		vals, parseErr := common.ReadValues(edited)
		if parseErr == nil {
			after, err := toYAML(vals)
			if err != nil {
				return nil, path, err
			}
			if bytes.Equal(after, current) {
				os.Remove(path)
				fmt.Fprintln(os.Stderr, "Edit cancelled, no changes made.")
				return nil, "", nil
			}
			return vals, path, nil
		}
		if string(edited) == content {
			return nil, path, fmt.Errorf("%w\nedited values kept in %s", parseErr, path)
		}

		body := strings.TrimPrefix(string(edited), header)
		for strings.HasPrefix(body, errPrefix) {
			_, body, _ = strings.Cut(body, "\n")
		}
		content = header + errPrefix + strings.ReplaceAll(parseErr.Error(), "\n", "\n"+errPrefix) + "\n" + body
	}
}

func toYAML(v map[string]any) ([]byte, error) {
	if len(v) == 0 {
		return nil, nil
	}
	return yaml.Marshal(v)
}

func kubeContext(settings *cli.EnvSettings) string {
	if settings.KubeContext != "" {
		return settings.KubeContext
	}
	raw, err := settings.RESTClientGetter().ToRawKubeConfigLoader().RawConfig()
	if err != nil {
		return ""
	}
	return raw.CurrentContext
}

func openEditor(path string) error {
	editor := strings.Fields(cmp.Or(os.Getenv("EDITOR"), "vi"))
	c := exec.Command(editor[0], append(editor[1:], path)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}
