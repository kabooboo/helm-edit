package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/cli"
	release "helm.sh/helm/v4/pkg/release/v1"
)

func testRelease() *release.Release {
	return &release.Release{
		Name:      "web",
		Namespace: "apps",
		Config:    map[string]any{"replicaCount": float64(1)},
		Chart: &chart.Chart{Metadata: &chart.Metadata{
			Name: "web", Version: "1.0.0",
			Dependencies: []*chart.Dependency{{Name: "front", Alias: "front"}},
		}},
		Manifest: "---\n# Source: web/templates/svc.yaml\n---\n# Source: web/charts/front/templates/deploy.yaml\n",
		Hooks:    []*release.Hook{{Path: "web/charts/db/templates/migrate.yaml"}},
	}
}

func TestMissingSubcharts(t *testing.T) {
	rel := testRelease()
	if got := missingSubcharts(rel, rel.Chart); !reflect.DeepEqual(got, []string{"db"}) {
		t.Fatalf("got %v, want [db]", got)
	}
}

func TestEditValues(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "none"))
	for _, tc := range []struct {
		name, script string
		wantVals     map[string]any
		wantErr      string
	}{
		{"edit", `sed -i.bak 's/replicaCount: 1/replicaCount: 2/' "$1"`, map[string]any{"replicaCount": float64(2)}, ""},
		{"unchanged", `true`, nil, ""},
		{"comment only", `echo '# hi' >> "$1"`, nil, ""},
		{"invalid then given up", `grep -q '^# error:' "$1" || echo 'x: [' >> "$1"`, nil, "edited values kept in"},
		{"invalid then fixed", `if grep -q '^# error:' "$1"; then sed -i.bak 's/x: \[/x: 1/' "$1"; else echo 'x: [' >> "$1"; fi`,
			map[string]any{"replicaCount": float64(1), "x": float64(1)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			editor := filepath.Join(t.TempDir(), "editor.sh")
			os.WriteFile(editor, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o700)
			t.Setenv("EDITOR", editor)

			vals, path, err := editValues(cli.New(), testRelease())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if b, _ := os.ReadFile(path); !strings.Contains(string(b), "x: [") {
					t.Fatalf("edits lost, file has %q", b)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantVals == nil && vals != nil || tc.wantVals != nil && !reflect.DeepEqual(map[string]any(vals), tc.wantVals) {
				t.Fatalf("vals = %v, want %v", vals, tc.wantVals)
			}
		})
	}
}
