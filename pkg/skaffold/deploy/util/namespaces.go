/*
Copyright 2021 The Skaffold Authors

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

package util

import (
	"fmt"
	"sort"

	kubectx "github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/kubernetes/context"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/latest"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/util"
)

// GetAllPodNamespaces lists the namespaces that should be watched.
//   - The namespace passed on the command line
//   - Current kube context's namespace, unless every pipeline only deploys Helm
//     releases that each set their own namespace (nothing is deployed there then)
//   - Namespaces referenced in Helm releases
func GetAllPodNamespaces(configNamespace string, pipelines []latest.Pipeline) ([]string, error) {
	nsMap := make(map[string]bool)

	switch {
	case configNamespace != "":
		nsMap[configNamespace] = true
	case onlyNamespacedHelmReleases(pipelines):
		// Every release names its namespace, so nothing lands in the kube context's
		// namespace. Watching it anyway makes the status check fail for users who
		// can only access the release namespaces (#7460).
	default:
		// Get current kube context's namespace
		config, err := kubectx.CurrentConfig()
		if err != nil {
			return nil, fmt.Errorf("getting k8s configuration: %w", err)
		}

		context, ok := config.Contexts[config.CurrentContext]
		if ok {
			nsMap[context.Namespace] = true
		} else {
			nsMap[""] = true
		}
	}

	// Set additional namespaces each helm release referenced
	helmReleasesNamespaces, err := collectHelmReleasesNamespaces(pipelines)
	if err != nil {
		return nil, fmt.Errorf("collecting helm releases namespaces: %w", err)
	}
	for _, namespace := range helmReleasesNamespaces {
		nsMap[namespace] = true
	}

	// Collate the slice of namespaces.
	namespaces := make([]string, 0, len(nsMap))
	for ns := range nsMap {
		namespaces = append(namespaces, ns)
	}

	sort.Strings(namespaces)
	return namespaces, nil
}

// onlyNamespacedHelmReleases reports whether every pipeline deploys only Helm releases
// and every one of those releases sets a namespace.
func onlyNamespacedHelmReleases(pipelines []latest.Pipeline) bool {
	if len(pipelines) == 0 {
		return false
	}
	for _, cfg := range pipelines {
		deploy := cfg.Deploy
		if deploy.LegacyHelmDeploy == nil || len(deploy.LegacyHelmDeploy.Releases) == 0 {
			return false
		}
		if deploy.KubectlDeploy != nil || deploy.KptDeploy != nil || deploy.DockerDeploy != nil || deploy.CloudRunDeploy != nil {
			return false
		}
		render := cfg.Render
		if len(render.RawK8s) > 0 || len(render.RemoteManifests) > 0 || render.Kustomize != nil || render.Helm != nil || len(render.Kpt) > 0 {
			return false
		}
		for _, release := range deploy.LegacyHelmDeploy.Releases {
			if release.Namespace == "" {
				return false
			}
		}
	}
	return true
}

func collectHelmReleasesNamespaces(pipelines []latest.Pipeline) ([]string, error) {
	var namespaces []string
	for _, cfg := range pipelines {
		if cfg.Deploy.LegacyHelmDeploy != nil {
			for _, release := range cfg.Deploy.LegacyHelmDeploy.Releases {
				if release.Namespace != "" {
					templatedNamespace, err := util.ExpandEnvTemplateOrFail(release.Namespace, nil)
					if err != nil {
						return []string{}, fmt.Errorf("cannot parse the release namespace template: %w", err)
					}
					namespaces = append(namespaces, templatedNamespace)
				}
			}
		}
	}
	return namespaces, nil
}
