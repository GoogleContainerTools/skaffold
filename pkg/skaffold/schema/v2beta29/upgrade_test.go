/*
Copyright 2020 The Skaffold Authors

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

package v2beta29

import (
	"strings"
	"testing"

	next "github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/schema/v3alpha1"
	"github.com/GoogleContainerTools/skaffold/v2/pkg/skaffold/yaml"
	"github.com/GoogleContainerTools/skaffold/v2/testutil"
)

func TestUpgrade(t *testing.T) {
	yaml := `apiVersion: skaffold/v2beta29
kind: Config
build:
  artifacts:
  - image: gcr.io/k8s-skaffold/skaffold-example
    docker:
      dockerfile: path/to/Dockerfile
      secrets:
      - id: id
        src: /file.txt
  - image: gcr.io/k8s-skaffold/bazel
    bazel:
      target: //mytarget
  - image: gcr.io/k8s-skaffold/jib-maven
    jib:
      args: ['-v', '--activate-profiles', 'prof']
      project: dir
  - image: gcr.io/k8s-skaffold/jib-gradle
    jib:
      args: ['-v']
  - image: gcr.io/k8s-skaffold/buildpacks
    buildpacks:
      builder: gcr.io/buildpacks/builder:v1
    sync:
      auto: true
  - image: ko://github.com/GoogleContainerTools/skaffold/cmd/skaffold
    ko: {}
    platforms: ['linux/arm64', 'linux/amd64']
  - image: gcr.io/k8s-skaffold/leeroy-app
    context: leeroy-web
  googleCloudBuild:
    projectId: test-project
test:
  - image: gcr.io/k8s-skaffold/skaffold-example
    structureTests:
     - ./test/*
deploy:
  kubectl:
    manifests:
    - k8s-*
  kustomize:
    paths:
    - kustomization-main
  helm:
    releases:
      - name: skaffold-helm
        chartPath: charts
portForward:
  - resourceType: deployment
    resourceName: leeroy-app
    port: 8080
    localPort: 9001
profiles:
  - name: test profile
    build:
      artifacts:
      - image: gcr.io/k8s-skaffold/skaffold-example
        kaniko:
          cache: {}
      cluster:
        pullSecretName: e2esecret
        pullSecretPath: secret.json
        namespace: default
    test:
     - image: gcr.io/k8s-skaffold/skaffold-example
       structureTests:
         - ./test/*
    deploy:
      kubectl:
        manifests:
        - k8s-*
      kustomize:
        paths:
        - kustomization-test
  - name: test local
    build:
      artifacts:
      - image: gcr.io/k8s-skaffold/skaffold-example
        docker:
          dockerfile: path/to/Dockerfile
      local:
        push: false
    deploy:
      kubectl:
        manifests:
        - k8s-*
      kustomize: {}
`
	expected := `apiVersion: skaffold/v3alpha1
kind: Config
build:
  artifacts:
  - image: gcr.io/k8s-skaffold/skaffold-example
    docker:
      dockerfile: path/to/Dockerfile
      secrets:
      - id: id
        src: /file.txt
  - image: gcr.io/k8s-skaffold/bazel
    bazel:
      target: //mytarget
  - image: gcr.io/k8s-skaffold/jib-maven
    jib:
      args: ['-v', '--activate-profiles', 'prof']
      project: dir
  - image: gcr.io/k8s-skaffold/jib-gradle
    jib:
      args: ['-v']
  - image: gcr.io/k8s-skaffold/buildpacks
    buildpacks:
      builder: gcr.io/buildpacks/builder:v1
    sync:
      auto: true
  - image: ko://github.com/GoogleContainerTools/skaffold/cmd/skaffold
    ko: {}
    platforms: ['linux/arm64', 'linux/amd64']
  - image: gcr.io/k8s-skaffold/leeroy-app
    context: leeroy-web
  googleCloudBuild:
    projectId: test-project
test:
  - image: gcr.io/k8s-skaffold/skaffold-example
    structureTests:
     - ./test/*
manifests:
  rawYaml:
    - k8s-*
  kustomize:
    paths:
    - kustomization-main
  helm:
    releases:
      - name: skaffold-helm
        chartPath: charts
deploy:
  kubectl: {}
  helm:
    releases:
    - name: skaffold-helm
      chartPath: charts
portForward:
  - resourceType: deployment
    resourceName: leeroy-app
    port: 8080
    localPort: 9001
profiles:
  - name: test profile
    build:
      artifacts:
      - image: gcr.io/k8s-skaffold/skaffold-example
        kaniko:
          cache: {}
      cluster:
        pullSecretName: e2esecret
        pullSecretPath: secret.json
        namespace: default
    test:
     - image: gcr.io/k8s-skaffold/skaffold-example
       structureTests:
         - ./test/*
    manifests:
      rawYaml:
      - k8s-*
      kustomize:
        paths:
        - kustomization-test
    deploy:
      kubectl: {}
  - name: test local
    build:
      artifacts:
      - image: gcr.io/k8s-skaffold/skaffold-example
        docker:
          dockerfile: path/to/Dockerfile
      local:
        push: false
    manifests:
      rawYaml:
      - k8s-*
      kustomize:
        paths:
        - "."
    deploy:
      kubectl: {}
`
	verifyUpgrade(t, yaml, expected)
}

func verifyUpgrade(t *testing.T, input, output string) {
	config := NewSkaffoldConfig()
	err := yaml.UnmarshalStrict([]byte(input), config)
	testutil.CheckErrorAndDeepEqual(t, false, err, Version, config.GetVersion())

	upgraded, err := config.Upgrade()
	testutil.CheckError(t, false, err)

	expected := next.NewSkaffoldConfig()
	err = yaml.UnmarshalStrict([]byte(output), expected)

	testutil.CheckErrorAndDeepEqual(t, false, err, expected, upgraded)
}

func TestUpgradePatches(t *testing.T) {
	yaml := `apiVersion: skaffold/v2beta29
kind: Config
build:
  artifacts:
  - image: skaffold-debug-java
    context: java
deploy:
  kubectl:
    manifests:
    - java/k8s/web.yaml
  helm:
   releases:
   - name: test
profiles:
- name: kustomize
  patches:
  - op: remove
    path: /deploy/kubectl/manifests
  - op: remove
    path: /deploy/kubectl/manifests/0
  - op: remove
    path: /deploy/helm
  deploy:
    kustomize: {}
`
	expected := `apiVersion: skaffold/v3alpha1
kind: Config
build:
  artifacts:
  - image: skaffold-debug-java
    context: java
manifests:
  rawYaml:
    - java/k8s/web.yaml
  helm:
   releases:
   - name: test
deploy:
  kubectl: {}
  helm:
    releases:
    - name: test
profiles:
- name: kustomize
  patches:
  - op: remove
    path: /manifests/rawYaml
  - op: remove
    path: /manifests/rawYaml/0
  - op: remove
    path: /manifests/helm
  - op: remove
    path: /deploy/helm
  manifests:
    kustomize:
      paths:
      - "."
  deploy:
    kubectl: {}
`
	verifyUpgrade(t, yaml, expected)
}

func TestUpgradeArtifactOverrideProfilePatches(t *testing.T) {
	const prefix = `apiVersion: skaffold/v2beta29
kind: Config
build:
  artifacts: [{image: app}, {image: web}]
deploy:
  helm:
    releases:
      - name: r
        chartPath: chart
        artifactOverrides: {image: app}
`
	const remove = `profiles:
  - name: p
    patches:
      - op: remove
        path: /deploy/helm/releases/0/artifactOverrides/image
`
	const replace = `profiles:
  - name: p
    patches:
      - op: replace
        path: /deploy/helm/releases/0/artifactOverrides/image
        value: web
`
	tests := []struct {
		name, input                 string
		wantOp, wantPath, wantValue string
	}{
		{"remove without value", prefix + remove, "remove", "/manifests/helm/releases/0/setValueTemplates/image", ""},
		{"unrelated empty helm profile", prefix + replace + `  - name: q
    deploy:
      helm:
        releases: []
`, "replace", "/manifests/helm/releases/0/setValueTemplates/image", "{{.IMAGE_FULLY_QUALIFIED_web}}"},
		{"no profile override", prefix + replace, "replace", "/manifests/helm/releases/0/setValueTemplates/image", "{{.IMAGE_FULLY_QUALIFIED_web}}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := NewSkaffoldConfig()
			if err := yaml.UnmarshalStrict([]byte(test.input), config); err != nil {
				t.Fatal(err)
			}
			upgraded, err := config.Upgrade()
			if err != nil {
				t.Fatalf("upgrade failed: %v", err)
			}
			patches := upgraded.(*next.SkaffoldConfig).Profiles[0].Patches
			if len(patches) != 1 {
				t.Fatalf("got %d patches, want 1: %#v", len(patches), patches)
			}
			p := patches[0]
			if p.Op != test.wantOp || p.Path != test.wantPath {
				t.Fatalf("got %s %s, want %s %s", p.Op, p.Path, test.wantOp, test.wantPath)
			}
			if test.wantValue == "" {
				if p.Value != nil {
					t.Fatalf("remove patch should have no value, got %#v", p.Value)
				}
			} else if p.Value == nil || p.Value.Node.Value() != test.wantValue {
				t.Fatalf("unexpected value: %#v", p.Value)
			}
		})
	}
}

func TestUpgradeArtifactOverridePatchOrderAndStrategy(t *testing.T) {
	const input = `apiVersion: skaffold/v2beta29
kind: Config
build:
  artifacts: [{image: app}, {image: web}]
deploy:
  helm:
    releases:
      - name: default
        chartPath: chart
        artifactOverrides: {image: app}
profiles:
  - name: inherited
    patches:
      - op: replace
        path: /deploy/helm/releases/0/artifactOverrides/image
        value: web
  - name: override
    deploy:
      helm:
        releases:
          - name: custom
            chartPath: chart
            artifactOverrides: {image: app}
            imageStrategy:
              helm:
                explicitRegistry: true
    patches:
      - op: remove
        path: /deploy/helm/releases/0/artifactOverrides/image
      - op: add
        path: /deploy/helm/releases/0/artifactOverrides/image
        value: web
      - op: replace
        path: /deploy/helm/releases/0/chartPath
        value: other
`
	config := NewSkaffoldConfig()
	if err := yaml.UnmarshalStrict([]byte(input), config); err != nil {
		t.Fatal(err)
	}
	upgraded, err := config.Upgrade()
	if err != nil {
		t.Fatal(err)
	}
	profiles := upgraded.(*next.SkaffoldConfig).Profiles
	const path = "/manifests/helm/releases/0/setValueTemplates/image"
	type expectedPatch struct{ op, path, value string }
	for i, test := range []struct {
		name    string
		patches []expectedPatch
	}{
		{"inherited", []expectedPatch{{"replace", path, "{{.IMAGE_FULLY_QUALIFIED_web}}"}}},
		{"override", []expectedPatch{
			{"remove", path + ".tag", ""},
			{"remove", path + ".registry", ""},
			{"remove", path + ".repository", ""},
			{"add", path + ".tag", "{{.IMAGE_TAG_web}}@{{.IMAGE_DIGEST_web}}"},
			{"add", path + ".registry", "{{.IMAGE_DOMAIN_web}}"},
			{"add", path + ".repository", "{{.IMAGE_REPO_NO_DOMAIN_web}}"},
			{"replace", "/manifests/helm/releases/0/chartPath", "other"},
			{"replace", "/deploy/helm/releases/0/chartPath", "other"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := profiles[i].Patches
			if len(got) != len(test.patches) {
				t.Fatalf("got %d patches, want %d", len(got), len(test.patches))
			}
			for j, w := range test.patches {
				p := got[j]
				if p.Op != w.op || p.Path != w.path {
					t.Fatalf("patch %d: got %s %s, want %s %s", j, p.Op, p.Path, w.op, w.path)
				}
				if w.value == "" {
					if p.Value != nil {
						t.Fatalf("patch %d: remove has a value", j)
					}
				} else if p.Value == nil || p.Value.Node.Value() != w.value {
					t.Fatalf("patch %d: want %q, got %#v", j, w.value, p.Value)
				}
			}
		})
	}
}

func TestUpgradeArtifactOverrideInvalidPatch(t *testing.T) {
	const input = `apiVersion: skaffold/v2beta29
kind: Config
deploy:
  helm:
    releases:
      - name: r
        chartPath: chart
        artifactOverrides: {image: app}
profiles:
  - name: invalid
    patches:
      - op: replace
        path: /deploy/helm/releases/1/artifactOverrides/image
        value: web
`
	config := NewSkaffoldConfig()
	if err := yaml.UnmarshalStrict([]byte(input), config); err != nil {
		t.Fatal(err)
	}
	_, err := config.Upgrade()
	if err == nil || !strings.Contains(err.Error(), `upgrading profile "invalid" Helm artifactOverrides: invalid release index`) {
		t.Fatalf("expected a profile-specific invalid release index error, got %v", err)
	}
}
