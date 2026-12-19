// Copyright (c) 2009-present, Alibaba Cloud All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package config

import (
	credentialsv2 "github.com/aliyun/credentials-go/credentials"
)

// codedCredential forwards every call to the wrapped credential and only adds a
// reason code when the deferred provider fetch (STS, OIDC token file, ECS
// metadata, ...) fails. The credential is not fetched eagerly, so the fetch
// timing and the success-path value stay unchanged.
type codedCredential struct {
	inner credentialsv2.Credential
}

// WrapCredentialFetch makes provider fetch failures carry
// CREDENTIAL_FETCH_FAILED while leaving successful retrievals transparent.
func WrapCredentialFetch(cred credentialsv2.Credential) credentialsv2.Credential {
	if cred == nil {
		return nil
	}
	if _, ok := cred.(*codedCredential); ok {
		return cred
	}
	return &codedCredential{inner: cred}
}

func (c *codedCredential) GetAccessKeyId() (*string, error) {
	v, err := c.inner.GetAccessKeyId()
	return v, credentialFetchError(err)
}

func (c *codedCredential) GetAccessKeySecret() (*string, error) {
	v, err := c.inner.GetAccessKeySecret()
	return v, credentialFetchError(err)
}

func (c *codedCredential) GetSecurityToken() (*string, error) {
	v, err := c.inner.GetSecurityToken()
	return v, credentialFetchError(err)
}

func (c *codedCredential) GetBearerToken() *string {
	return c.inner.GetBearerToken()
}

func (c *codedCredential) GetType() *string {
	return c.inner.GetType()
}

func (c *codedCredential) GetCredential() (*credentialsv2.CredentialModel, error) {
	model, err := c.inner.GetCredential()
	if err != nil {
		return nil, credentialFetchError(err)
	}
	return model, nil
}

func credentialFetchError(err error) error {
	if err == nil || hasLocalErrorCode(err) {
		return err
	}
	return withCode(codeCredentialFetchFailed, err)
}
