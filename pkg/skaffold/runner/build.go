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

package runner

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/build"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/build/cache"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/config"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/constants"
	deployutil "github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/deploy/util"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/docker"
	eventV2 "github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/event/v2"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/graph"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/output"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/platform"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/runner/runcontext"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/latest"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/tag"
)

func NewBuilder(builder build.Builder, tagger tag.Tagger, platforms platform.Resolver, cache cache.Cache, runCtx *runcontext.RunContext) *Builder {
	return &Builder{
		Builder:   builder,
		tagger:    tagger,
		platforms: platforms,
		cache:     cache,
		runCtx:    runCtx,
	}
}

type Builder struct {
	Builder   build.Builder
	tagger    tag.Tagger
	platforms platform.Resolver
	cache     cache.Cache
	Builds    []graph.Artifact

	hasBuilt bool
	runCtx   *runcontext.RunContext
}

// GetBuilds returns the builds value.
func (r *Builder) GetBuilds() []graph.Artifact {
	return r.Builds
}

// Build builds a list of artifacts.
func (r *Builder) Build(ctx context.Context, out io.Writer, artifacts []*latest.Artifact) ([]graph.Artifact, error) {
	eventV2.TaskInProgress(constants.Build, "Build containers")
	out, ctx = output.WithEventContext(ctx, out, constants.Build, constants.SubtaskIDNone)

	// Use tags directly from the Kubernetes manifests.
	if r.runCtx.DigestSource() == constants.NoneDigestSource {
		return []graph.Artifact{}, nil
	}

	if err := CheckWorkspaces(artifacts); err != nil {
		eventV2.TaskFailed(constants.Build, err)
		return nil, err
	}

	tags, err := deployutil.ImageTags(ctx, r.runCtx, r.tagger, out, artifacts)
	if err != nil {
		eventV2.TaskFailed(constants.Build, err)
		return nil, err
	}

	// In dry-run mode or with --digest-source set to 'remote' or 'tag' in render, we don't build anything, just return the tag for each artifact.
	switch {
	case r.runCtx.DryRun():
		output.Yellow.Fprintln(out, "Skipping build phase since --dry-run=true")
		return artifactsWithTags(tags, artifacts), nil
	case r.runCtx.RenderOnly() && r.runCtx.DigestSource() == constants.RemoteDigestSource:
		output.Yellow.Fprintln(out, "Skipping build phase since --digest-source=remote")
		return artifactsWithTags(tags, artifacts), nil
	case r.runCtx.RenderOnly() && r.runCtx.DigestSource() == constants.TagDigestSource:
		output.Yellow.Fprintln(out, "Skipping build phase since --digest-source=tag")
		return artifactsWithTags(tags, artifacts), nil
	default:
	}

	artifacts, err = r.applyDefaultRepoToCacheFrom(artifacts)
	if err != nil {
		eventV2.TaskFailed(constants.Build, err)
		return nil, err
	}

	bRes, err := r.cache.Build(ctx, out, tags, artifacts, r.platforms, func(ctx context.Context, out io.Writer, tags tag.ImageTags, artifacts []*latest.Artifact, platforms platform.Resolver) ([]graph.Artifact, error) {
		if len(artifacts) == 0 {
			return nil, nil
		}

		r.hasBuilt = true
		if err != nil {
			return nil, err
		}
		bRes, err := r.Builder.Build(ctx, out, tags, platforms, artifacts)
		if err != nil {
			return nil, err
		}

		return bRes, nil
	})
	if err != nil {
		eventV2.TaskFailed(constants.Build, err)
		return nil, err
	}

	// Make sure all artifacts are redeployed. Not only those that were just built.
	r.Builds = build.MergeWithPreviousBuilds(bRes, r.Builds)

	eventV2.TaskSucceeded(constants.Build)
	return bRes, nil
}

// ApplyDefaultRepo applies the default repo to a given image tag.
func (r *Builder) ApplyDefaultRepo(tag string) (string, error) {
	return deployutil.ApplyDefaultRepo(r.runCtx.GlobalConfig(), r.runCtx.DefaultRepo(), tag)
}

// applyDefaultRepoToCacheFrom rewrites cacheFrom entries whose base image matches
// a defined artifact repository using the configured default-repo, leaving external
// cache sources and exact self-references (handled per-tag by adjustCacheFrom) intact.
func (r *Builder) applyDefaultRepoToCacheFrom(artifacts []*latest.Artifact) ([]*latest.Artifact, error) {
	repo, err := config.GetDefaultRepo(r.runCtx.GlobalConfig(), r.runCtx.DefaultRepo())
	if err != nil {
		return nil, fmt.Errorf("getting default repo: %w", err)
	}
	if repo == "" {
		return artifacts, nil
	}

	definedImages := make(map[string]struct{})
	for _, p := range r.runCtx.GetPipelines() {
		for _, a := range p.Build.Artifacts {
			definedImages[a.ImageName] = struct{}{}
		}
	}
	for _, a := range artifacts {
		definedImages[a.ImageName] = struct{}{}
	}

	updated := make([]*latest.Artifact, len(artifacts))
	for i, a := range artifacts {
		if a.DockerArtifact == nil || len(a.DockerArtifact.CacheFrom) == 0 {
			updated[i] = a
			continue
		}

		cacheFrom := make([]string, len(a.DockerArtifact.CacheFrom))
		changed := false
		for j, from := range a.DockerArtifact.CacheFrom {
			cacheFrom[j] = from
			// Exact self-references are rewritten to the built image tag downstream.
			if from == a.ImageName {
				continue
			}
			parsed, err := docker.ParseReference(from)
			if err != nil {
				continue
			}
			if _, ok := definedImages[parsed.BaseName]; !ok {
				continue
			}
			rewritten, err := r.ApplyDefaultRepo(from)
			if err != nil {
				return nil, err
			}
			if rewritten != from {
				cacheFrom[j] = rewritten
				changed = true
			}
		}

		if !changed {
			updated[i] = a
			continue
		}

		artifactCopy := *a
		dockerCopy := *a.DockerArtifact
		dockerCopy.CacheFrom = cacheFrom
		artifactCopy.DockerArtifact = &dockerCopy
		updated[i] = &artifactCopy
	}

	return updated, nil
}

// HasBuilt returns true if this runner has built something.
func (r *Builder) HasBuilt() bool {
	return r.hasBuilt
}

func artifactsWithTags(tags tag.ImageTags, artifacts []*latest.Artifact) []graph.Artifact {
	var bRes []graph.Artifact
	for _, artifact := range artifacts {
		bRes = append(bRes, graph.Artifact{
			ImageName:   artifact.ImageName,
			Tag:         tags[artifact.ImageName],
			RuntimeType: artifact.RuntimeType,
		})
	}

	return bRes
}

func CheckWorkspaces(artifacts []*latest.Artifact) error {
	for _, a := range artifacts {
		if a.Workspace != "" {
			if info, err := os.Stat(a.Workspace); err != nil {
				// err could be permission-related
				if os.IsNotExist(err) {
					return fmt.Errorf("image %q context %q does not exist", a.ImageName, a.Workspace)
				}
				return fmt.Errorf("image %q context %q: %w", a.ImageName, a.Workspace, err)
			} else if !info.IsDir() {
				return fmt.Errorf("image %q context %q is not a directory", a.ImageName, a.Workspace)
			}
		}
	}
	return nil
}
