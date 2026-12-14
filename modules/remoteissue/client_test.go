// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package remoteissue

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"forgejo.org/modules/setting"
	"forgejo.org/modules/test"
	"forgejo.org/modules/util"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestParse(t *testing.T) {
	defer test.MockVariableValue(&setting.RemoteIssueReferences.ForgejoHosts, []string{"codeberg.org", "forge.example"})()
	defer test.MockVariableValue(&setting.RemoteIssueReferences.GiteaHosts, []string{"gitea.example"})()
	defer test.MockVariableValue(&setting.RemoteIssueReferences.GitlabHosts, []string{"gitlab.com"})()
	for _, tc := range []struct {
		url, canonical, endpoint string
		pull                     bool
	}{
		{"https://GITHUB.COM:443/a/b/issues/12#comment", "https://github.com/a/b/issues/12", "https://api.github.com/repos/a/b/issues/12", false},
		{"https://github.com/a/b/pull/12", "https://github.com/a/b/pull/12", "https://api.github.com/repos/a/b/pulls/12", true},
		{"http://codeberg.org/a/b/pulls/2", "http://codeberg.org/a/b/pulls/2", "http://codeberg.org/api/v1/repos/a/b/pulls/2", true},
		{"https://forge.example/a/b/issues/1", "https://forge.example/a/b/issues/1", "https://forge.example/api/v1/repos/a/b/issues/1", false},
		{"https://gitea.example/a/b/pulls/4", "https://gitea.example/a/b/pulls/4", "https://gitea.example/api/v1/repos/a/b/pulls/4", true},
		{"https://gitlab.com/a/sub/b/-/merge_requests/3", "https://gitlab.com/a/sub/b/-/merge_requests/3", "https://gitlab.com/api/v4/projects/a%2Fsub%2Fb/merge_requests/3", true},
		{"https://gitlab.com/a/b/-/issues/3", "https://gitlab.com/a/b/-/issues/3", "https://gitlab.com/api/v4/projects/a%2Fb/issues/3", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			ref, err := Parse(tc.url)
			require.NoError(t, err)
			assert.Equal(t, tc.canonical, ref.URL)
			assert.Equal(t, tc.endpoint, ref.APIURL)
			assert.Equal(t, tc.pull, ref.IsPull)
		})
	}
	for _, raw := range []string{
		"", "/a/b/issues/1", "ftp://github.com/a/b/issues/1",
		"https://unknown.example/a/b/issues/1", "https://github.com.evil/a/b/issues/1",
		"https://user:secret@github.com/a/b/issues/1", "https://github.com:8080/a/b/issues/1",
		"https://github.com/a/b/issues/0", "https://github.com/a/b/issues/-1", "https://github.com/a/b/issues/01",
		"https://github.com/a/b/issues/9223372036854775808", "https://github.com/a/b/issues/1/extra",
		"https://github.com/a/b/issues/1?url=secret", "https://github.com/a/../issues/1",
		"https://github.com/a%2fb/c/issues/1", "https://github.com/a/%2e%2e/issues/1",
		"https://127.0.0.1/a/b/issues/1", "https://[::1]/a/b/issues/1",
		"https://github.com/a/b/issues/" + strings.Repeat("1", 2048),
	} {
		t.Run(raw, func(t *testing.T) {
			_, err := Parse(raw)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
		})
	}
}

func TestFetch(t *testing.T) {
	for _, tc := range []struct {
		url, body, state string
	}{
		{"https://github.com/a/b/issues/1", `{"title":"A <title>","state":"open"}`, "open"},
		{"https://github.com/a/b/pull/1", `{"title":"A <title>","state":"closed","merged":true}`, "merged"},
		{"https://codeberg.org/a/b/pulls/1", `{"title":"A <title>","state":"closed","merged":false}`, "closed"},
		{"https://codeberg.org/a/b/pulls/1", `{"title":"A <title>","state":"closed","merged":true}`, "merged"},
		{"https://gitlab.com/a/b/-/issues/1", `{"title":"A <title>","state":"opened"}`, "open"},
		{"https://gitlab.com/a/b/-/merge_requests/1", `{"title":"A <title>","state":"merged"}`, "merged"},
	} {
		t.Run(tc.url+tc.state, func(t *testing.T) {
			client := NewClient()
			client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				assert.Empty(t, req.Header.Get("Authorization"))
				assert.Empty(t, req.Header.Get("Cookie"))
				_, deadline := req.Context().Deadline()
				assert.True(t, deadline)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})
			ref, err := client.Fetch(t.Context(), tc.url)
			require.NoError(t, err)
			assert.Equal(t, "A <title>", ref.Title)
			assert.Equal(t, tc.state, ref.State)
			_, err = client.Fetch(t.Context(), tc.url)
			require.ErrorIs(t, err, ErrRateLimited)
		})
	}
}

func TestFetchErrors(t *testing.T) {
	for _, body := range []string{`invalid`, `{}`, `{"title":"x","state":"unknown"}`, `{"title":"x","state":"merged"}`, `{"title":"x","state":"open"} garbage`, strings.Repeat("x", maxResponseSize+1)} {
		client := NewClient()
		client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})
		_, err := client.Fetch(t.Context(), "https://github.com/a/b/issues/1")
		require.Error(t, err)
	}
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError, http.StatusFound, http.StatusTooManyRequests, http.StatusForbidden} {
		client := NewClient()
		client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{"Retry-After": {"3600"}, "Location": {"http://127.0.0.1/secret"}}}, nil
		})
		_, err := client.Fetch(t.Context(), "https://github.com/a/b/issues/1")
		require.Error(t, err)
	}
}

func TestRejectRedirects(t *testing.T) {
	client := NewClient()
	calls := 0
	client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"http://127.0.0.1/secret"}}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})
	_, err := client.Fetch(t.Context(), "https://github.com/a/b/issues/1")
	require.Error(t, err)
	assert.Equal(t, 1, calls)
}

func TestRejectPrivateAddresses(t *testing.T) {
	client := NewClient()
	transport := client.httpClient.Transport.(*http.Transport)
	assert.Nil(t, transport.Proxy)
	for _, address := range []string{"127.0.0.1:80", "[::1]:80", "10.1.1.1:80", "192.168.1.1:80", "169.254.169.254:80", "100.64.0.1:80", "[fc00::1]:80", "0.0.0.0:80"} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		conn, err := transport.DialContext(ctx, "tcp", address)
		cancel()
		require.Error(t, err)
		assert.Nil(t, conn)
		assert.False(t, errors.Is(err, context.DeadlineExceeded), "must reject before connecting: %s", address)
	}
}
