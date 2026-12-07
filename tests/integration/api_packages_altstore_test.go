// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forgejo.org/models/db"
	"forgejo.org/models/packages"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	altstore_module "forgejo.org/modules/packages/altstore"
	"forgejo.org/modules/setting"
	packages_service "forgejo.org/services/packages"
	packages_cleanup_service "forgejo.org/services/packages/cleanup"
	"forgejo.org/tests"

	"github.com/micromdm/plist"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPackageAltStore(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

	packageName := "org.forgejo.TestApp"
	appName := "Test App"
	packageAuthor := "Forgejo"
	packageDescription := "Test Description"
	iconURL := "https://example.com/icon.png"
	newVersion := "1.1.0+5"
	oldVersion := "1.0.0+3"

	url := fmt.Sprintf("/api/packages/%s/altstore", user.Name)

	createInfo := func(bundleIdentifier, shortVersion, buildVersion string) map[string]any {
		return map[string]any{
			"CFBundleIdentifier":         bundleIdentifier,
			"CFBundleShortVersionString": shortVersion,
			"CFBundleVersion":            buildVersion,
			"CFBundleExecutable":         "App",
			"CFBundleName":               appName,
			"MinimumOSVersion":           "15.0",
			"NSCameraUsageDescription":   "Scan documents.",
		}
	}

	createIPA := func(t *testing.T, info, entitlements map[string]any) []byte {
		infoPlist, err := plist.Marshal(info)
		require.NoError(t, err)
		entitlementsPlist, err := plist.Marshal(entitlements)
		require.NoError(t, err)

		var executable bytes.Buffer
		signatureSize := uint32(28 + len(entitlementsPlist))
		require.NoError(t, binary.Write(&executable, binary.LittleEndian, []uint32{0xfeedfacf, 0x0100000c, 0, 2, 1, 16, 0, 0, 0x1d, 16, 48, signatureSize}))
		require.NoError(t, binary.Write(&executable, binary.BigEndian, []uint32{0xfade0cc0, signatureSize, 1, 5, 20, 0xfade7171, signatureSize - 20}))
		executable.Write(entitlementsPlist)

		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range map[string][]byte{
			"Payload/App.app/Info.plist": infoPlist,
			"Payload/App.app/App":        executable.Bytes(),
		} {
			w, err := zw.Create(name)
			require.NoError(t, err)
			_, err = w.Write(content)
			require.NoError(t, err)
		}
		require.NoError(t, zw.Close())
		return buf.Bytes()
	}

	newInfo := createInfo(packageName, "1.1.0", "5")
	newContent := createIPA(t, newInfo, map[string]any{
		"application-identifier":                "TEAM." + packageName,
		"com.apple.security.application-groups": []string{"group." + packageName},
	})
	newMetadata := `{"developerName":"` + packageAuthor + `","localizedDescription":"` + packageDescription + `","iconURL":"` + iconURL + `","category":"utilities","versionDescription":"Bug fixes."}`

	oldInfo := createInfo(packageName, "1.0.0", "3")
	oldInfo["NSCameraUsageDescription"] = "Take photos."
	oldInfo["NSMicrophoneUsageDescription"] = ""
	oldContent := createIPA(t, oldInfo, map[string]any{
		"keychain-access-groups": []string{"TEAM." + packageName},
	})
	oldMetadata := `{"developerName":"Old Developer","localizedDescription":"Old description.","iconURL":"https://example.com/old.png","appPermissions":{"privacy":{"NSMicrophoneUsageDescription":"Record audio."}}}`

	uploadPackage := func(t *testing.T, content []byte, metadata string, metadataAsFile bool, expectedStatus int) *httptest.ResponseRecorder {
		t.Helper()

		var body bytes.Buffer
		mpw := multipart.NewWriter(&body)
		if content != nil {
			part, err := mpw.CreateFormFile("file", "app.ipa")
			require.NoError(t, err)
			_, err = part.Write(content)
			require.NoError(t, err)
		}
		if metadataAsFile {
			part, err := mpw.CreateFormFile("metadata", "metadata.json")
			require.NoError(t, err)
			_, err = part.Write([]byte(metadata))
			require.NoError(t, err)
		} else if metadata != "" {
			require.NoError(t, mpw.WriteField("metadata", metadata))
		}
		require.NoError(t, mpw.Close())

		req := NewRequestWithBody(t, "PUT", url+"/upload", &body).
			SetHeader("Content-Type", mpw.FormDataContentType()).
			AddBasicAuth(user.Name)
		return MakeRequest(t, req, expectedStatus)
	}

	t.Run("SourceNotSet", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "GET", url+"/source.json")
		MakeRequest(t, req, http.StatusNotFound)
	})

	t.Run("Upload", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequestWithBody(t, "PUT", url+"/upload", bytes.NewReader(newContent))
		MakeRequest(t, req, http.StatusUnauthorized)

		uploadPackage(t, nil, newMetadata, false, http.StatusBadRequest)
		uploadPackage(t, newContent, "", false, http.StatusBadRequest)
		uploadPackage(t, newContent, `{"developerName":"`+packageAuthor+`"}`, false, http.StatusBadRequest)
		uploadPackage(t, newContent, strings.Replace(newMetadata, "{", `{"unknown":true,`, 1), false, http.StatusBadRequest)
		uploadPackage(t, oldContent, newMetadata, false, http.StatusBadRequest)

		uploadPackage(t, newContent, newMetadata, false, http.StatusCreated)
		uploadPackage(t, oldContent, oldMetadata+"\n", true, http.StatusCreated)

		pvs, err := packages.GetVersionsByPackageType(db.DefaultContext, user.ID, packages.TypeAltStore)
		require.NoError(t, err)
		assert.Len(t, pvs, 2)

		pv, err := packages.GetVersionByNameAndVersion(db.DefaultContext, user.ID, packages.TypeAltStore, packageName, newVersion)
		require.NoError(t, err)

		pd, err := packages.GetPackageDescriptor(db.DefaultContext, pv)
		require.NoError(t, err)
		assert.NotNil(t, pd.SemVer)
		assert.Equal(t, packageName, pd.Package.Name)
		assert.Equal(t, newVersion, pd.Version.Version)
		assert.IsType(t, &altstore_module.Metadata{}, pd.Metadata)
		metadata := pd.Metadata.(*altstore_module.Metadata)
		assert.Equal(t, appName, metadata.Name)
		assert.Equal(t, packageAuthor, metadata.DeveloperName)
		assert.Equal(t, "5", metadata.BuildVersion)
		assert.Equal(t, []string{"com.apple.security.application-groups"}, metadata.Entitlements)

		assert.Len(t, pd.Files, 1)
		assert.Equal(t, packageName+"-"+newVersion+".ipa", pd.Files[0].File.Name)
		assert.True(t, pd.Files[0].File.IsLead)
		assert.Equal(t, int64(len(newContent)), pd.Files[0].Blob.Size)

		uploadPackage(t, newContent, newMetadata, false, http.StatusConflict)
		uploadPackage(t, createIPA(t, createInfo(strings.ToLower(packageName), "2.0.0", "1"), map[string]any{}), newMetadata, false, http.StatusBadRequest)
	})

	t.Run("Download", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		filename := packageName + "-" + newVersion + ".ipa"

		req := NewRequest(t, "GET", fmt.Sprintf("%s/%s/%s/%s", url, packageName, newVersion, filename))
		resp := MakeRequest(t, req, http.StatusOK)
		assert.Equal(t, newContent, resp.Body.Bytes())

		req = NewRequest(t, "GET", fmt.Sprintf("%s/%s/%s/%s", url, packageName, "9.9.9+9", filename))
		MakeRequest(t, req, http.StatusNotFound)

		req = NewRequest(t, "GET", fmt.Sprintf("%s/%s/%s/%s", url, packageName, newVersion, "unknown.ipa"))
		MakeRequest(t, req, http.StatusNotFound)
	})

	t.Run("View", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "GET", fmt.Sprintf("/%s/-/packages/altstore/%s/%s", user.Name, packageName, newVersion))
		resp := MakeRequest(t, req, http.StatusOK)

		htmlDoc := NewHTMLParser(t, resp.Body)
		htmlDoc.AssertAttrEqual(t, "origin-url", "data-url", url+"/source.json")
		htmlDoc.AssertSelection(t, htmlDoc.FindByTextTrim(".issue-content-left .segment span", packageDescription), true)
		htmlDoc.AssertSelection(t, htmlDoc.FindByTextTrim(".issue-content-right .item", packageAuthor), true)
	})

	t.Run("UpdateSourceMetadata", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "GET", url+"/source.json")
		MakeRequest(t, req, http.StatusNotFound)

		sourceMetadata := `{"name":"Forgejo Test Source","subtitle":"Apps for testing","iconURL":"https://example.com/source.png","tintColor":"ff0000","featuredApps":["` + packageName + `"],"news":[{"identifier":"release","date":"2026-01-01T13:00:00+01:00","title":"Release","caption":"Caption","appID":"` + packageName + `"}]}`

		req = NewRequestWithBody(t, "PUT", url+"/source.json", strings.NewReader(sourceMetadata))
		MakeRequest(t, req, http.StatusUnauthorized)

		for _, body := range []string{
			`{"name":""}`,
			`{"name":"Source","unknown":true}`,
			`{"name":"Source","iconURL":"ftp://example.com/icon.png"}`,
			`{"name":"Source","tintColor":"red"}`,
			`{"name":"Source","news":[{"identifier":"release","date":"2026-01-01","title":"Release","caption":"Caption"}]}`,
			`{"name":"Source","description":"` + strings.Repeat("a", 65536) + `"}`,
		} {
			req = NewRequestWithBody(t, "PUT", url+"/source.json", strings.NewReader(body)).
				AddBasicAuth(user.Name)
			MakeRequest(t, req, http.StatusBadRequest)
		}

		req = NewRequestWithBody(t, "PUT", url+"/source.json", strings.NewReader(sourceMetadata+"\n")).
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNoContent)
	})

	t.Run("Source", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		for version, created := range map[string]int64{newVersion: 1748779200, oldVersion: 1796126400} {
			pv, err := packages.GetVersionByNameAndVersion(db.DefaultContext, user.ID, packages.TypeAltStore, packageName, version)
			require.NoError(t, err)
			_, err = db.GetEngine(db.DefaultContext).Exec("UPDATE package_version SET created_unix = ? WHERE id = ?", created, pv.ID)
			require.NoError(t, err)
		}

		req := NewRequest(t, "GET", url+"/source.json")
		resp := MakeRequest(t, req, http.StatusOK)

		assert.Equal(t, "application/json;charset=utf-8", resp.Header().Get("Content-Type"))
		body := resp.Body.String()
		for _, empty := range []string{`null`, `""`, `[]`, `{}`} {
			assert.NotContains(t, body, empty)
		}

		var source altstore_module.Source
		DecodeJSON(t, resp, &source)

		assert.Equal(t, "Forgejo Test Source", source.Name)
		assert.Equal(t, "Apps for testing", source.Subtitle)
		assert.Equal(t, "#FF0000", source.TintColor)
		assert.Equal(t, &[]string{packageName}, source.FeaturedApps)
		require.Len(t, source.News, 1)
		assert.Equal(t, "2026-01-01T12:00:00Z", source.News[0].Date)

		require.Len(t, source.Apps, 1)
		app := source.Apps[0]
		assert.Equal(t, packageName, app.BundleIdentifier)
		assert.Equal(t, appName, app.Name)
		assert.Equal(t, packageAuthor, app.DeveloperName)
		assert.Equal(t, packageDescription, app.LocalizedDescription)
		assert.Equal(t, iconURL, app.IconURL)
		assert.Equal(t, "utilities", app.Category)
		require.NotNil(t, app.AppPermissions)
		assert.Equal(t, []string{"com.apple.security.application-groups", "keychain-access-groups"}, app.AppPermissions.Entitlements)
		assert.Equal(t, map[string]string{
			"NSCameraUsageDescription":     "Scan documents.",
			"NSMicrophoneUsageDescription": "Record audio.",
		}, app.AppPermissions.Privacy)

		require.Len(t, app.Versions, 2)
		for i, c := range []struct {
			Version      string
			ShortVersion string
			BuildVersion string
			Description  string
			Date         string
			Content      []byte
		}{
			{newVersion, "1.1.0", "5", "Bug fixes.", "2025-06-01T12:00:00Z", newContent},
			{oldVersion, "1.0.0", "3", "", "2026-12-01T12:00:00Z", oldContent},
		} {
			hash := sha256.Sum256(c.Content)
			filename := packageName + "-" + c.Version + ".ipa"

			v := app.Versions[i]
			assert.Equal(t, c.ShortVersion, v.Version)
			assert.Equal(t, c.BuildVersion, v.BuildVersion)
			assert.Equal(t, c.Description, v.LocalizedDescription)
			assert.Equal(t, c.Date, v.Date)
			assert.Equal(t, fmt.Sprintf("%s%s/%s/%s/%s", setting.AppURL, url[1:], packageName, c.Version, filename), v.DownloadURL)
			assert.Equal(t, int64(len(c.Content)), v.Size)
			assert.Equal(t, hex.EncodeToString(hash[:]), v.SHA256)
			assert.Equal(t, "15.0", v.MinOSVersion)
		}
	})

	t.Run("DeleteSourceMetadata", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "DELETE", url+"/source.json")
		MakeRequest(t, req, http.StatusUnauthorized)

		req = NewRequest(t, "DELETE", url+"/source.json").
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNoContent)

		req = NewRequest(t, "GET", url+"/source.json")
		MakeRequest(t, req, http.StatusNotFound)

		req = NewRequest(t, "DELETE", url+"/source.json").
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNotFound)
	})

	t.Run("UploadAfterDeleteWithDifferentCase", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		removedName := "org.forgejo.Removed"
		uploadPackage(t, createIPA(t, createInfo(removedName, "1.0.0", "1"), map[string]any{}), newMetadata, false, http.StatusCreated)

		pv, err := packages.GetVersionByNameAndVersion(db.DefaultContext, user.ID, packages.TypeAltStore, removedName, "1.0.0+1")
		require.NoError(t, err)
		require.NoError(t, packages_service.DeletePackageVersionAndReferences(db.DefaultContext, pv))

		content := createIPA(t, createInfo(strings.ToLower(removedName), "1.0.0", "1"), map[string]any{})
		resp := uploadPackage(t, content, newMetadata, false, http.StatusBadRequest)
		assert.Contains(t, resp.Body.String(), "package cleanup task")

		require.NoError(t, packages_cleanup_service.CleanupExpiredData(db.DefaultContext, -1*time.Hour))

		uploadPackage(t, content, newMetadata, false, http.StatusCreated)
	})
}
