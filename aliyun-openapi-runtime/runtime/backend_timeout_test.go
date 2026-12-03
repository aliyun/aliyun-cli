package runtime

import (
	"testing"
	"time"

	"github.com/aliyun/aliyun-openapi-runtime/meta"
	credentialsv2 "github.com/aliyun/credentials-go/credentials"
)

func TestPrepareCallBackendTimeoutPrecedence(t *testing.T) {
	credential := pricingTestCredential{model: &credentialsv2.CredentialModel{
		AccessKeyId: stringPointer("ak"), AccessKeySecret: stringPointer("secret"),
	}}
	for _, tc := range []struct {
		name                  string
		metadata              int64
		read, connect         time.Duration
		sse                   bool
		wantRead, wantConnect int
		wantStream            bool
	}{
		{name: "metadata-over-default", metadata: 57000, wantRead: 57000, wantConnect: 5000},
		{name: "metadata-long", metadata: 62000, wantRead: 62000, wantConnect: 5000},
		{name: "metadata-short", metadata: 12001, wantRead: 12001, wantConnect: 5000},
		{name: "explicit-read-beats-metadata", metadata: 57000, read: 2 * time.Second, wantRead: 2000, wantConnect: 5000},
		{name: "explicit-read-long", metadata: 62000, read: 120 * time.Second, wantRead: 120000, wantConnect: 5000},
		{name: "explicit-connect", connect: 2 * time.Second, wantRead: 10000, wantConnect: 2000},
		{name: "explicit-both", read: 30 * time.Second, connect: 3 * time.Second, wantRead: 30000, wantConnect: 3000},
		{name: "defaults", wantRead: 10000, wantConnect: 5000},
		{name: "empty-metadata-uses-default", metadata: -1, wantRead: 10000, wantConnect: 5000},
		// SSE keeps connect + header-wait defaults, ignores metadata for the
		// header wait, honours explicit values, and installs a no-total-deadline
		// streaming client.
		{name: "sse-uses-defaults", metadata: 57000, sse: true, wantRead: 10000, wantConnect: 5000, wantStream: true},
		{name: "sse-ignores-metadata", metadata: 62000, sse: true, wantRead: 10000, wantConnect: 5000, wantStream: true},
		{name: "sse-keeps-explicit-read", metadata: 57000, read: 2 * time.Second, sse: true, wantRead: 2000, wantConnect: 5000, wantStream: true},
		{name: "sse-keeps-explicit-connect", connect: 3 * time.Second, sse: true, wantRead: 10000, wantConnect: 3000, wantStream: true},
		{name: "sse-keeps-explicit-both", read: 30 * time.Second, connect: 3 * time.Second, sse: true, wantRead: 30000, wantConnect: 3000, wantStream: true},
	} {
		call, err := prepareCall(&ExecContext{Credential: credential, ReadTimeout: tc.read, ConnectTimeout: tc.connect,
			API: &meta.API{ProductCode: "ecs", TimeoutMS: tc.metadata, IsSSE: tc.sse}},
			&AssembledRequest{Endpoint: "example.com", Protocol: "HTTPS", Action: "CreateInstance", Method: "POST"})
		if err != nil {
			t.Fatal(err)
		}
		gotRead, gotConnect := 0, 0
		if call.client.ReadTimeout != nil {
			gotRead = *call.client.ReadTimeout
		}
		if call.client.ConnectTimeout != nil {
			gotConnect = *call.client.ConnectTimeout
		}
		if gotRead != tc.wantRead || gotConnect != tc.wantConnect {
			t.Errorf("%s: got read=%d connect=%d, want read=%d connect=%d",
				tc.name, gotRead, gotConnect, tc.wantRead, tc.wantConnect)
		}
		if gotStream := call.client.HttpClient != nil; gotStream != tc.wantStream {
			t.Errorf("%s: stream client=%v, want %v", tc.name, gotStream, tc.wantStream)
		}
	}
}
