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

package runner

import (
	"context"
	"io"
	"testing"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/build/cache"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/config"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/graph"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/platform"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/runner/runcontext"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/latest"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/tag"
	"github.com/GoogleContainerTools/skaffold/v2/testutil"
)

func TestApplyDefaultRepoToCacheFrom(t *testing.T) {
	tests := []struct {
		description string
		defaultRepo string
		pipelines   map[string]latest.Pipeline
		artifacts   []*latest.Artifact
		expected    [][]string
	}{
		{
			description: "applies default repo to cacheFrom matching defined artifacts",
			defaultRepo: "gcr.io/my-project",
			pipelines: map[string]latest.Pipeline{
				"default": {
					Build: latest.BuildConfig{
						Artifacts: []*latest.Artifact{
							{ImageName: "restore"},
							{ImageName: "base"},
						},
					},
				},
			},
			artifacts: []*latest.Artifact{
				{
					ImageName: "app",
					ArtifactType: latest.ArtifactType{
						DockerArtifact: &latest.DockerArtifact{
							CacheFrom: []string{
								"app",
								"app:latest",
								"restore:latest",
								"base",
								"golang:1.22",
							},
						},
					},
				},
			},
			expected: [][]string{
				{
					"app",
					"gcr.io/my-project/app:latest",
					"gcr.io/my-project/restore:latest",
					"gcr.io/my-project/base",
					"golang:1.22",
				},
			},
		},
		{
			description: "no default repo leaves cacheFrom unchanged",
			defaultRepo: "",
			artifacts: []*latest.Artifact{
				{
					ImageName: "app",
					ArtifactType: latest.ArtifactType{
						DockerArtifact: &latest.DockerArtifact{
							CacheFrom: []string{"restore:latest", "golang:1.22"},
						},
					},
				},
			},
			expected: [][]string{
				{"restore:latest", "golang:1.22"},
			},
		},
		{
			description: "external cacheFrom image is not rewritten",
			defaultRepo: "gcr.io/my-project",
			artifacts: []*latest.Artifact{
				{
					ImageName: "app",
					ArtifactType: latest.ArtifactType{
						DockerArtifact: &latest.DockerArtifact{
							CacheFrom: []string{"ubuntu:22.04", "gcr.io/other/cache:v1"},
						},
					},
				},
			},
			expected: [][]string{
				{"ubuntu:22.04", "gcr.io/other/cache:v1"},
			},
		},
	}

	for _, test := range tests {
		testutil.Run(t, test.description, func(t *testutil.T) {
			var defaultRepo *string
			if test.defaultRepo != "" {
				r := test.defaultRepo
				defaultRepo = &r
			}

			var ordered []string
			for k := range test.pipelines {
				ordered = append(ordered, k)
			}

			rc := &runcontext.RunContext{
				Pipelines: runcontext.NewPipelines(test.pipelines, ordered),
				Cluster: config.Cluster{
					DefaultRepo: config.NewStringOrUndefined(defaultRepo),
				},
			}
			noopCache, err := cache.NewCache(context.Background(), rc, nil, nil, nil, nil)
			t.CheckNoError(err)
			b := NewBuilder(&TestBench{}, &tag.GitCommit{}, platform.Resolver{}, noopCache, rc)

			got, err := b.applyDefaultRepoToCacheFrom(test.artifacts)
			t.CheckNoError(err)

			for i, a := range got {
				t.CheckDeepEqual(test.expected[i], a.DockerArtifact.CacheFrom)
			}
		})
	}
}

func TestBuilderAppliesDefaultRepoToCacheFromDuringBuild(t *testing.T) {
	testutil.Run(t, "Builder.Build passes rewritten cacheFrom to underlying builder without mutating input", func(t *testutil.T) {
		defaultRepo := "gcr.io/test"
		restore := &latest.Artifact{ImageName: "restore"}
		app := &latest.Artifact{
			ImageName: "app",
			ArtifactType: latest.ArtifactType{
				DockerArtifact: &latest.DockerArtifact{
					CacheFrom: []string{"restore:latest", "alpine:3.19"},
				},
			},
		}

		var builtArtifacts []*latest.Artifact
		tb := &captureArtifactsBuilder{onBuild: func(artifacts []*latest.Artifact) {
			builtArtifacts = artifacts
		}}

		rc := &runcontext.RunContext{
			Pipelines: runcontext.NewPipelines(map[string]latest.Pipeline{
				"default": {
					Build: latest.BuildConfig{
						Artifacts: []*latest.Artifact{restore, app},
					},
				},
			}, []string{"default"}),
			Cluster: config.Cluster{
				DefaultRepo: config.NewStringOrUndefined(&defaultRepo),
			},
		}

		noopCache, err := cache.NewCache(context.Background(), rc, nil, nil, nil, nil)
		t.CheckNoError(err)
		b := NewBuilder(tb, &tag.ChecksumTagger{}, platform.Resolver{}, noopCache, rc)
		_, buildErr := b.Build(context.Background(), io.Discard, []*latest.Artifact{app})
		t.CheckNoError(buildErr)

		t.CheckDeepEqual([]string{"gcr.io/test/restore:latest", "alpine:3.19"}, builtArtifacts[0].DockerArtifact.CacheFrom)
		t.CheckDeepEqual([]string{"restore:latest", "alpine:3.19"}, app.DockerArtifact.CacheFrom)
	})
}

type captureArtifactsBuilder struct {
	TestBench
	onBuild func([]*latest.Artifact)
}

func (c *captureArtifactsBuilder) Build(ctx context.Context, out io.Writer, tags tag.ImageTags, resolver platform.Resolver, artifacts []*latest.Artifact) ([]graph.Artifact, error) {
	if c.onBuild != nil {
		c.onBuild(artifacts)
	}
	return c.TestBench.Build(ctx, out, tags, resolver, artifacts)
}
