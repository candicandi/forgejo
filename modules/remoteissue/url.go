// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package remoteissue

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"forgejo.org/modules/setting"
	"forgejo.org/modules/util"
)

// Reference describes an anonymously readable issue on a known forge.
type Reference struct {
	URL    string
	APIURL string
	IsPull bool
	Title  string
	State  string
	gitlab bool
}

// Parse validates a remote issue URL without making a network request.
func Parse(rawURL string) (*Reference, error) {
	invalid := util.NewInvalidArgumentErrorf("invalid remote issue URL")
	if len(rawURL) > 2048 {
		return nil, invalid
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Opaque != "" {
		return nil, invalid
	}
	u.Host = strings.ToLower(u.Host)
	if u.Port() == "443" && u.Scheme == "https" || u.Port() == "80" && u.Scheme == "http" {
		u.Host = u.Hostname()
	}
	u.Fragment, u.RawFragment = "", ""
	if u.EscapedPath() != u.Path || strings.ContainsAny(u.Path, "\\\x00\r\n") {
		return nil, invalid
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, invalid
		}
	}
	if len(parts) < 4 {
		return nil, invalid
	}
	number := parts[len(parts)-1]
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != number {
		return nil, invalid
	}
	ref := &Reference{URL: u.String()}
	origin := u.Scheme + "://" + u.Host
	switch {
	case slices.Contains(setting.RemoteIssueReferences.GitlabHosts, u.Host):
		if len(parts) < 5 || parts[len(parts)-3] != "-" {
			return nil, invalid
		}
		kind := parts[len(parts)-2]
		if kind != "issues" && kind != "merge_requests" {
			return nil, invalid
		}
		ref.gitlab = true
		ref.IsPull = kind == "merge_requests"
		project := url.PathEscape(strings.Join(parts[:len(parts)-3], "/"))
		ref.APIURL = origin + "/api/v4/projects/" + project + "/" + kind + "/" + number
	case u.Host == "github.com", slices.Contains(setting.RemoteIssueReferences.ForgejoHosts, u.Host), slices.Contains(setting.RemoteIssueReferences.GiteaHosts, u.Host):
		if len(parts) != 4 {
			return nil, invalid
		}
		kind := parts[2]
		pullKind := "pulls"
		if u.Host == "github.com" {
			pullKind = "pull"
			origin = "https://api.github.com"
		}
		if kind != "issues" && kind != pullKind {
			return nil, invalid
		}
		ref.IsPull = kind == pullKind
		if ref.IsPull {
			kind = "pulls"
		}
		prefix := "/api/v1"
		if u.Host == "github.com" {
			prefix = ""
		}
		ref.APIURL = origin + prefix + "/repos/" + parts[0] + "/" + parts[1] + "/" + kind + "/" + number
	default:
		return nil, invalid
	}
	return ref, nil
}
