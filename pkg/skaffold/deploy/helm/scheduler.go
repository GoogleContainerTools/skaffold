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

package helm

import (
	"context"

	"golang.org/x/sync/errgroup"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/latest"
)

// deployWhenDependenciesFinish deploys the releases concurrently. A release starts as soon as
// all the releases in its `dependsOn` list are complete, so it does not wait for unrelated releases.
// At most `concurrency` releases deploy at the same time; a value of zero or less means no limit.
// A release that waits for its dependencies does not use a slot.
// The dependency graph must be free of cycles and of unknown release names.
func deployWhenDependenciesFinish(ctx context.Context, releases []latest.HelmRelease, concurrency int, deploy func(context.Context, latest.HelmRelease) error) error {
	done := make(map[string]chan struct{}, len(releases))
	for _, r := range releases {
		done[r.Name] = make(chan struct{})
	}

	var slots chan struct{}
	if concurrency > 0 {
		slots = make(chan struct{}, concurrency)
	}

	g, gctx := errgroup.WithContext(ctx)
	for _, release := range releases {
		g.Go(func() error {
			for _, dep := range release.DependsOn {
				select {
				case <-done[dep]:
				case <-gctx.Done():
					return gctx.Err()
				}
			}

			if slots != nil {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-gctx.Done():
					return gctx.Err()
				}
			}

			if err := deploy(gctx, release); err != nil {
				return err
			}
			close(done[release.Name])
			return nil
		})
	}
	return g.Wait()
}
