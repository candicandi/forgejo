// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"forgejo.org/modules/container"
	"forgejo.org/modules/util"

	"github.com/hashicorp/go-version"
)

// SourceMetadata represents the metadata of an AltStore source
type SourceMetadata struct {
	Name         string     `json:"name"`
	Subtitle     string     `json:"subtitle,omitempty"`
	Description  string     `json:"description,omitempty"`
	IconURL      string     `json:"iconURL,omitempty"`
	HeaderURL    string     `json:"headerURL,omitempty"`
	Website      string     `json:"website,omitempty"`
	TintColor    string     `json:"tintColor,omitempty"`
	FeaturedApps *[]string  `json:"featuredApps,omitempty"`
	News         []NewsItem `json:"news,omitempty"`
}

// NewsItem represents a news item of an AltStore source
type NewsItem struct {
	Identifier string `json:"identifier"`
	Date       string `json:"date"`
	Title      string `json:"title"`
	Caption    string `json:"caption"`
	TintColor  string `json:"tintColor,omitempty"`
	ImageURL   string `json:"imageURL,omitempty"`
	URL        string `json:"url,omitempty"`
	AppID      string `json:"appID,omitempty"`
	Notify     bool   `json:"notify,omitempty"`
}

// Source represents an AltStore source
type Source struct {
	*SourceMetadata
	Apps []*App `json:"apps,omitempty"`
}

// App represents an app of an AltStore source
type App struct {
	Name                 string          `json:"name"`
	BundleIdentifier     string          `json:"bundleIdentifier"`
	MarketplaceID        string          `json:"marketplaceID,omitempty"`
	DeveloperName        string          `json:"developerName"`
	Subtitle             string          `json:"subtitle,omitempty"`
	LocalizedDescription string          `json:"localizedDescription"`
	IconURL              string          `json:"iconURL"`
	TintColor            string          `json:"tintColor,omitempty"`
	Category             string          `json:"category,omitempty"`
	Screenshots          *Screenshots    `json:"screenshots,omitempty"`
	Versions             []*Version      `json:"versions"`
	AppPermissions       *AppPermissions `json:"appPermissions,omitempty"`
	Beta                 bool            `json:"beta,omitempty"`
}

// Version represents a version of an app of an AltStore source
type Version struct {
	Version              string `json:"version"`
	BuildVersion         string `json:"buildVersion"`
	MarketingVersion     string `json:"marketingVersion,omitempty"`
	Date                 string `json:"date"`
	LocalizedDescription string `json:"localizedDescription,omitempty"`
	DownloadURL          string `json:"downloadURL"`
	Size                 int64  `json:"size"`
	SHA256               string `json:"sha256,omitempty"`
	MinOSVersion         string `json:"minOSVersion,omitempty"`
	MaxOSVersion         string `json:"maxOSVersion,omitempty"`
}

// AppPermissions represents the entitlements and privacy permissions used by an app
type AppPermissions struct {
	Entitlements []string          `json:"entitlements,omitempty"`
	Privacy      map[string]string `json:"privacy,omitempty"`
}

// StoredVersion represents a stored app version
type StoredVersion struct {
	Metadata    *Metadata
	Created     time.Time
	DownloadURL string
}

// ParseSourceMetadata parses the metadata of an AltStore source
func ParseSourceMetadata(r io.Reader) (*SourceMetadata, error) {
	m := &SourceMetadata{}
	if err := decodeJSON(r, m); err != nil {
		return nil, err
	}

	if m.Name == "" {
		return nil, util.NewInvalidArgumentErrorf("name is required")
	}
	if err := validateURL("iconURL", m.IconURL); err != nil {
		return nil, err
	}
	if err := validateURL("headerURL", m.HeaderURL); err != nil {
		return nil, err
	}
	if err := validateURL("website", m.Website); err != nil {
		return nil, err
	}
	var err error
	if m.TintColor, err = normalizeTintColor("tintColor", m.TintColor); err != nil {
		return nil, err
	}

	if m.FeaturedApps != nil {
		featuredApps := make(container.Set[string], len(*m.FeaturedApps))
		for _, id := range *m.FeaturedApps {
			if !isValidBundleIdentifier(id) {
				return nil, util.NewInvalidArgumentErrorf("featuredApps: %q is not a valid bundle identifier", id)
			}
			if !featuredApps.Add(id) {
				return nil, util.NewInvalidArgumentErrorf("featuredApps: duplicate %q", id)
			}
		}
	}

	identifiers := make(container.Set[string], len(m.News))
	for i := range m.News {
		if err := normalizeNewsItem(&m.News[i], fmt.Sprintf("news[%d]", i)); err != nil {
			return nil, err
		}
		if !identifiers.Add(m.News[i].Identifier) {
			return nil, util.NewInvalidArgumentErrorf("news: duplicate identifier %q", m.News[i].Identifier)
		}
	}

	return m, nil
}

func normalizeNewsItem(item *NewsItem, field string) error {
	if item.Identifier == "" || item.Title == "" || item.Caption == "" {
		return util.NewInvalidArgumentErrorf("%s: identifier, title and caption are required", field)
	}
	date, err := time.Parse(time.RFC3339, item.Date)
	if err != nil {
		return util.NewInvalidArgumentErrorf("%s: date must be an RFC 3339 date-time", field)
	}
	item.Date = date.UTC().Format(time.RFC3339)
	if item.AppID != "" && !isValidBundleIdentifier(item.AppID) {
		return util.NewInvalidArgumentErrorf("%s: appID is not a valid bundle identifier", field)
	}
	if err := validateURL(field+".imageURL", item.ImageURL); err != nil {
		return err
	}
	if err := validateURL(field+".url", item.URL); err != nil {
		return err
	}
	item.TintColor, err = normalizeTintColor(field+".tintColor", item.TintColor)
	return err
}

func validateURL(field, value string) error {
	if value != "" && !isValidURL(value) {
		return util.NewInvalidArgumentErrorf("%s must be an absolute http(s) URL", field)
	}
	return nil
}

type parsedVersion struct {
	*StoredVersion
	version, buildVersion *version.Version
}

// BuildSource builds the AltStore source from the source fields and all stored app versions
func BuildSource(m *SourceMetadata, versions []*StoredVersion) *Source {
	versionsByApp := make(map[string][]*parsedVersion)
	for _, v := range versions {
		pv := &parsedVersion{StoredVersion: v}
		pv.version, _ = version.NewVersion(v.Metadata.Version)
		pv.buildVersion, _ = version.NewVersion(v.Metadata.BuildVersion)
		versionsByApp[v.Metadata.BundleIdentifier] = append(versionsByApp[v.Metadata.BundleIdentifier], pv)
	}

	apps := make([]*App, 0, len(versionsByApp))
	for _, appVersions := range versionsByApp {
		slices.SortStableFunc(appVersions, compareNewestFirst)
		apps = append(apps, newApp(appVersions))
	}
	slices.SortFunc(apps, func(a, b *App) int {
		return strings.Compare(a.BundleIdentifier, b.BundleIdentifier)
	})

	return &Source{
		SourceMetadata: m,
		Apps:           apps,
	}
}

func compareNewestFirst(a, b *parsedVersion) int {
	return cmp.Or(
		compareVersions(b.version, a.version, b.Metadata.Version, a.Metadata.Version),
		compareVersions(b.buildVersion, a.buildVersion, b.Metadata.BuildVersion, a.Metadata.BuildVersion),
		b.Created.Compare(a.Created),
	)
}

func compareVersions(va, vb *version.Version, a, b string) int {
	if va == nil || vb == nil {
		return strings.Compare(a, b)
	}
	if slices.Equal(va.Segments64(), vb.Segments64()) && va.Prerelease() != "" && vb.Prerelease() != "" {
		return compareNatural(va.Prerelease(), vb.Prerelease())
	}
	return va.Compare(vb)
}

func compareNatural(a, b string) int {
	for a != "" && b != "" {
		restA, restB := strings.TrimLeft(a, "0123456789"), strings.TrimLeft(b, "0123456789")
		numA, numB := a[:len(a)-len(restA)], b[:len(b)-len(restB)]
		if numA == "" || numB == "" {
			if a[0] != b[0] {
				return cmp.Compare(a[0], b[0])
			}
			restA, restB = a[1:], b[1:]
		} else {
			numA, numB = strings.TrimLeft(numA, "0"), strings.TrimLeft(numB, "0")
			if c := cmp.Or(cmp.Compare(len(numA), len(numB)), strings.Compare(numA, numB)); c != 0 {
				return c
			}
		}
		a, b = restA, restB
	}
	return cmp.Compare(len(a), len(b))
}

func newApp(versions []*parsedVersion) *App {
	latest := versions[0].Metadata
	app := &App{
		Name:                 latest.Name,
		BundleIdentifier:     latest.BundleIdentifier,
		MarketplaceID:        latest.MarketplaceID,
		DeveloperName:        latest.DeveloperName,
		Subtitle:             latest.Subtitle,
		LocalizedDescription: latest.LocalizedDescription,
		IconURL:              latest.IconURL,
		TintColor:            latest.TintColor,
		Category:             latest.Category,
		Screenshots:          latest.Screenshots,
		Versions:             make([]*Version, 0, len(versions)),
		Beta:                 latest.Beta,
	}

	entitlements := make(container.Set[string])
	privacy := make(map[string]string)
	for _, v := range versions {
		m := v.Metadata
		app.Versions = append(app.Versions, &Version{
			Version:              m.Version,
			BuildVersion:         m.BuildVersion,
			MarketingVersion:     m.MarketingVersion,
			Date:                 v.Created.UTC().Format(time.RFC3339),
			LocalizedDescription: m.VersionDescription,
			DownloadURL:          v.DownloadURL,
			Size:                 m.Size,
			SHA256:               m.SHA256,
			MinOSVersion:         m.MinOSVersion,
			MaxOSVersion:         m.MaxOSVersion,
		})
		entitlements.AddMultiple(m.Entitlements...)
		for key, description := range m.Privacy {
			if _, ok := privacy[key]; !ok {
				privacy[key] = description
			}
		}
	}

	if len(entitlements) > 0 || len(privacy) > 0 {
		app.AppPermissions = &AppPermissions{
			Entitlements: slices.Sorted(entitlements.Seq()),
			Privacy:      privacy,
		}
	}
	return app
}
