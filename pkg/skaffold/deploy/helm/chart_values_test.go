/*
Copyright 2019 The Skaffold Authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package helm

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blang/semver"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/latest"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/util"
	"github.com/GoogleContainerTools/skaffold/v2/testutil"
)

type chartValuesCommand struct {
	util.Command
	run func(context.Context, *exec.Cmd) error
}

func (c chartValuesCommand) RunCmd(ctx context.Context, cmd *exec.Cmd) error {
	return c.run(ctx, cmd)
}

func writeChartValues(t *testing.T, dir string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, "chart-1.2.3.tgz"))
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"values-prod.yaml", "values-extra.yaml"} {
		content := "name: " + name + "\n"
		if err := tw.WriteHeader(&tar.Header{Name: "chart/" + name, Mode: 0600, Typeflag: tar.TypeReg, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDeployChartValuesFiles(t *testing.T) {
	tests := []struct {
		name                  string
		failPull, failInstall bool
	}{
		{name: "deploy and redeploy"},
		{name: "second extraction fails", failPull: true},
		{name: "installation fails", failInstall: true},
	}
	for _, tt := range tests {
		testutil.Run(t, tt.name, func(t *testutil.T) {
			upgrade := true
			originalValues := []string{"local.yaml", ":chart:values-prod.yaml", ":chart:values-extra.yaml"}
			r := latest.HelmRelease{Name: "release", RemoteChart: "oci://registry.example.com/chart", UpgradeOnChange: &upgrade, ValuesFiles: append([]string(nil), originalValues...)}
			h := &Deployer{LegacyHelmDeploy: &latest.LegacyHelmDeploy{}, kubeContext: "test-context"}
			for attempt := 0; attempt < 2; attempt++ {
				var dirs []string
				var installs int
				pullFailure := errors.New("pull failed")
				installFailure := errors.New("install failed")
				t.Override(&util.DefaultExecCommand, chartValuesCommand{run: func(_ context.Context, cmd *exec.Cmd) error {
					switch cmd.Args[3] {
					case "pull":
						var dir string
						for i, arg := range cmd.Args {
							if arg == "--destination" {
								dir = cmd.Args[i+1]
							}
						}
						if dir == "" {
							t.Fatal("missing chart destination")
						}
						dirs = append(dirs, dir)
						if tt.failPull && len(dirs) == 2 {
							return pullFailure
						}
						writeChartValues(t.T, dir)
					case "get":
						// The existing release is upgraded; an empty manifest is sufficient here.
					case "upgrade":
						installs++
						var files []string
						for i, arg := range cmd.Args {
							if arg == "-f" {
								files = append(files, cmd.Args[i+1])
							}
						}
						if len(files) != 3 {
							t.Fatalf("expected three values files, got %v", files)
						}
						t.CheckDeepEqual("local.yaml", files[0])
						for i, name := range []string{"values-prod.yaml", "values-extra.yaml"} {
							data, err := os.ReadFile(files[i+1])
							t.RequireNoError(err)
							t.CheckDeepEqual("name: "+name+"\n", string(data))
						}
						if tt.failInstall {
							return installFailure
						}
					default:
						t.Fatalf("unexpected command: %v", cmd.Args)
					}
					return nil
				}})
				_, _, err := h.deployRelease(context.Background(), io.Discard, "release", r, nil, semver.MustParse("3.1.0"), "1.2.3", "")
				switch {
				case tt.failPull:
					if !errors.Is(err, pullFailure) {
						t.Fatalf("expected pull failure, got %v", err)
					}
					t.CheckDeepEqual(0, installs)
				case tt.failInstall:
					if err == nil || !strings.Contains(err.Error(), "install failed") {
						t.Fatalf("expected install failure, got %v", err)
					}
					t.CheckDeepEqual(1, installs)
				default:
					t.RequireNoError(err)
					t.CheckDeepEqual(1, installs)
				}
				t.CheckDeepEqual(originalValues, r.ValuesFiles)
				t.CheckDeepEqual(2, len(dirs))
				for _, dir := range dirs {
					if _, err := os.Stat(dir); !os.IsNotExist(err) {
						t.Fatalf("chart temporary directory was not removed: %s (%v)", dir, err)
					}
				}
			}
		})
	}
}

func TestDeployChartValuesRequiresRemoteChart(t *testing.T) {
	h := &Deployer{LegacyHelmDeploy: &latest.LegacyHelmDeploy{}}
	r := latest.HelmRelease{ChartPath: "local-chart", ValuesFiles: []string{":chart:values.yaml"}}
	_, _, err := h.deployRelease(context.Background(), io.Discard, "release", r, nil, semver.MustParse("3.1.0"), "", "")
	if err == nil || !strings.Contains(err.Error(), "require a remoteChart") {
		t.Fatalf("expected remoteChart validation error, got %v", err)
	}
}
