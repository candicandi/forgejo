// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package remoteissue

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"forgejo.org/modules/hostmatcher"
	"forgejo.org/modules/json"
)

const maxResponseSize = 1024 * 1024

// ErrRateLimited means that the local or upstream request limit has been reached.
var ErrRateLimited = errors.New("remote issue request rate limit reached")

// ErrUnavailable means that the remote issue could not be fetched.
var ErrUnavailable = errors.New("remote issue unavailable")

// Fetcher reads remote issue metadata.
type Fetcher interface {
	Fetch(context.Context, string) (*Reference, error)
}

// DefaultClient shares request limits between creation and scheduled updates.
var DefaultClient Fetcher = NewClient()

// Client reads public forge APIs without credentials or redirects.
type Client struct {
	httpClient *http.Client
	mu         sync.Mutex
	next       map[string]time.Time
}

// NewClient creates a client that can only connect to public addresses.
func NewClient() *Client {
	transport := &http.Transport{
		DialContext: hostmatcher.NewDialContext("remote issue references",
			hostmatcher.ParseHostMatchList("remote_issue_references", "external"), nil, nil),
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          10,
		MaxConnsPerHost:       2,
	}
	return &Client{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errors.New("remote issue API redirects are not allowed")
			},
		},
		next: make(map[string]time.Time),
	}
}

func (c *Client) reserve(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Before(c.next[host]) {
		return false
	}
	c.next[host] = now.Add(time.Minute)
	return true
}

func (c *Client) backoff(host string, header http.Header) {
	now := time.Now()
	until := now.Add(time.Hour)
	if seconds, err := strconv.ParseInt(header.Get("Retry-After"), 10, 64); err == nil && seconds >= 0 && seconds <= 86400 {
		until = now.Add(time.Duration(seconds) * time.Second)
	} else if date, err := http.ParseTime(header.Get("Retry-After")); err == nil {
		until = date
	} else if reset, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		until = time.Unix(min(reset, now.Add(24*time.Hour).Unix()), 0)
	}
	if until.After(now.Add(24 * time.Hour)) {
		until = now.Add(24 * time.Hour)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if until.After(c.next[host]) {
		c.next[host] = until
	}
}

// Fetch reads the canonical reference and its current title and state.
func (c *Client) Fetch(ctx context.Context, rawURL string) (*Reference, error) {
	ref, err := Parse(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(ref.APIURL)
	if err != nil {
		return nil, err
	}
	if !c.reserve(endpoint.Host) {
		return nil, ErrRateLimited
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref.APIURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Forgejo-Remote-Issue-References")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch remote issue: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0" {
		c.backoff(endpoint.Host, resp.Header)
		return nil, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote issue API returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("read remote issue: %w", err)
	}
	if len(body) > maxResponseSize {
		return nil, errors.New("remote issue response too large")
	}
	var data struct {
		Title       string `json:"title"`
		State       string `json:"state"`
		Merged      bool   `json:"merged"`
		PullRequest *struct {
			Merged   bool    `json:"merged"`
			MergedAt *string `json:"merged_at"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("decode remote issue: %w", err)
	}
	ref.Title, ref.State = strings.TrimSpace(data.Title), data.State
	if data.PullRequest != nil {
		ref.IsPull = true
		data.Merged = data.PullRequest.Merged || data.PullRequest.MergedAt != nil
	}
	if ref.gitlab && ref.State == "opened" {
		ref.State = "open"
	}
	if ref.IsPull && data.Merged {
		ref.State = "merged"
	}
	if ref.Title == "" || !utf8.ValidString(ref.Title) || utf8.RuneCountInString(ref.Title) > 1024 || (ref.State != "open" && ref.State != "closed" && (ref.State != "merged" || !ref.IsPull)) {
		return nil, errors.New("invalid remote issue title or state")
	}
	return ref, nil
}
