// Copyright 2021 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package convert

import (
	"fmt"
	"mime"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	repo_model "forgejo.org/models/repo"
	"forgejo.org/modules/setting"
	api "forgejo.org/modules/structs"
)

// apiAssetURL builds the GitHub-style API URL of an attachment. Only release
// assets have a dedicated API route (/repos/{owner}/{repo}/releases/{id}/assets/{attachment_id},
// where {id} is the internal release ID, matching a.ReleaseID); for anything
// else we fall back to the web /attachments/{uuid} URL, which always exists.
func apiAssetURL(repo *repo_model.Repository, a *repo_model.Attachment) string {
	if a.ReleaseID != 0 {
		return fmt.Sprintf("%s/releases/%d/assets/%d", repo.APIURL(), a.ReleaseID, a.ID)
	}
	return setting.AppURL + "attachments/" + url.PathEscape(a.UUID)
}

// githubContentType returns the bare mime type for a file name,
// falling back to application/octet-stream like GitHub does.
func githubContentType(name string) string {
	ct := mime.TypeByExtension(filepath.Ext(name))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.TrimSpace(ct)
	if ct == "" {
		ct = "application/octet-stream"
	}
	return ct
}

func WebAssetDownloadURL(repo *repo_model.Repository, attach *repo_model.Attachment) string {
	if attach.ExternalURL != "" {
		return attach.ExternalURL
	}

	return attach.DownloadURL()
}

func APIAssetDownloadURL(repo *repo_model.Repository, attach *repo_model.Attachment) string {
	return attach.DownloadURL()
}

// ToWebAttachment converts models.Attachment to api.WebAttachment for API usage
func ToWebAttachment(repo *repo_model.Repository, a *repo_model.Attachment) *api.WebAttachment {
	attachment := toAttachment(repo, a, WebAssetDownloadURL)
	return &api.WebAttachment{
		Attachment: attachment,
		MimeType:   mime.TypeByExtension(filepath.Ext(attachment.Name)),
	}
}

// ToAPIAttachment converts models.Attachment to api.Attachment for API usage
func ToAPIAttachment(repo *repo_model.Repository, a *repo_model.Attachment) *api.Attachment {
	return toAttachment(repo, a, APIAssetDownloadURL)
}

// toAttachment converts models.Attachment to api.Attachment for API usage
func toAttachment(repo *repo_model.Repository, a *repo_model.Attachment, getDownloadURL func(repo *repo_model.Repository, attach *repo_model.Attachment) string) *api.Attachment {
	var typeName string
	if a.ExternalURL != "" {
		typeName = "external"
	} else {
		typeName = "attachment"
	}
	return &api.Attachment{
		ID:            a.ID,
		Name:          a.Name,
		Created:       a.CreatedUnix.AsTime(),
		DownloadCount: a.DownloadCount,
		Size:          a.Size,
		UUID:          a.UUID,
		DownloadURL:   getDownloadURL(repo, a), // for web request json and api request json, return different download urls
		Type:          typeName,
		// GitHub-compatible fields
		URL:         apiAssetURL(repo, a),
		NodeID:      "MDU6QXR0YWNobWVudA" + strconv.FormatInt(a.ID, 10),
		ContentType: githubContentType(a.Name),
		State:       "uploaded",
	}
}

func ToAPIAttachments(repo *repo_model.Repository, attachments []*repo_model.Attachment) []*api.Attachment {
	return toAttachments(repo, attachments, APIAssetDownloadURL)
}

func toAttachments(repo *repo_model.Repository, attachments []*repo_model.Attachment, getDownloadURL func(repo *repo_model.Repository, attach *repo_model.Attachment) string) []*api.Attachment {
	converted := make([]*api.Attachment, 0, len(attachments))
	for _, attachment := range attachments {
		converted = append(converted, toAttachment(repo, attachment, getDownloadURL))
	}
	return converted
}
