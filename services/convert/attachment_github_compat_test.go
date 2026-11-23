// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package convert

import (
	"encoding/json"
	"testing"
	"time"

	repo_model "forgejo.org/models/repo"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/timeutil"
)

// miseGithubAsset mirrors the fields mise's `github:` backend requires on a
// release asset (crates/mise-util/src/github.rs, struct GithubAsset):
// `name`, `browser_download_url` and `url` are all mandatory there.
type miseGithubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	URL                string `json:"url"`
}

func setTestAppURL(t *testing.T, appURL string) {
	t.Helper()
	old := setting.AppURL
	setting.AppURL = appURL
	t.Cleanup(func() { setting.AppURL = old })
}

func TestAttachmentGitHubCompat(t *testing.T) {
	setTestAppURL(t, "https://codeberg.org/")

	repo := &repo_model.Repository{OwnerName: "forgejo", Name: "forgejo"}
	attach := &repo_model.Attachment{
		ID:          550061,
		UUID:        "c9f1aeac-c9ef-4677-8c66-9c6e7fca62b7",
		Name:        "forgejo-13.0.2-linux-amd64",
		Size:        122786344,
		ReleaseID:   42,
		CreatedUnix: timeutil.TimeStamp(time.Now().Unix()),
	}

	apiAttach := ToAPIAttachment(repo, attach)
	data, err := json.Marshal(apiAttach)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Must decode without "missing field `url`", like mise does
	var mise miseGithubAsset
	if err := json.Unmarshal(data, &mise); err != nil {
		t.Fatalf("asset does not satisfy GitHub/mise schema: %v\njson: %s", err, data)
	}
	if mise.Name != attach.Name {
		t.Errorf("name = %q, want %q", mise.Name, attach.Name)
	}
	wantURL := "https://codeberg.org/api/v1/repos/forgejo/forgejo/releases/42/assets/550061"
	if mise.URL != wantURL {
		t.Errorf("url = %q, want %q", mise.URL, wantURL)
	}
	if mise.BrowserDownloadURL == "" {
		t.Errorf("browser_download_url is empty")
	}

	// GitHub-compat extras should be present
	var full map[string]any
	if err := json.Unmarshal(data, &full); err != nil {
		t.Fatal(err)
	}
	if full["state"] != "uploaded" {
		t.Errorf("state = %v, want uploaded", full["state"])
	}
	if full["node_id"] == "" || full["node_id"] == nil {
		t.Errorf("node_id missing")
	}
	if full["content_type"] != "application/octet-stream" {
		t.Errorf("content_type = %v, want application/octet-stream (unknown ext)", full["content_type"])
	}
}

func TestAttachmentGitHubCompatNonRelease(t *testing.T) {
	setTestAppURL(t, "https://codeberg.org/")
	repo := &repo_model.Repository{OwnerName: "forgejo", Name: "forgejo"}
	attach := &repo_model.Attachment{
		ID:          7,
		UUID:        "uuid-7",
		Name:        "screenshot.png",
		CreatedUnix: timeutil.TimeStamp(time.Now().Unix()),
	}
	apiAttach := ToAPIAttachment(repo, attach)
	// non-release attachments fall back to the existing web /attachments/{uuid} URL
	wantURL := "https://codeberg.org/attachments/uuid-7"
	if apiAttach.URL != wantURL {
		t.Errorf("url = %q, want %q", apiAttach.URL, wantURL)
	}
	if apiAttach.ContentType != "image/png" {
		t.Errorf("content_type = %q, want image/png", apiAttach.ContentType)
	}
}
