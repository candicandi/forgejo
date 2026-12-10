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
	"hash/crc32"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"forgejo.org/models/db"
	"forgejo.org/models/packages"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/json"
	packages_module "forgejo.org/modules/packages"
	altstore_module "forgejo.org/modules/packages/altstore"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/test"
	packages_service "forgejo.org/services/packages"
	packages_cleanup_service "forgejo.org/services/packages/cleanup"
	"forgejo.org/tests"

	"code.forgejo.org/xorm/xorm"
	"github.com/micromdm/plist"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPackageAltStorePAL(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	user := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})

	packageName := "com.example.App"
	packageAuthor := "KN4CK3R"
	packageDescription := "Package Description"
	iconURL := "https://example.com/icon.png"
	marketplaceID := "6740000001"
	newVersion := "1.2.0+42"
	oldVersion := "1.1.0+41"
	variantPath := "variant/0b6f3c2e-1a2b-3c4d-8e9f-0123456789ab.ipa"
	deltaPath := "delta/5d1e7a90-4c3b-3a2d-9f8e-fedcba987654.ipa"

	url := fmt.Sprintf("/api/packages/%s/altstore", user.Name)

	metadata := `{"name":"App","developerName":"` + packageAuthor + `","subtitle":"Package Subtitle","localizedDescription":"` + packageDescription + `","iconURL":"` + iconURL + `","category":"utilities","versionDescription":"Version Description","marketingVersion":"1.2","appPermissions":{"entitlements":["keychain-access-groups"],"privacy":{"NSCameraUsageDescription":"Scan documents."}}}`

	createManifest := func(appleItemID any, bundleID, shortVersion, bundleVersion string, variant, delta []byte) map[string]any {
		return map[string]any{
			"manifestSchemaVersion": "1.0",
			"appleItemId":           appleItemID,
			"bundleId":              bundleID,
			"shortVersionString":    shortVersion,
			"bundleVersion":         bundleVersion,
			"minimumSystemVersions": map[string]any{"ios": "17.4"},
			"variants": []any{map[string]any{
				"publicId":       "0b6f3c2e-1a2b-3c4d-8e9f-0123456789ab",
				"assetPath":      variantPath,
				"variantDetails": map[string]any{"compressedSize": len(variant)},
			}},
			"deltas": []any{map[string]any{
				"publicId":               "5d1e7a90-4c3b-3a2d-9f8e-fedcba987654",
				"assetPath":              deltaPath,
				"targetVariantAssetPath": variantPath,
				"deltaDetails":           map[string]any{"compressedSize": len(delta)},
			}},
		}
	}

	createFiles := func(t *testing.T, manifest map[string]any, signature, variant, delta []byte) map[string][]byte {
		manifestJSON, err := json.Marshal(manifest)
		require.NoError(t, err)
		return map[string][]byte{
			"manifest.json": manifestJSON,
			"signature":     signature,
			variantPath:     variant,
			deltaPath:       delta,
		}
	}

	createADP := func(t *testing.T, root string, files map[string][]byte) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, name := range slices.Sorted(maps.Keys(files)) {
			w, err := zw.Create(root + name)
			require.NoError(t, err)
			_, err = w.Write(files[name])
			require.NoError(t, err)
		}
		require.NoError(t, zw.Close())
		return buf.Bytes()
	}

	createIPA := func(t *testing.T, bundleIdentifier, shortVersion, buildVersion string) []byte {
		infoPlist, err := plist.Marshal(map[string]any{
			"CFBundleIdentifier":         bundleIdentifier,
			"CFBundleShortVersionString": shortVersion,
			"CFBundleVersion":            buildVersion,
			"CFBundleExecutable":         "App",
			"CFBundleName":               "App",
		})
		require.NoError(t, err)
		entitlementsPlist, err := plist.Marshal(map[string]any{})
		require.NoError(t, err)

		var executable bytes.Buffer
		signatureSize := uint32(28 + len(entitlementsPlist))
		require.NoError(t, binary.Write(&executable, binary.LittleEndian, []uint32{0xfeedfacf, 0x0100000c, 0, 2, 1, 16, 0, 0, 0x1d, 16, 48, signatureSize}))
		require.NoError(t, binary.Write(&executable, binary.BigEndian, []uint32{0xfade0cc0, signatureSize, 1, 5, 20, 0xfade7171, signatureSize - 20}))
		executable.Write(entitlementsPlist)

		return createADP(t, "Payload/App.app/", map[string][]byte{
			"Info.plist": infoPlist,
			"App":        executable.Bytes(),
		})
	}

	upload := func(t *testing.T, path string, content []byte, metadata string, metadataAsFile bool, expectedStatus int) *httptest.ResponseRecorder {
		t.Helper()

		var body bytes.Buffer
		mpw := multipart.NewWriter(&body)
		if content != nil {
			part, err := mpw.CreateFormFile("file", "app.zip")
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

		req := NewRequestWithBody(t, "PUT", url+path, &body).
			SetHeader("Content-Type", mpw.FormDataContentType()).
			AddBasicAuth(user.Name)
		return MakeRequest(t, req, expectedStatus)
	}

	signature := []byte("signature")
	newVariant := []byte("variant 1.2.0")
	newDelta := []byte("delta 1.2.0")
	newFiles := createFiles(t, createManifest(marketplaceID, packageName, "1.2.0", "42", newVariant, newDelta), signature, newVariant, newDelta)
	newContent := createADP(t, "", newFiles)

	oldVariant := []byte("variant 1.1.0")
	oldDelta := []byte("delta 1.1.0")
	oldFiles := createFiles(t, createManifest(marketplaceID, packageName, "1.1.0", "41", oldVariant, oldDelta), signature, oldVariant, oldDelta)
	oldContent := createADP(t, "adp/", oldFiles)

	t.Run("SourceNotSet", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "GET", url+"/source.pal.json")
		MakeRequest(t, req, http.StatusNotFound)
	})

	t.Run("Upload", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequestWithBody(t, "PUT", url+"/upload.pal", bytes.NewReader(newContent))
		MakeRequest(t, req, http.StatusUnauthorized)

		upload(t, "/upload.pal", nil, metadata, false, http.StatusBadRequest)
		upload(t, "/upload.pal", newContent, "", false, http.StatusBadRequest)

		withFiles := func(modify func(files map[string][]byte)) []byte {
			files := maps.Clone(newFiles)
			modify(files)
			return createADP(t, "", files)
		}
		withManifest := func(appleItemID any) []byte {
			return createADP(t, "", createFiles(t, createManifest(appleItemID, packageName, "1.2.0", "42", newVariant, newDelta), signature, newVariant, newDelta))
		}

		for name, c := range map[string]struct {
			Content  []byte
			Metadata string
		}{
			"MissingName":            {newContent, strings.Replace(metadata, `"name":"App",`, "", 1)},
			"InvalidAppPermissions":  {newContent, strings.Replace(metadata, "NSCameraUsageDescription", "Camera", 1)},
			"NotZip":                 {newVariant, metadata},
			"NumericAppleItemID":     {withManifest(6740000001), metadata},
			"LeadingZeroAppleItemID": {withManifest("0" + marketplaceID), metadata},
			"MissingDelta":           {withFiles(func(files map[string][]byte) { delete(files, deltaPath) }), metadata},
			"UnexpectedFile":         {withFiles(func(files map[string][]byte) { files["variant/extra.ipa"] = newVariant }), metadata},
			"SizeMismatch":           {withFiles(func(files map[string][]byte) { files[variantPath] = oldDelta }), metadata},
			"CorruptVariant": {func() []byte {
				var buf bytes.Buffer
				zw := zip.NewWriter(&buf)
				for _, name := range slices.Sorted(maps.Keys(newFiles)) {
					content := newFiles[name]
					checksum := crc32.ChecksumIEEE(content)
					if name == variantPath {
						checksum ^= 1
					}
					w, err := zw.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store, CRC32: checksum, CompressedSize64: uint64(len(content)), UncompressedSize64: uint64(len(content))})
					require.NoError(t, err)
					_, err = w.Write(content)
					require.NoError(t, err)
				}
				require.NoError(t, zw.Close())
				return buf.Bytes()
			}(), metadata},
		} {
			t.Run(name, func(t *testing.T) {
				upload(t, "/upload.pal", c.Content, c.Metadata, false, http.StatusBadRequest)
			})
		}

		func() {
			defer test.MockVariableValue(&setting.Packages.LimitSizeAltStorePAL, int64(len(newFiles["manifest.json"])))()
			upload(t, "/upload.pal", newContent, metadata, false, http.StatusForbidden)
		}()

		upload(t, "/upload.pal", newContent, metadata, false, http.StatusCreated)
		upload(t, "/upload.pal", oldContent, metadata+"\n", true, http.StatusCreated)

		pvs, err := packages.GetVersionsByPackageType(db.DefaultContext, user.ID, packages.TypeAltStorePAL)
		require.NoError(t, err)
		assert.Len(t, pvs, 2)

		pv, err := packages.GetVersionByNameAndVersion(db.DefaultContext, user.ID, packages.TypeAltStorePAL, packageName, newVersion)
		require.NoError(t, err)

		pd, err := packages.GetPackageDescriptor(db.DefaultContext, pv)
		require.NoError(t, err)
		assert.NotNil(t, pd.SemVer)
		assert.Equal(t, packageName, pd.Package.Name)
		assert.Equal(t, newVersion, pd.Version.Version)
		assert.IsType(t, &altstore_module.Metadata{}, pd.Metadata)
		m := pd.Metadata.(*altstore_module.Metadata)
		assert.Equal(t, "App", m.Name)
		assert.Equal(t, packageAuthor, m.DeveloperName)
		assert.Equal(t, "1.2.0", m.Version)
		assert.Equal(t, "42", m.BuildVersion)
		assert.Equal(t, marketplaceID, m.MarketplaceID)
		assert.Equal(t, "17.4", m.MinOSVersion)

		files := make(map[string]int64, len(pd.Files))
		for _, pf := range pd.Files {
			files[pf.File.Name] = pf.Blob.Size
			assert.Equal(t, pf.File.Name == "manifest.json", pf.File.IsLead, pf.File.Name)
		}
		assert.Equal(t, map[string]int64{
			"manifest.json": int64(len(newFiles["manifest.json"])),
			"signature":     int64(len(signature)),
			variantPath:     int64(len(newVariant)),
			deltaPath:       int64(len(newDelta)),
		}, files)

		upload(t, "/upload.pal", newContent, metadata, false, http.StatusConflict)

		otherMarketplaceID := createADP(t, "", createFiles(t, createManifest("6740000002", packageName, "1.3.0", "43", newVariant, newDelta), signature, newVariant, newDelta))
		resp := upload(t, "/upload.pal", otherMarketplaceID, metadata, false, http.StatusBadRequest)
		assert.Contains(t, resp.Body.String(), "appleItemId differs from the existing versions")

		otherCase := createADP(t, "", createFiles(t, createManifest(marketplaceID, strings.ToLower(packageName), "1.3.0", "43", newVariant, newDelta), signature, newVariant, newDelta))
		upload(t, "/upload.pal", otherCase, metadata, false, http.StatusBadRequest)
	})

	t.Run("Download", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		for version, files := range map[string]map[string][]byte{newVersion: newFiles, oldVersion: oldFiles} {
			for name, content := range files {
				fileURL := fmt.Sprintf("%s/%s/%s/adp/%s", url, packageName, version, name)

				req := NewRequest(t, "GET", fileURL)
				resp := MakeRequest(t, req, http.StatusOK)
				assert.Equal(t, content, resp.Body.Bytes(), fileURL)

				req = NewRequest(t, "HEAD", fileURL)
				resp = MakeRequest(t, req, http.StatusOK)
				assert.Empty(t, resp.Body.Bytes())
				assert.Equal(t, strconv.Itoa(len(content)), resp.Header().Get("Content-Length"))
			}
		}

		for _, path := range []string{
			fmt.Sprintf("%s/adp/unknown.ipa", newVersion),
			"9.9.9+9/adp/manifest.json",
			fmt.Sprintf("%s/adp/", newVersion),
			fmt.Sprintf("%s/adp", newVersion),
			fmt.Sprintf("%s/manifest.json", newVersion),
		} {
			req := NewRequest(t, "GET", fmt.Sprintf("%s/%s/%s", url, packageName, path))
			MakeRequest(t, req, http.StatusNotFound)
		}
	})

	t.Run("View", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "GET", fmt.Sprintf("/%s/-/packages/altstorepal/%s/%s", user.Name, packageName, newVersion))
		resp := MakeRequest(t, req, http.StatusOK)

		htmlDoc := NewHTMLParser(t, resp.Body)
		htmlDoc.AssertAttrEqual(t, "origin-url", "data-url", url+"/source.pal.json")
		htmlDoc.AssertSelection(t, htmlDoc.FindByTextTrim(".issue-content-left .segment span", packageDescription), true)
		htmlDoc.AssertSelection(t, htmlDoc.FindByTextTrim(".issue-content-right .item", packageAuthor), true)
		htmlDoc.AssertSelection(t, htmlDoc.FindByTextTrim(".issue-content-right .item", marketplaceID), true)
	})

	sourceMetadata := `{"name":"Example Apps","featuredApps":["` + packageName + `"],"news":[{"identifier":"app-1.2","date":"2026-01-01T13:00:00+01:00","title":"Title","caption":"Caption","appID":"` + packageName + `"}]}`

	t.Run("UpdateSourceMetadata", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequestWithBody(t, "PUT", url+"/source.pal.json", strings.NewReader(sourceMetadata))
		MakeRequest(t, req, http.StatusUnauthorized)

		req = NewRequestWithBody(t, "PUT", url+"/source.pal.json", strings.NewReader(`{"name":"Example","apps":[]}`)).
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusBadRequest)

		req = NewRequestWithBody(t, "PUT", url+"/source.pal.json", strings.NewReader(sourceMetadata)).
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNoContent)

		req = NewRequest(t, "GET", url+"/source.json")
		MakeRequest(t, req, http.StatusNotFound)
	})

	t.Run("Source", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		for version, created := range map[string]int64{newVersion: 1748779200, oldVersion: 1796126400} {
			pv, err := packages.GetVersionByNameAndVersion(db.DefaultContext, user.ID, packages.TypeAltStorePAL, packageName, version)
			require.NoError(t, err)
			_, err = db.GetEngine(db.DefaultContext).Exec("UPDATE package_version SET created_unix = ? WHERE id = ?", created, pv.ID)
			require.NoError(t, err)
		}

		req := NewRequest(t, "GET", url+"/source.pal.json")
		resp := MakeRequest(t, req, http.StatusOK)

		assert.Equal(t, "application/json;charset=utf-8", resp.Header().Get("Content-Type"))
		body := resp.Body.String()
		assert.Contains(t, body, `"marketplaceID":"`+marketplaceID+`"`)
		for _, key := range []string{"sha256", "maxOSVersion"} {
			assert.NotContains(t, body, key)
		}

		var source altstore_module.Source
		DecodeJSON(t, resp, &source)

		assert.Equal(t, "Example Apps", source.Name)
		assert.Equal(t, &[]string{packageName}, source.FeaturedApps)
		require.Len(t, source.News, 1)
		assert.Equal(t, "2026-01-01T12:00:00Z", source.News[0].Date)

		require.Len(t, source.Apps, 1)
		app := source.Apps[0]
		assert.Equal(t, packageName, app.BundleIdentifier)
		assert.Equal(t, marketplaceID, app.MarketplaceID)
		assert.Equal(t, "App", app.Name)
		assert.Equal(t, packageAuthor, app.DeveloperName)
		assert.Equal(t, "Package Subtitle", app.Subtitle)
		assert.Equal(t, packageDescription, app.LocalizedDescription)
		assert.Equal(t, iconURL, app.IconURL)
		assert.Equal(t, "utilities", app.Category)
		assert.Equal(t, &altstore_module.AppPermissions{
			Entitlements: []string{"keychain-access-groups"},
			Privacy:      map[string]string{"NSCameraUsageDescription": "Scan documents."},
		}, app.AppPermissions)

		require.Len(t, app.Versions, 2)
		for i, c := range []struct {
			Version      string
			ShortVersion string
			BuildVersion string
			Date         string
			Size         int
		}{
			{newVersion, "1.2.0", "42", "2025-06-01T12:00:00Z", len(newVariant)},
			{oldVersion, "1.1.0", "41", "2026-12-01T12:00:00Z", len(oldVariant)},
		} {
			v := app.Versions[i]
			assert.Equal(t, c.ShortVersion, v.Version)
			assert.Equal(t, c.BuildVersion, v.BuildVersion)
			assert.Equal(t, "1.2", v.MarketingVersion)
			assert.Equal(t, "Version Description", v.LocalizedDescription)
			assert.Equal(t, c.Date, v.Date)
			assert.Equal(t, fmt.Sprintf("%s%s/%s/%s/adp", setting.AppURL, url[1:], packageName, c.Version), v.DownloadURL)
			assert.Equal(t, int64(c.Size), v.Size)
			assert.Equal(t, "17.4", v.MinOSVersion)
		}
	})

	t.Run("Classic", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		classicMetadata := `{"developerName":"` + packageAuthor + `","localizedDescription":"` + packageDescription + `","iconURL":"` + iconURL + `"}`
		classicContent := createIPA(t, packageName, "1.2.0", "42")
		upload(t, "/upload", classicContent, classicMetadata, false, http.StatusCreated)

		adpContent := createIPA(t, "adp.example", "1.0", "1")
		upload(t, "/upload", adpContent, classicMetadata, false, http.StatusCreated)

		for path, content := range map[string][]byte{
			fmt.Sprintf("%s/%s/%s-%s.ipa", packageName, newVersion, packageName, newVersion): classicContent,
			"adp.example/1.0+1/adp.example-1.0+1.ipa":                                        adpContent,
			fmt.Sprintf("%s/%s/adp/manifest.json", packageName, newVersion):                  newFiles["manifest.json"],
		} {
			req := NewRequest(t, "GET", url+"/"+path)
			resp := MakeRequest(t, req, http.StatusOK)
			assert.Equal(t, content, resp.Body.Bytes(), path)
		}

		req := NewRequest(t, "GET", fmt.Sprintf("%s/%s/%s/adp", url, packageName, newVersion))
		MakeRequest(t, req, http.StatusNotFound)

		req = NewRequestWithBody(t, "PUT", url+"/source.json", strings.NewReader(`{"name":"Example"}`)).
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNoContent)

		req = NewRequest(t, "GET", url+"/source.json")
		resp := MakeRequest(t, req, http.StatusOK)
		assert.NotContains(t, resp.Body.String(), "marketplaceID")

		var classicSource altstore_module.Source
		DecodeJSON(t, resp, &classicSource)
		assert.Equal(t, "Example", classicSource.Name)
		require.Len(t, classicSource.Apps, 2)
		assert.Equal(t, "adp.example", classicSource.Apps[0].BundleIdentifier)
		assert.Equal(t, packageName, classicSource.Apps[1].BundleIdentifier)
		require.Len(t, classicSource.Apps[1].Versions, 1)
		assert.Equal(t, "42", classicSource.Apps[1].Versions[0].BuildVersion)

		req = NewRequest(t, "GET", url+"/source.pal.json")
		resp = MakeRequest(t, req, http.StatusOK)

		var source altstore_module.Source
		DecodeJSON(t, resp, &source)
		assert.Equal(t, "Example Apps", source.Name)
		require.Len(t, source.Apps, 1)
		assert.Len(t, source.Apps[0].Versions, 2)
	})

	t.Run("DeleteSourceMetadata", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		req := NewRequest(t, "DELETE", url+"/source.pal.json")
		MakeRequest(t, req, http.StatusUnauthorized)

		req = NewRequest(t, "DELETE", url+"/source.pal.json").
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNoContent)

		req = NewRequest(t, "GET", url+"/source.pal.json")
		MakeRequest(t, req, http.StatusNotFound)

		req = NewRequest(t, "DELETE", url+"/source.pal.json").
			AddBasicAuth(user.Name)
		MakeRequest(t, req, http.StatusNotFound)

		req = NewRequest(t, "GET", url+"/source.json")
		MakeRequest(t, req, http.StatusOK)
	})

	t.Run("FailedUpload", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		quotaName := "com.example.Quota"
		quotaSignature := []byte("signature " + quotaName)
		quotaDelta := bytes.Repeat([]byte{0}, 1500)
		quotaFiles := createFiles(t, createManifest(marketplaceID, quotaName, "1.0", "1", newVariant, quotaDelta), quotaSignature, newVariant, quotaDelta)
		quotaContent := createADP(t, "", quotaFiles)
		require.Greater(t, len(quotaSignature)+len(newVariant)+len(quotaDelta), len(quotaContent))

		totalSize, err := packages.CalculateFileSize(db.DefaultContext, &packages.PackageFileSearchOptions{OwnerID: user.ID})
		require.NoError(t, err)

		func() {
			defer test.MockVariableValue(&setting.Packages.LimitTotalOwnerSize, totalSize+int64(len(quotaContent)))()

			upload(t, "/upload.pal", quotaContent, metadata, false, http.StatusForbidden)
		}()

		_, err = packages.GetPackageByName(db.DefaultContext, user.ID, packages.TypeAltStorePAL, quotaName)
		require.ErrorIs(t, err, packages.ErrPackageNotExist)

		hash := sha256.Sum256(quotaSignature)
		hashSHA256 := hex.EncodeToString(hash[:])
		unittest.AssertNotExistsBean(t, &packages.PackageBlob{HashSHA256: hashSHA256})
		require.Error(t, packages_module.NewContentStore().Has(packages_module.BlobHash256Key(hashSHA256)))

		req := NewRequest(t, "GET", fmt.Sprintf("%s/%s/%s/adp/%s", url, packageName, newVersion, variantPath))
		resp := MakeRequest(t, req, http.StatusOK)
		assert.Equal(t, newVariant, resp.Body.Bytes())

		upload(t, "/upload.pal", quotaContent, metadata, false, http.StatusCreated)

		unittest.AssertExistsAndLoadBean(t, &packages.PackageBlob{HashSHA256: hashSHA256})
		require.NoError(t, packages_module.NewContentStore().Has(packages_module.BlobHash256Key(hashSHA256)))
	})

	t.Run("FailedTransaction", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		transactionName := "com.example.Transaction"
		transactionSignature := []byte("signature " + transactionName)
		transactionVariant := []byte("variant " + transactionName)

		signatureBuf, err := packages_module.CreateHashedBufferFromReader(bytes.NewReader(transactionSignature))
		require.NoError(t, err)
		defer signatureBuf.Close()
		variantBuf, err := packages_module.CreateHashedBufferFromReader(bytes.NewReader(transactionVariant))
		require.NoError(t, err)
		defer variantBuf.Close()

		existingHash := sha256.Sum256(signature)
		_, err = packages_service.CreatePackageAndAddFiles(
			db.DefaultContext,
			&packages_service.PackageCreationInfo{
				PackageInfo: packages_service.PackageInfo{
					Owner:       user,
					PackageType: packages.TypeAltStorePAL,
					Name:        transactionName,
					Version:     "1.0+1",
				},
				Creator:  user,
				Metadata: &altstore_module.Metadata{},
			},
			[]*packages_service.PackageFileCreationInfo{
				{PackageFileInfo: packages_service.PackageFileInfo{Filename: "signature"}, Creator: user, Data: signatureBuf},
				{PackageFileInfo: packages_service.PackageFileInfo{Filename: variantPath}, Creator: user, Data: &conflictingBlobReader{HashedBuffer: variantBuf, hashSHA256: existingHash[:]}},
			},
		)
		require.ErrorIs(t, err, xorm.ErrUniqueConstraintViolation)

		_, err = packages.GetPackageByName(db.DefaultContext, user.ID, packages.TypeAltStorePAL, transactionName)
		require.ErrorIs(t, err, packages.ErrPackageNotExist)

		hash := sha256.Sum256(transactionSignature)
		hashSHA256 := hex.EncodeToString(hash[:])
		unittest.AssertNotExistsBean(t, &packages.PackageBlob{HashSHA256: hashSHA256})
		require.Error(t, packages_module.NewContentStore().Has(packages_module.BlobHash256Key(hashSHA256)))
	})

	t.Run("UploadAfterDeleteWithDifferentCase", func(t *testing.T) {
		defer tests.PrintCurrentTest(t)()

		removedName := "com.example.Removed"
		upload(t, "/upload.pal", createADP(t, "", createFiles(t, createManifest(marketplaceID, removedName, "1.0", "1", newVariant, newDelta), signature, newVariant, newDelta)), metadata, false, http.StatusCreated)

		pv, err := packages.GetVersionByNameAndVersion(db.DefaultContext, user.ID, packages.TypeAltStorePAL, removedName, "1.0+1")
		require.NoError(t, err)
		require.NoError(t, packages_service.DeletePackageVersionAndReferences(db.DefaultContext, pv))

		content := createADP(t, "", createFiles(t, createManifest(marketplaceID, strings.ToLower(removedName), "1.0", "1", newVariant, newDelta), signature, newVariant, newDelta))
		resp := upload(t, "/upload.pal", content, metadata, false, http.StatusBadRequest)
		assert.Contains(t, resp.Body.String(), "package cleanup task")

		require.NoError(t, packages_cleanup_service.CleanupExpiredData(db.DefaultContext, -1*time.Hour))

		upload(t, "/upload.pal", content, metadata, false, http.StatusCreated)
	})
}

type conflictingBlobReader struct {
	*packages_module.HashedBuffer
	hashSHA256 []byte
}

func (r *conflictingBlobReader) Sums() (hashMD5, hashSHA1, hashSHA256, hashSHA512, hashBlake2b []byte) {
	hashMD5, hashSHA1, hashSHA256, hashSHA512, hashBlake2b = r.HashedBuffer.Sums()
	if r.hashSHA256 != nil {
		hashSHA256, r.hashSHA256 = r.hashSHA256, nil
	}
	return hashMD5, hashSHA1, hashSHA256, hashSHA512, hashBlake2b
}
