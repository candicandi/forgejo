// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"strings"
	"testing"
	"time"

	"forgejo.org/modules/json"
	"forgejo.org/modules/util"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSourceMetadata(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		m, err := ParseSourceMetadata(strings.NewReader(`{
			"name": "Example Apps",
			"subtitle": "",
			"description": "Source Description",
			"iconURL": "https://example.com/icon.png",
			"headerURL": "https://example.com/header.png",
			"website": "https://example.com",
			"tintColor": "#3a7bd5",
			"featuredApps": ["com.example.App", "com.example.Other"],
			"news": [{
				"identifier": "app-1.2",
				"date": "2026-12-01T10:30:00.5+01:00",
				"title": "Title",
				"caption": "Caption",
				"tintColor": "f54f32",
				"imageURL": "https://example.com/news.png",
				"url": "https://example.com:8443/news?id=app%201.2#latest",
				"appID": "com.example.App",
				"notify": true
			}]
		}` + "\n"))
		require.NoError(t, err)
		assert.Equal(t, &SourceMetadata{
			Name:         "Example Apps",
			Description:  "Source Description",
			IconURL:      "https://example.com/icon.png",
			HeaderURL:    "https://example.com/header.png",
			Website:      "https://example.com",
			TintColor:    "#3A7BD5",
			FeaturedApps: &[]string{"com.example.App", "com.example.Other"},
			News: []NewsItem{{
				Identifier: "app-1.2",
				Date:       "2026-12-01T09:30:00Z",
				Title:      "Title",
				Caption:    "Caption",
				TintColor:  "#F54F32",
				ImageURL:   "https://example.com/news.png",
				URL:        "https://example.com:8443/news?id=app%201.2#latest",
				AppID:      "com.example.App",
				Notify:     true,
			}},
		}, m)
	})

	t.Run("Invalid", func(t *testing.T) {
		for name, data := range map[string]string{
			"Empty":                    ``,
			"MissingName":              `{"subtitle":"Apps"}`,
			"UnknownKey":               `{"name":"Example","apps":[]}`,
			"InvalidIconURL":           `{"name":"Example","iconURL":"icon.png"}`,
			"InvalidHeaderURL":         `{"name":"Example","headerURL":"javascript:alert(1)"}`,
			"InvalidWebsite":           `{"name":"Example","website":"example.com"}`,
			"WebsiteWithLineSeparator": `{"name":"Example","website":"https://example\u2028.com"}`,
			"InvalidTintColor":         `{"name":"Example","tintColor":"#FF3A7BD5"}`,
			"InvalidFeaturedApp":       `{"name":"Example","featuredApps":["com.example App"]}`,
			"DuplicateFeaturedApp":     `{"name":"Example","featuredApps":["com.example.App","com.example.App"]}`,
			"DotSegmentFeaturedApp":    `{"name":"Example","featuredApps":[".."]}`,
			"NewsWithoutIdentifier":    `{"name":"Example","news":[{"date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption"}]}`,
			"NewsWithoutTitle":         `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","caption":"Caption"}]}`,
			"NewsWithoutCaption":       `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title"}]}`,
			"NewsWithDateOnly":         `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01","title":"Title","caption":"Caption"}]}`,
			"NewsWithInvalidAppID":     `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption","appID":"com/example"}]}`,
			"NewsWithDotSegmentAppID":  `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption","appID":"."}]}`,
			"NewsWithInvalidImageURL":  `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption","imageURL":"news.png"}]}`,
			"NewsWithInvalidURL":       `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption","url":"javascript:alert(1)"}]}`,
			"NewsWithURLWithoutHost":   `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption","url":"https://"}]}`,
			"NewsWithInvalidTintColor": `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption","tintColor":"red"}]}`,
			"DuplicateNewsIdentifier":  `{"name":"Example","news":[{"identifier":"a","date":"2026-12-01T09:30:00Z","title":"Title","caption":"Caption"},{"identifier":"a","date":"2026-12-02T09:30:00Z","title":"Title","caption":"Caption"}]}`,
			"TrailingGarbage":          `{"name":"Example"} garbage`,
			"TrailingObject":           `{"name":"Example"}{"name":"Other","bogus":1}`,
		} {
			t.Run(name, func(t *testing.T) {
				m, err := ParseSourceMetadata(strings.NewReader(data))
				assert.Nil(t, m)
				require.ErrorIs(t, err, util.ErrInvalidArgument)
			})
		}
	})

	t.Run("TooLarge", func(t *testing.T) {
		m, err := ParseSourceMetadata(strings.NewReader(`{"name":"Example"}` + strings.Repeat(" ", maxJSONSize)))
		assert.Nil(t, m)
		require.ErrorIs(t, err, util.ErrInvalidArgument)
		require.ErrorContains(t, err, "must not exceed")
	})
}

func TestBuildSource(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 30, 0, 0, time.FixedZone("CET", 3600))
	storedVersion := func(m *Metadata, created time.Time) *StoredVersion {
		return &StoredVersion{
			Metadata:    m,
			Created:     created,
			DownloadURL: "https://example.com/api/packages/owner/altstore/" + m.BundleIdentifier + "/" + m.Version + "+" + m.BuildVersion + "/file.ipa",
		}
	}
	appMetadata := func(bundleIdentifier, name, version, buildVersion string) *Metadata {
		return &Metadata{
			BundleIdentifier:     bundleIdentifier,
			Version:              version,
			BuildVersion:         buildVersion,
			Name:                 name,
			DeveloperName:        packageAuthor,
			LocalizedDescription: name + " " + version,
			IconURL:              "https://example.com/icon.png",
			Size:                 1024,
			SHA256:               "3a7bd3e2360a3d29eea436fcfb7e44c735d117c42d1c1835420b6b9942dd4f1b",
		}
	}

	t.Run("JSON", func(t *testing.T) {
		m := appMetadata("com.example.App", "App", "1.2.0", "42")
		m.Subtitle = "Package Subtitle"
		m.TintColor = "#F54F32"
		m.Category = "utilities"
		m.Screenshots = &Screenshots{
			IPhone: []Screenshot{{ImageURL: "https://example.com/1.png"}},
			IPad:   []Screenshot{{ImageURL: "https://example.com/1.png", Width: 2064, Height: 2752}},
		}
		m.Beta = true
		m.VersionDescription = "Bug fixes."
		m.MarketingVersion = "1.2"
		m.MinOSVersion = "15.0"
		m.MaxOSVersion = "18.1"
		m.Entitlements = []string{"keychain-access-groups"}
		m.Privacy = map[string]string{"NSCameraUsageDescription": "Scan documents."}

		data, err := json.Marshal(BuildSource(&SourceMetadata{
			Name:         "Example Apps",
			Subtitle:     "Source Subtitle",
			Description:  "Source Description",
			IconURL:      "https://example.com/source.png",
			HeaderURL:    "https://example.com/header.png",
			Website:      "https://example.com",
			TintColor:    "#3A7BD5",
			FeaturedApps: &[]string{"com.example.App"},
			News: []NewsItem{{
				Identifier: "app-1.2",
				Date:       "2026-12-01T09:30:00Z",
				Title:      "Title",
				Caption:    "Caption",
				TintColor:  "#F54F32",
				ImageURL:   "https://example.com/news.png",
				URL:        "https://example.com/news",
				AppID:      "com.example.App",
				Notify:     true,
			}},
		}, []*StoredVersion{
			storedVersion(m, created),
			storedVersion(appMetadata("com.example.Another", "Another", "1.0", "1"), created),
		}))
		require.NoError(t, err)
		assert.JSONEq(t, `{
			"name": "Example Apps",
			"subtitle": "Source Subtitle",
			"description": "Source Description",
			"iconURL": "https://example.com/source.png",
			"headerURL": "https://example.com/header.png",
			"website": "https://example.com",
			"tintColor": "#3A7BD5",
			"featuredApps": ["com.example.App"],
			"news": [{
				"identifier": "app-1.2",
				"date": "2026-12-01T09:30:00Z",
				"title": "Title",
				"caption": "Caption",
				"tintColor": "#F54F32",
				"imageURL": "https://example.com/news.png",
				"url": "https://example.com/news",
				"appID": "com.example.App",
				"notify": true
			}],
			"apps": [{
				"name": "Another",
				"bundleIdentifier": "com.example.Another",
				"developerName": "KN4CK3R",
				"localizedDescription": "Another 1.0",
				"iconURL": "https://example.com/icon.png",
				"versions": [{
					"version": "1.0",
					"buildVersion": "1",
					"date": "2026-12-01T09:30:00Z",
					"downloadURL": "https://example.com/api/packages/owner/altstore/com.example.Another/1.0+1/file.ipa",
					"size": 1024,
					"sha256": "3a7bd3e2360a3d29eea436fcfb7e44c735d117c42d1c1835420b6b9942dd4f1b"
				}]
			}, {
				"name": "App",
				"bundleIdentifier": "com.example.App",
				"developerName": "KN4CK3R",
				"subtitle": "Package Subtitle",
				"localizedDescription": "App 1.2.0",
				"iconURL": "https://example.com/icon.png",
				"tintColor": "#F54F32",
				"category": "utilities",
				"screenshots": {
					"iphone": [{"imageURL": "https://example.com/1.png"}],
					"ipad": [{"imageURL": "https://example.com/1.png", "width": 2064, "height": 2752}]
				},
				"versions": [{
					"version": "1.2.0",
					"buildVersion": "42",
					"marketingVersion": "1.2",
					"date": "2026-12-01T09:30:00Z",
					"localizedDescription": "Bug fixes.",
					"downloadURL": "https://example.com/api/packages/owner/altstore/com.example.App/1.2.0+42/file.ipa",
					"size": 1024,
					"sha256": "3a7bd3e2360a3d29eea436fcfb7e44c735d117c42d1c1835420b6b9942dd4f1b",
					"minOSVersion": "15.0",
					"maxOSVersion": "18.1"
				}],
				"appPermissions": {
					"entitlements": ["keychain-access-groups"],
					"privacy": {"NSCameraUsageDescription": "Scan documents."}
				},
				"beta": true
			}]
		}`, string(data))
	})

	t.Run("WithoutApps", func(t *testing.T) {
		data, err := json.Marshal(BuildSource(&SourceMetadata{Name: "Example Apps"}, nil))
		require.NoError(t, err)
		assert.JSONEq(t, `{"name": "Example Apps"}`, string(data))
	})

	t.Run("WithoutFeaturedApps", func(t *testing.T) {
		m, err := ParseSourceMetadata(strings.NewReader(`{"name":"Example Apps","featuredApps":[]}`))
		require.NoError(t, err)
		data, err := json.Marshal(BuildSource(m, nil))
		require.NoError(t, err)
		assert.JSONEq(t, `{"name": "Example Apps", "featuredApps": []}`, string(data))
	})

	t.Run("VersionsAndPermissions", func(t *testing.T) {
		v1 := appMetadata("com.example.App", "App", "1.2.0", "5")
		v1.Entitlements = []string{"com.apple.developer.associated-domains", "keychain-access-groups"}
		v1.Privacy = map[string]string{"NSCameraUsageDescription": "Old text.", "NSMicrophoneUsageDescription": "Record audio."}
		v2 := appMetadata("com.example.App", "App", "1.10.0", "3")
		v2.Entitlements = []string{"com.apple.security.application-groups"}
		v3 := appMetadata("com.example.App", "App Renamed", "1.10.0", "12")
		v3.Entitlements = []string{"keychain-access-groups"}
		v3.Privacy = map[string]string{"NSCameraUsageDescription": "New text."}
		v4 := appMetadata("com.example.App", "App", "1.10.0", "12.0")
		another := appMetadata("com.example.Another", "Another", "1.0", "1")
		another.Privacy = map[string]string{"NSContactsUsageDescription": "Find friends."}
		other := appMetadata("com.example.Other", "Other", "1.0", "1")
		other.Entitlements = []string{"keychain-access-groups"}

		s := BuildSource(&SourceMetadata{Name: "Example Apps"}, []*StoredVersion{
			storedVersion(v1, created),
			storedVersion(v4, created.Add(-2*time.Hour)),
			storedVersion(another, created),
			storedVersion(v2, created.Add(time.Hour)),
			storedVersion(other, created),
			storedVersion(v3, created.Add(-time.Hour)),
		})

		bundleIdentifiers := make([]string, 0, len(s.Apps))
		for _, app := range s.Apps {
			bundleIdentifiers = append(bundleIdentifiers, app.BundleIdentifier)
		}
		require.Equal(t, []string{"com.example.Another", "com.example.App", "com.example.Other"}, bundleIdentifiers)
		assert.Equal(t, &AppPermissions{Privacy: map[string]string{"NSContactsUsageDescription": "Find friends."}}, s.Apps[0].AppPermissions)
		assert.Equal(t, &AppPermissions{Entitlements: []string{"keychain-access-groups"}, Privacy: map[string]string{}}, s.Apps[2].AppPermissions)

		app := s.Apps[1]
		assert.Equal(t, "App Renamed", app.Name)
		assert.Equal(t, "App Renamed 1.10.0", app.LocalizedDescription)
		versions := make([]string, 0, len(app.Versions))
		for _, v := range app.Versions {
			versions = append(versions, v.Version+"+"+v.BuildVersion)
		}
		assert.Equal(t, []string{"1.10.0+12", "1.10.0+12.0", "1.10.0+3", "1.2.0+5"}, versions)
		assert.Equal(t, &AppPermissions{
			Entitlements: []string{"com.apple.developer.associated-domains", "com.apple.security.application-groups", "keychain-access-groups"},
			Privacy:      map[string]string{"NSCameraUsageDescription": "New text.", "NSMicrophoneUsageDescription": "Record audio."},
		}, app.AppPermissions)
	})

	t.Run("InvalidStoredVersions", func(t *testing.T) {
		s := BuildSource(&SourceMetadata{Name: "Example Apps"}, []*StoredVersion{
			storedVersion(appMetadata("com.example.App", "App", "1.0", "b"), created),
			storedVersion(appMetadata("com.example.App", "App", "invalid", "1"), created),
			storedVersion(appMetadata("com.example.App", "App", "1.0", "a"), created),
		})

		require.Len(t, s.Apps, 1)
		versions := make([]string, 0, len(s.Apps[0].Versions))
		for _, v := range s.Apps[0].Versions {
			versions = append(versions, v.Version+"+"+v.BuildVersion)
		}
		assert.Equal(t, []string{"invalid+1", "1.0+b", "1.0+a"}, versions)
	})

	t.Run("PrereleaseVersions", func(t *testing.T) {
		var stored []*StoredVersion
		for _, v := range []string{"1.0b10", "2.0-beta.2", "1.0", "1.0b9", "1.0rc2", "2.0-beta.10", "1.0b11", "1.0rc", "1.0b8"} {
			stored = append(stored, storedVersion(appMetadata("com.example.App", "App", v, "1"), created))
		}
		s := BuildSource(&SourceMetadata{Name: "Example Apps"}, stored)

		require.Len(t, s.Apps, 1)
		versions := make([]string, 0, len(s.Apps[0].Versions))
		for _, v := range s.Apps[0].Versions {
			versions = append(versions, v.Version)
		}
		assert.Equal(t, []string{"2.0-beta.10", "2.0-beta.2", "1.0", "1.0rc2", "1.0rc", "1.0b11", "1.0b10", "1.0b9", "1.0b8"}, versions)
	})
}

func TestBuildSourcePAL(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 30, 0, 0, time.FixedZone("CET", 3600))
	storedVersion := func(m *Metadata, created time.Time) *StoredVersion {
		return &StoredVersion{
			Metadata:    m,
			Created:     created,
			DownloadURL: "https://example.com/api/packages/owner/altstore/" + m.BundleIdentifier + "/" + m.Version + "+" + m.BuildVersion + "/adp",
		}
	}
	appMetadata := func(bundleIdentifier, marketplaceID, name, version, buildVersion string) *Metadata {
		return &Metadata{
			BundleIdentifier:     bundleIdentifier,
			Version:              version,
			BuildVersion:         buildVersion,
			MarketplaceID:        marketplaceID,
			Name:                 name,
			DeveloperName:        packageAuthor,
			LocalizedDescription: name + " " + version,
			IconURL:              "https://example.com/icon.png",
			Size:                 4096,
		}
	}

	m := appMetadata("com.example.App", "6740000001", "App", "1.2.0", "42")
	m.Subtitle = "Package Subtitle"
	m.TintColor = "#F54F32"
	m.Category = "utilities"
	m.Screenshots = &Screenshots{
		IPhone: []Screenshot{{ImageURL: "https://example.com/1.png"}},
		IPad:   []Screenshot{{ImageURL: "https://example.com/1.png", Width: 2064, Height: 2752}},
	}
	m.Beta = true
	m.VersionDescription = "Bug fixes."
	m.MarketingVersion = "1.2"
	m.MinOSVersion = "17.4"

	data, err := json.Marshal(BuildSource(&SourceMetadata{
		Name:         "Example Apps",
		TintColor:    "#3A7BD5",
		FeaturedApps: &[]string{"com.example.App"},
		News: []NewsItem{{
			Identifier: "app-1.2",
			Date:       "2026-12-01T09:30:00Z",
			Title:      "Title",
			Caption:    "Caption",
			AppID:      "com.example.App",
		}},
	}, []*StoredVersion{
		storedVersion(appMetadata("com.example.App", "6740000001", "App Beta", "1.2.0-beta.1", "40"), created.Add(time.Hour)),
		storedVersion(m, created),
		storedVersion(appMetadata("com.example.Another", "6740000002", "Another", "1.0", "1"), created),
	}))
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"name": "Example Apps",
		"tintColor": "#3A7BD5",
		"featuredApps": ["com.example.App"],
		"news": [{
			"identifier": "app-1.2",
			"date": "2026-12-01T09:30:00Z",
			"title": "Title",
			"caption": "Caption",
			"appID": "com.example.App"
		}],
		"apps": [{
			"name": "Another",
			"bundleIdentifier": "com.example.Another",
			"marketplaceID": "6740000002",
			"developerName": "KN4CK3R",
			"localizedDescription": "Another 1.0",
			"iconURL": "https://example.com/icon.png",
			"versions": [{
				"version": "1.0",
				"buildVersion": "1",
				"date": "2026-12-01T09:30:00Z",
				"downloadURL": "https://example.com/api/packages/owner/altstore/com.example.Another/1.0+1/adp",
				"size": 4096
			}]
		}, {
			"name": "App",
			"bundleIdentifier": "com.example.App",
			"marketplaceID": "6740000001",
			"developerName": "KN4CK3R",
			"subtitle": "Package Subtitle",
			"localizedDescription": "App 1.2.0",
			"iconURL": "https://example.com/icon.png",
			"tintColor": "#F54F32",
			"category": "utilities",
			"screenshots": {
				"iphone": [{"imageURL": "https://example.com/1.png"}],
				"ipad": [{"imageURL": "https://example.com/1.png", "width": 2064, "height": 2752}]
			},
			"versions": [{
				"version": "1.2.0",
				"buildVersion": "42",
				"marketingVersion": "1.2",
				"date": "2026-12-01T09:30:00Z",
				"localizedDescription": "Bug fixes.",
				"downloadURL": "https://example.com/api/packages/owner/altstore/com.example.App/1.2.0+42/adp",
				"size": 4096,
				"minOSVersion": "17.4"
			}, {
				"version": "1.2.0-beta.1",
				"buildVersion": "40",
				"date": "2026-12-01T10:30:00Z",
				"downloadURL": "https://example.com/api/packages/owner/altstore/com.example.App/1.2.0-beta.1+40/adp",
				"size": 4096
			}],
			"beta": true
		}]
	}`, string(data))
}
