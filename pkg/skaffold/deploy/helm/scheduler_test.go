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
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/latest"
	"github.com/GoogleContainerTools/skaffold/v2/testutil"
)

const schedulerTestTimeout = 5 * time.Second

func runScheduler(t *testing.T, releases []latest.HelmRelease, concurrency int, deploy func(context.Context, latest.HelmRelease) error) error {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		result <- deployWhenDependenciesFinish(context.Background(), releases, concurrency, deploy)
	}()
	select {
	case err := <-result:
		return err
	case <-time.After(schedulerTestTimeout):
		t.Fatal("the releases did not complete: a release waited for a release that is not its dependency")
		return nil
	}
}

func TestDeployWhenDependenciesFinishDoesNotWaitForUnrelatedReleases(t *testing.T) {
	releases := []latest.HelmRelease{
		{Name: "slow"},
		{Name: "fast"},
		{Name: "app", DependsOn: []string{"fast"}},
	}
	appStarted := make(chan struct{})

	err := runScheduler(t, releases, 0, func(_ context.Context, r latest.HelmRelease) error {
		switch r.Name {
		case "slow":
			// "slow" completes only after "app" starts. A scheduler that deploys level by level never gets there.
			<-appStarted
		case "app":
			close(appStarted)
		}
		return nil
	})

	testutil.CheckError(t, false, err)
}

func TestDeployWhenDependenciesFinishKeepsDependencyOrder(t *testing.T) {
	releases := []latest.HelmRelease{
		{Name: "a", DependsOn: []string{"b", "c"}},
		{Name: "b", DependsOn: []string{"c"}},
		{Name: "c"},
	}
	var mu sync.Mutex
	var order []string

	err := runScheduler(t, releases, 0, func(_ context.Context, r latest.HelmRelease) error {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, r.Name)
		return nil
	})

	testutil.CheckErrorAndDeepEqual(t, false, err, []string{"c", "b", "a"}, order)
}

func TestDeployWhenDependenciesFinishRespectsConcurrency(t *testing.T) {
	releases := make([]latest.HelmRelease, 0, 8)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		releases = append(releases, latest.HelmRelease{Name: name})
	}
	var running, highest atomic.Int32

	err := runScheduler(t, releases, 2, func(_ context.Context, _ latest.HelmRelease) error {
		now := running.Add(1)
		for {
			seen := highest.Load()
			if now <= seen || highest.CompareAndSwap(seen, now) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		running.Add(-1)
		return nil
	})

	testutil.CheckError(t, false, err)
	if highest.Load() > 2 {
		t.Errorf("expected at most 2 releases at the same time, got %d", highest.Load())
	}
}

func TestDeployWhenDependenciesFinishWaitingReleaseUsesNoSlot(t *testing.T) {
	releases := []latest.HelmRelease{
		{Name: "app", DependsOn: []string{"database"}},
		{Name: "database"},
	}
	var mu sync.Mutex
	var order []string

	// With one slot, "app" must not hold the slot while it waits for "database".
	err := runScheduler(t, releases, 1, func(_ context.Context, r latest.HelmRelease) error {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, r.Name)
		return nil
	})

	testutil.CheckErrorAndDeepEqual(t, false, err, []string{"database", "app"}, order)
}

func TestDeployWhenDependenciesFinishStopsDependentsOnFailure(t *testing.T) {
	releases := []latest.HelmRelease{
		{Name: "database"},
		{Name: "app", DependsOn: []string{"database"}},
	}
	failure := errors.New("database failed")
	var appDeployed atomic.Bool

	err := runScheduler(t, releases, 0, func(_ context.Context, r latest.HelmRelease) error {
		if r.Name == "database" {
			return failure
		}
		appDeployed.Store(true)
		return nil
	})

	if !errors.Is(err, failure) {
		t.Errorf("expected the error of the failed release, got %v", err)
	}
	if appDeployed.Load() {
		t.Error("a release was deployed after its dependency failed")
	}
}
