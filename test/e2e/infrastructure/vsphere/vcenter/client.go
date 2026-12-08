// Copyright (c) 2020 VMware, Inc. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package vcenter

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/antchfx/htmlquery"
	. "github.com/onsi/gomega"
	vapirest "github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
)

const (
	h5LoginURLFormat  = "https://%s/ui/login"
	ssoLoginURLFormat = "https://%s/ui/saml/websso/sso"

	vimClientRetryAttempts = 5
	vimClientRetryDelay    = 5 * time.Second

	castleAuthorizationKey    = "CastleAuthorization"
	castleAuthorizationFormat = "Basic %s"
	samlResponseKey           = "SAMLResponse"
	relayStateKey             = "RelayState"
)

// NewVimClientFromKubeConfig uses a kubeconfig pointed at a supervisor cluster context with an
//
//	administrator user to determine the vCenter instance and setup an authenticated vim client.
func NewVimClientFromKubeconfig(ctx context.Context, path string) *vim25.Client {
	return NewVimClientFromKubeconfigFile(ctx, path)
}

func NewVimClientFromKubeconfigFile(ctx context.Context, path string) *vim25.Client {
	vCenterHostname := GetVCPNIDFromKubeconfigFile(ctx, path)
	Expect(vCenterHostname).NotTo(Equal(""), "Unable to determine VC PNID")

	// TODO (GCM-3023) Figure out how to get these from E2E test config.
	//  Hardcoding is a short term fix until then.
	vCenterAdminUser := testbed.AdminUsername
	vCenterAdminPassword := testbed.AdminPassword

	vimClient, err := NewVimClient(vCenterHostname, vCenterAdminUser, vCenterAdminPassword)
	Expect(err).NotTo(HaveOccurred())

	return vimClient
}

// Constructs a new vim client authenticated with the given user credentials.
func NewVimClient(vCenterHost string, username string, password string) (*vim25.Client, error) {
	clientURL := url.URL{
		Scheme: "https",
		Host:   vCenterHost,
		Path:   "sdk",
	}
	ctx := context.Background()
	sc := soap.NewClient(&clientURL, true)

	// vCenter can transiently drop the connection (e.g. "Post /sdk: EOF")
	// while it is busy. Retry such errors, including the initial service
	// content request and the login, so a blip does not fail the whole spec.
	// SOAP faults, such as an invalid login, are returned unchanged so we do
	// not hammer vCenter with bad credentials and lock out the account.
	rt := vim25.Retry(sc, retryTransientVimError, vimClientRetryAttempts)

	client, err := vim25.NewClient(ctx, rt)
	if err != nil {
		return nil, err
	}

	loginRequest := types.Login{
		This:     *client.ServiceContent.SessionManager,
		UserName: username,
		Password: password,
	}

	_, err = methods.Login(ctx, rt, &loginRequest)
	if err != nil {
		return nil, err
	}

	return client, nil
}

// retryTransientVimError retries temporary network errors as well as io.EOF
// and io.ErrUnexpectedEOF, which vCenter connections can return when the
// connection is dropped mid-call.
func retryTransientVimError(err error) (bool, time.Duration) {
	if retry, _ := vim25.RetryTemporaryNetworkError(err); retry ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {

		return true, vimClientRetryDelay
	}

	return false, 0
}

// LogoutVimClient sends a logout request using the given client.
func LogoutVimClient(client *vim25.Client) {
	if client == nil || client.RoundTripper == nil {
		return
	}

	logoutRequest := types.Logout{
		This: *client.ServiceContent.SessionManager,
	}
	_, err := methods.Logout(context.Background(), client.RoundTripper, &logoutRequest)
	Expect(err).NotTo(HaveOccurred())
}

// GetH5SessionCookie gets the session cookie by logging into the H5 client with given user credentials.
// For further H5 requests, attach this session cookie in order to authenticate.
func GetH5SessionCookie(client *http.Client, hostname, username, password string) *http.Cookie {
	// 1. Starts the login process in the H5 Client. Returns a correctly formed redirection link to the WebSSO
	// that contains the required URL parameters such as SAMLRequest, signature and signature algorithm.
	redirectToSso := getWebSsoLocation(client, hostname)

	// 2. Login in the Web SSO with the supplied username and password. Returns a SAMLResponse that packs the
	// SAML token issued from the SSO and also the RelayState.
	// Note: The step of retrieving the HTML that is needed for rendering the Login Page is skipped.
	samlResponse, relayState := loginToWebSso(client, redirectToSso, username, password)

	// 3. Finish the login process by passing the returned SAMLResponse and RelayState back to the H5 Client.
	cookie := loginByTokenToH5(client, hostname, relayState, samlResponse)

	return cookie
}

// postForm is http.Client.PostForm with a context.
func postForm(client *http.Client, u string, data url.Values) (*http.Response, error) {
	req, err := http.NewRequestWithContext(
		context.Background(), http.MethodPost, u, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return client.Do(req)
}

func getWebSsoLocation(client *http.Client, hostname string) string {
	req, err := http.NewRequestWithContext(
		context.Background(), http.MethodGet, fmt.Sprintf(h5LoginURLFormat, hostname), nil)
	Expect(err).NotTo(HaveOccurred())
	resp, err := client.Do(req)
	Expect(err).NotTo(HaveOccurred())

	defer func() { _ = resp.Body.Close() }()

	return resp.Request.URL.String()
}

func loginToWebSso(client *http.Client, location, username, password string) (string, string) {
	auth := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	resp, err := postForm(client, location, url.Values{castleAuthorizationKey: {fmt.Sprintf(castleAuthorizationFormat, auth)}})
	Expect(err).NotTo(HaveOccurred())

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())

	doc, err := htmlquery.Parse(strings.NewReader(string(body)))
	Expect(err).NotTo(HaveOccurred())

	samlResponseNode := htmlquery.FindOne(doc, "/html/body/form/input[@name=\"SAMLResponse\"]")
	relayStateNode := htmlquery.FindOne(doc, "/html/body/form/input[@name=\"RelayState\"]")

	return htmlquery.SelectAttr(samlResponseNode, "value"), htmlquery.SelectAttr(relayStateNode, "value")
}

func loginByTokenToH5(client *http.Client, hostname, relayState, samlResponse string) *http.Cookie {
	resp, err := postForm(client, fmt.Sprintf(ssoLoginURLFormat, hostname), url.Values{samlResponseKey: {samlResponse}, relayStateKey: {relayState}})
	Expect(err).NotTo(HaveOccurred())

	defer func() { _ = resp.Body.Close() }()

	cookie := strings.Split(resp.Request.Response.Header.Get("Set-Cookie"), ";")

	return &http.Cookie{
		Name:  strings.Split(cookie[0], "=")[0],
		Value: strings.Split(cookie[0], "=")[1],
		Path:  strings.Split(cookie[1], "=")[1],
	}
}

// Constructs a new rest client authenticated with the given user credentials.
func NewRestClient(ctx context.Context, c *vim25.Client, userName string, password string) (*vapirest.Client, error) {
	restClient := vapirest.NewClient(c)
	userInfo := url.UserPassword(userName, password)
	err := restClient.Login(ctx, userInfo)

	return restClient, err
}
