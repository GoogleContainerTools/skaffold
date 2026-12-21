/*
Copyright 2022 The Skaffold Authors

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
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/util"
	"github.com/GoogleContainerTools/skaffold/v2/testutil"
)

type chartPullCommand struct {
	util.Command
	run func(context.Context, *exec.Cmd) error
}

func (c chartPullCommand) RunCmd(ctx context.Context, cmd *exec.Cmd) error {
	return c.run(ctx, cmd)
}

func chartValuesArchive(t *testing.T, name string, kind byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	content := "replicas: 3\n"
	hdr := &tar.Header{Name: name, Mode: 0600, Typeflag: kind}
	if kind == tar.TypeReg {
		hdr.Size = int64(len(content))
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if kind == tar.TypeReg {
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPullAndExtractChartFile(t *testing.T) {
	tests := []struct {
		name, archivePath, version, repo, wantErr        string
		kind                                             byte
		noArchive, invalidArchive, pullFailure, canceled bool
	}{
		{name: "OCI chart", archivePath: "mychart/values-prod.yaml", kind: tar.TypeReg, version: "1.2.3"},
		{name: "repository chart with default version", archivePath: "mychart/values-prod.yaml", kind: tar.TypeReg, repo: "https://charts.example.com"},
		{name: "missing file", archivePath: "mychart/values.yaml", kind: tar.TypeReg, wantErr: "not found"},
		{name: "nested file rejected", archivePath: "mychart/charts/child/values-prod.yaml", kind: tar.TypeReg, wantErr: "not found"},
		{name: "bare file rejected", archivePath: "values-prod.yaml", kind: tar.TypeReg, wantErr: "not found"},
		{name: "symlink rejected", archivePath: "mychart/values-prod.yaml", kind: tar.TypeSymlink, wantErr: "not found"},
		{name: "missing archive", noArchive: true, wantErr: "no chart archive"},
		{name: "corrupt archive", invalidArchive: true, wantErr: "gzip"},
		{name: "pull failure", pullFailure: true, wantErr: "failed to pull chart"},
		{name: "canceled pull", canceled: true, wantErr: "context canceled"},
	}
	for _, tt := range tests {
		testutil.Run(t, tt.name, func(t *testutil.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.canceled {
				cancel()
			}
			var tmpDir string
			pullErr := errors.New("registry unavailable")
			t.Override(&util.DefaultExecCommand, chartPullCommand{run: func(gotCtx context.Context, cmd *exec.Cmd) error {
				if gotCtx != ctx {
					t.Fatal("pull did not receive the deployment context")
				}
				for i, arg := range cmd.Args {
					if arg == "--destination" {
						tmpDir = cmd.Args[i+1]
					}
				}
				if tmpDir == "" {
					t.Fatal("missing pull destination")
				}
				wantArgs := []string{"helm", "--kube-context", "test-context", "pull", "oci://registry.example.com/mychart", "--destination", tmpDir}
				if tt.version != "" {
					wantArgs = append(wantArgs, "--version", tt.version)
				}
				if tt.repo != "" {
					wantArgs = append(wantArgs, "--repo", tt.repo)
				}
				wantArgs = append(wantArgs, "--debug", "--kubeconfig", "test-kubeconfig")
				t.CheckDeepEqual(wantArgs, cmd.Args)
				if tt.canceled {
					return gotCtx.Err()
				}
				if tt.pullFailure {
					return pullErr
				}
				if tt.noArchive {
					return nil
				}
				data := []byte("invalid gzip archive")
				if !tt.invalidArchive {
					data = chartValuesArchive(t.T, tt.archivePath, tt.kind)
				}
				return os.WriteFile(filepath.Join(tmpDir, "mychart-1.2.3.tgz"), data, 0600)
			}})
			h := mockClient{kubeContext: "test-context", kubeConfig: "test-kubeconfig", globalFlags: []string{"--debug"}}
			path, cleanup, err := PullAndExtractChartFile(ctx, h, "oci://registry.example.com/mychart", tt.version, tt.repo, "values-prod.yaml")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
				if cleanup != nil || path != "" {
					t.Fatal("failure returned a file or cleanup")
				}
				if tt.pullFailure && !errors.Is(err, pullErr) {
					t.Fatal("pull error was not preserved")
				}
				if tt.canceled && !errors.Is(err, context.Canceled) {
					t.Fatal("cancellation error was not preserved")
				}
			} else {
				t.RequireNoError(err)
				defer cleanup()
				data, err := os.ReadFile(path)
				t.RequireNoError(err)
				t.CheckDeepEqual("replicas: 3\n", string(data))
				cleanup()
			}
			if _, err := os.Stat(tmpDir); !os.IsNotExist(err) {
				t.Fatalf("temporary chart directory was not removed: %v", err)
			}
		})
	}
}

func TestPullAndExtractChartFileInvalidPath(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../values.yaml", "/values.yaml", "dir/values.yaml", `dir\values.yaml`} {
		testutil.Run(t, name, func(t *testutil.T) {
			t.Override(&util.DefaultExecCommand, chartPullCommand{run: func(context.Context, *exec.Cmd) error {
				t.Fatal("invalid file name must be rejected before helm pull")
				return nil
			}})
			_, cleanup, err := PullAndExtractChartFile(context.Background(), mockClient{}, "chart", "", "", name)
			if err == nil || cleanup != nil {
				t.Fatal("expected invalid chart-root file error")
			}
		})
	}
}
