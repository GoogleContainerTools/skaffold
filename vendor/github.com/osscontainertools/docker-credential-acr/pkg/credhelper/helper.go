/*
Copyright © 2020 Chris Mellard chris.mellard@icloud.com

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
package credhelper

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/Azure/go-autorest/autorest/azure/auth"
	"github.com/docker/docker-credential-helpers/credentials"
	"github.com/osscontainertools/docker-credential-acr/internal/config"
	"github.com/osscontainertools/docker-credential-acr/pkg/registry"
	"github.com/osscontainertools/docker-credential-acr/pkg/token"
)

var acrRE = regexp.MustCompile(`^.*\.azurecr\.io$|^.*\.azurecr\.cn$|^.*\.azurecr\.de$|^.*\.azurecr\.us$`)
var strictHostCheck = config.EnvBool("FF_DOCKER_ACR_STRICT_HOST_CHECK", true)
var skipMCR = config.EnvBool("FF_DOCKER_ACR_SKIP_MCR", false)

const (
	mcrHostname    = "mcr.microsoft.com"
	tokenUsername  = "<token>"
	defaultTimeOut = 30 * time.Second
)

type ACRCredHelper struct {
}

func NewACRCredentialsHelper() credentials.Helper {
	return &ACRCredHelper{}
}

func (a ACRCredHelper) Add(_ *credentials.Credentials) error {
	return errors.New("list is unimplemented")
}

func (a ACRCredHelper) Delete(_ string) error {
	return errors.New("list is unimplemented")
}

func parseACRRegistry(input string, strict bool) (string, bool) {
	serverURL, err := url.Parse("https://" + input)
	if err != nil {
		return "", false
	}
	if strict && serverURL.Host != input {
		return "", false
	}
	if serverURL.Hostname() == mcrHostname && !skipMCR {
		return serverURL.Host, true
	}
	matches := acrRE.FindStringSubmatch(serverURL.Hostname())
	return serverURL.Host, len(matches) != 0
}

func (a ACRCredHelper) Get(serverURL string) (string, string, error) {
	host, ok := parseACRRegistry(serverURL, strictHostCheck)
	switch {
	case !ok && skipMCR:
		return "", "", credentials.NewErrCredentialsNotFound()
	case !ok:
		return "", "", errors.New("serverURL does not refer to Azure Container Registry")
	}

	if config.EnvBool("FF_DOCKER_ACR_AZIDENTITY", true) {
		return getViaAzidentity(host)
	} else {
		return getViaServicePrincipal(host)
	}
}

func getViaServicePrincipal(host string) (string, string, error) {
	spToken, settings, err := token.GetServicePrincipalTokenFromEnvironment()
	if err != nil {
		return "", "", fmt.Errorf("failed to acquire sp token %w", err)
	}
	refreshToken, err := registry.GetRegistryRefreshTokenFromAADExchange(host, spToken, settings.Values[auth.TenantID])
	if err != nil {
		return "", "", fmt.Errorf("failed to acquire refresh token %w", err)
	}
	return tokenUsername, refreshToken, nil
}

func getViaAzidentity(host string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultTimeOut)
	defer cancel()

	accessToken, tenantID, err := token.GetAccessToken(ctx)
	if err != nil {
		return "", "", fmt.Errorf("failed to acquire sp token %w", err)
	}
	refreshToken, err := registry.GetRefreshToken(ctx, host, tenantID, accessToken)
	if err != nil {
		return "", "", fmt.Errorf("failed to acquire refresh token %w", err)
	}
	return tokenUsername, refreshToken, nil
}

func (a ACRCredHelper) List() (map[string]string, error) {
	return nil, errors.New("list is unimplemented")
}
