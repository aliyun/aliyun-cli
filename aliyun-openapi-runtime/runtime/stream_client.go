package runtime

import (
	"net/http"

	"github.com/alibabacloud-go/tea/dara"
)

// streamHTTPClient is a dara.HttpClient that reuses the transport built by the
// SDK (proxy, TLS, dial timeout, ResponseHeaderTimeout) but installs no overall
// request deadline. This keeps connect and response-header-wait protection
// while allowing a streamed body to run past the read timeout without being
// cut off, matching the camel-case SDK v1 streamCall behaviour.
type streamHTTPClient struct{}

var _ dara.HttpClient = (*streamHTTPClient)(nil)

func newStreamHTTPClient() *streamHTTPClient { return &streamHTTPClient{} }

func (c *streamHTTPClient) Call(request *http.Request, transport *http.Transport) (*http.Response, error) {
	return (&http.Client{Transport: transport}).Do(request)
}
