package builder

import (
	"github.com/google/go-containerregistry/pkg/name"

	"github.com/buildpacks/pack/internal/config"
)

// TrustedBuilders is a flat list of builder image names that are trusted by default.
// Tagless entries trust every tag in their repository; tagged entries require an exact match.
var TrustedBuilders = []string{
	"gcr.io/buildpacks/builder:google-22",
	"heroku/builder:26",
	"heroku/builder:24",
	"heroku/builder:22",
	"heroku/builder:20",
	"paketobuildpacks/builder-jammy-base",
	"paketobuildpacks/builder-jammy-full",
	"paketobuildpacks/builder-jammy-tiny",
	"paketobuildpacks/builder-jammy-buildpackless-static",
	"paketobuildpacks/ubuntu-noble-builder",
	"paketobuildpacks/ubuntu-resolute-builder",
	"paketobuildpacks/builder-ubi8-base",
	"paketobuildpacks/ubi-9-builder",
	"paketobuildpacks/ubi-10-builder",
}

// SuggestedBuilder contains display metadata for recommended builders.
type SuggestedBuilder struct {
	Vendor             string
	Image              string
	DefaultDescription string
}

// SuggestedBuilders is the list of builders shown by `builder suggest`.
var SuggestedBuilders = []SuggestedBuilder{
	{
		Vendor:             "Google",
		Image:              "gcr.io/buildpacks/builder:google-22",
		DefaultDescription: "Ubuntu 22.04 base image with buildpacks for .NET, Dart, Go, Java, Node.js, PHP, Python, and Ruby",
	},
	{
		Vendor:             "Heroku",
		Image:              "heroku/builder:26",
		DefaultDescription: "Ubuntu 26.04 AMD64+ARM64 base image with buildpacks for .NET, Go, Java, Node.js, PHP, Python, Ruby & Scala.",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/builder-jammy-base",
		DefaultDescription: "Ubuntu 22.04 Jammy Jellyfish AMD64 small base image with buildpacks for Java, Node.js, Golang, .NET Core, Python & Ruby",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/builder-jammy-full",
		DefaultDescription: "Ubuntu 22.04 Jammy Jellyfish AMD64 larger base image with buildpacks for Java, Node.js, Golang, .NET Core, Python, Ruby, & PHP",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/builder-jammy-tiny",
		DefaultDescription: "Ubuntu 22.04 Jammy Jellyfish AMD64 tiny base image (jammy build image, distroless run image) with buildpacks for Golang & Java",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/builder-jammy-buildpackless-static",
		DefaultDescription: "Ubuntu 22.04 Jammy Jellyfish AMD64 static base image (jammy build image, distroless run image) suitable for static binaries like Golang or Rust",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/ubuntu-noble-builder",
		DefaultDescription: "Ubuntu 24.04 Noble Numbat AMD64+ARM64 small base image with buildpacks for Java, Golang, Node.js, .NET Core, PHP, Python and Ruby",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/ubuntu-resolute-builder",
		DefaultDescription: "Ubuntu 26.04 AMD64+ARM64 Resolute Raccoon small base image with buildpacks for Java, Golang, Node.js, .NET Core, PHP and Ruby",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/builder-ubi8-base",
		DefaultDescription: "Universal Base Image (RHEL8) with buildpacks to build Node.js or Java runtimes. Support also the new extension feature (aka apply Dockerfile)",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/ubi-9-builder",
		DefaultDescription: "Universal Base Image (RHEL9) AMD64+ARM64 with buildpacks to build Node.js runtimes.",
	},
	{
		Vendor:             "Paketo Buildpacks",
		Image:              "paketobuildpacks/ubi-10-builder",
		DefaultDescription: "Universal Base Image (RHEL10) AMD64+ARM64 with buildpacks to build Node.js runtimes.",
	},
}

func IsKnownTrustedBuilder(builderName string) bool {
	builderReference, err := name.ParseReference(builderName, name.WithDefaultTag(""))
	if err != nil {
		return false
	}
	return matchesAnyKnownTrustedBuilder(builderReference)
}

func IsTrustedBuilder(cfg config.Config, builderName string) (bool, error) {
	builderReference, err := name.ParseReference(builderName, name.WithDefaultTag(""))
	if err != nil {
		return false, err
	}

	if matchesAnyKnownTrustedBuilder(builderReference) {
		return true, nil
	}

	for _, trustedBuilder := range cfg.TrustedBuilders {
		trustedBuilderReference, err := name.ParseReference(trustedBuilder.Name, name.WithDefaultTag(""))
		if err != nil {
			return false, err
		}
		if referencesMatch(builderReference, trustedBuilderReference) {
			return true, nil
		}
	}

	return false, nil
}

func matchesAnyKnownTrustedBuilder(builderReference name.Reference) bool {
	for _, trustedBuilderName := range TrustedBuilders {
		trustedBuilderReference, err := name.ParseReference(trustedBuilderName, name.WithDefaultTag(""))
		if err != nil {
			continue
		}
		if referencesMatch(builderReference, trustedBuilderReference) {
			return true
		}
	}
	return false
}

// referencesMatch reports whether builderReference is trusted by trustedBuilderReference.
// Tagless trusted entries match any tag in the same repository; tagged entries require an exact match.
// Both comparisons include the registry: RepositoryStr would drop it, which would trust the same
// repository path served by any registry, and trusting a builder puts registry credentials on its
// build image. Trusting a mirror therefore means naming it in full.
func referencesMatch(builderReference, trustedBuilderReference name.Reference) bool {
	if trustedBuilderReference.Identifier() != "" {
		return builderReference.Name() == trustedBuilderReference.Name()
	}
	return builderReference.Context().Name() == trustedBuilderReference.Context().Name()
}
