/*
Copyright 2026 The Skaffold Authors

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

package cmd

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/config"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/graph"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/kubernetes/manifest"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/runner"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/runner/runcontext"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/util"
	"github.com/GoogleContainerTools/skaffold/v2/testutil"
)

type mockVerifyRunner struct {
	runner.Runner
	verify func() error
}

func (r *mockVerifyRunner) VerifyAndLog(context.Context, io.Writer, []graph.Artifact) error {
	return r.verify()
}

func (r *mockVerifyRunner) Cleanup(context.Context, io.Writer, bool, manifest.ManifestListByConfig, string) error {
	return nil
}

func TestDoVerify(t *testing.T) {
	verifyErr := errors.New("verify test failed")
	tests := []struct {
		name      string
		cancel    bool
		verifyErr error
		wantErr   string
	}{
		{name: "success"},
		{name: "failure", verifyErr: verifyErr, wantErr: verifyErr.Error()},
		{name: "interrupted", cancel: true, verifyErr: context.Canceled, wantErr: "verification interrupted"},
		{name: "interrupted without a runner error", cancel: true, wantErr: "verification interrupted"},
	}
	for _, test := range tests {
		testutil.Run(t, test.name, func(t *testutil.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			r := &mockVerifyRunner{verify: func() error {
				if test.cancel {
					cancel()
				}
				return test.verifyErr
			}}
			t.Override(&createRunner, func(context.Context, io.Writer, config.SkaffoldOptions) (runner.Runner, []util.VersionedConfig, *runcontext.RunContext, error) {
				return r, nil, nil, nil
			})

			err := doVerify(ctx, io.Discard)
			if test.wantErr == "" {
				t.CheckNoError(err)
			} else if err == nil || err.Error() != test.wantErr || errors.Is(err, context.Canceled) {
				t.Fatalf("doVerify() = %v, want reportable error %q", err, test.wantErr)
			}
		})
	}
}
