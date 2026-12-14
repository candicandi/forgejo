// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package remoteissue

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchTimeout(t *testing.T) {
	client := NewClient()
	client.httpClient.Timeout = 10 * time.Millisecond
	client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	_, err := client.Fetch(t.Context(), "https://github.com/a/b/issues/1")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestFetchUpstreamBackoff(t *testing.T) {
	for _, header := range []http.Header{
		{"Retry-After": {"3600"}},
		{"Retry-After": {time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)}},
		{"X-RateLimit-Reset": {"9223372036854775807"}},
	} {
		client := NewClient()
		client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Header: header, Body: io.NopCloser(strings.NewReader(""))}, nil
		})
		_, err := client.Fetch(t.Context(), "https://github.com/a/b/issues/1")
		require.ErrorIs(t, err, ErrRateLimited)
		assert.True(t, client.next["api.github.com"].After(time.Now().Add(59*time.Minute)))
		assert.True(t, client.next["api.github.com"].Before(time.Now().Add(25*time.Hour)))
	}
}
