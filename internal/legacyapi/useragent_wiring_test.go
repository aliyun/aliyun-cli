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

package legacyapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUserAgentBlockPerRequest(t *testing.T) {
	c, r := fixture(t)
	c.AppendUserAgentToken("Aliyun-CLI/3.5.1")
	var seen int
	c.SetUserAgentBlock(func() string {
		seen++
		return "acua/1.0.0 (c=3.5.1;r=i;amcp=y)"
	})

	c.SetTransport(roundTrip(func(h *http.Request) (*http.Response, error) {
		ua := h.UserAgent()
		require.Contains(t, ua, "Aliyun-CLI/3.5.1")
		require.Contains(t, ua, "acua/1.0.0 (")
		require.Contains(t, ua, ";amcp=y")
		require.NotContains(t, ua, "invid=")
		require.NotContains(t, ua, "Extra/")
		return reply(200, ""), nil
	}))
	_, err := c.Send(r)
	require.NoError(t, err)
	// Automatic retries re-read the block; it stays identical for one process.
	_, err = c.Send(r)
	require.NoError(t, err)
	require.Equal(t, 2, seen)
}

func TestUserAgentBlockWithoutBuilderKeepsExtraSegment(t *testing.T) {
	c, r := fixture(t)
	c.ExtraUserAgent = "team/blue"
	c.SetTransport(roundTrip(func(h *http.Request) (*http.Response, error) {
		require.Contains(t, h.UserAgent(), "Extra/team/blue")
		return reply(200, ""), nil
	}))
	_, err := c.Send(r)
	require.NoError(t, err)
}
