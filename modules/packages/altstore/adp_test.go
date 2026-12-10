// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"testing"

	"forgejo.org/modules/json"
	"forgejo.org/modules/util"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	marketplaceID = "6740000001"
	variantPath   = "variant/0b6f3c2e-1a2b-3c4d-8e9f-0123456789ab.ipa"
	deltaPath     = "delta/5d1e7a90-4c3b-3a2d-9f8e-fedcba987654.ipa"
	palMetadata   = `{"name":"App","developerName":"` + packageAuthor + `","localizedDescription":"` + packageDescription + `","iconURL":"` + packageIconURL + `"}`
)

var (
	signatureContent = []byte("signature")
	variantContent   = []byte("variant content")
	deltaContent     = []byte("delta content")
)

func adpAssetDetailsData(content []byte) map[string]any {
	return map[string]any{
		"compressedSize":   len(content),
		"uncompressedSize": 4 * len(content),
		"hashes": []any{map[string]any{
			"algorithm":               "sha256",
			"chunkSize":               4096,
			"encryptedChunkDigests":   []any{strings.Repeat("a", 64)},
			"unencryptedChunkDigests": []any{strings.Repeat("b", 64)},
		}},
	}
}

func adpManifestData() map[string]any {
	installTargets := []any{map[string]any{"device": "iPhone15,2", "os": "17.4"}}
	return map[string]any{
		"manifestSchemaVersion":       "1.0",
		"distributionPackageRevision": 2,
		"appleItemId":                 marketplaceID,
		"bundleId":                    bundleIdentifier,
		"shortVersionString":          "1.2.0",
		"bundleVersion":               "42",
		"appleVersionId":              "890000002",
		"platforms":                   []any{"ios"},
		"minimumSystemVersions":       map[string]any{"ios": "17.4"},
		"requiredDeviceCapabilities":  []any{"arm64"},
		"appInstallDeterminants":      []any{},
		"hasMessagesExtension":        false,
		"isLaunchProhibited":          false,
		"variants": []any{map[string]any{
			"publicId":       "0b6f3c2e-1a2b-3c4d-8e9f-0123456789ab",
			"assetPath":      variantPath,
			"installTargets": installTargets,
			"variantDetails": adpAssetDetailsData(variantContent),
		}},
		"deltas": []any{map[string]any{
			"publicId":               "5d1e7a90-4c3b-3a2d-9f8e-fedcba987654",
			"assetPath":              deltaPath,
			"sourceVariant":          map[string]any{"installTargets": installTargets, "appleVersionId": "890000001", "version": "1.1.0"},
			"targetVariantAssetPath": variantPath,
			"deltaDetails":           adpAssetDetailsData(deltaContent),
		}},
	}
}

func adpVariant(manifest map[string]any, i int) map[string]any {
	return manifest["variants"].([]any)[i].(map[string]any)
}

func marshalManifest(t *testing.T, manifest map[string]any) []byte {
	data, err := json.Marshal(manifest)
	require.NoError(t, err)
	return data
}

func createADPFiles(t *testing.T, manifest map[string]any) map[string][]byte {
	return map[string][]byte{
		adpManifestName:  marshalManifest(t, manifest),
		adpSignatureName: signatureContent,
		variantPath:      variantContent,
		deltaPath:        deltaContent,
	}
}

func withManifest(t *testing.T, modify func(manifest map[string]any)) map[string][]byte {
	manifest := adpManifestData()
	modify(manifest)
	return createADPFiles(t, manifest)
}

func wrapFiles(dir string, files map[string][]byte) map[string][]byte {
	wrapped := make(map[string][]byte, len(files))
	for name, content := range files {
		wrapped[dir+name] = content
	}
	return wrapped
}

func parseADP(t *testing.T, files map[string][]byte, metadata string, rawFiles ...rawFile) (*Package, error) {
	data := createIPA(t, files, rawFiles...)
	return ParseADP(bytes.NewReader(data), int64(len(data)), strings.NewReader(metadata))
}

type fileContent struct {
	Name    string
	Size    int64
	Content string
}

func readContents(t *testing.T, files []*ADPFile) []fileContent {
	contents := make([]fileContent, 0, len(files))
	for _, f := range files {
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		contents = append(contents, fileContent{Name: f.Name, Size: f.Size, Content: string(data)})
	}
	return contents
}

func storedRawFile(name string, content []byte, checksum uint32) rawFile {
	return rawFile{
		header: &zip.FileHeader{
			Name:               name,
			Method:             zip.Store,
			CRC32:              checksum,
			CompressedSize64:   uint64(len(content)),
			UncompressedSize64: uint64(len(content)),
		},
		content: content,
	}
}

func TestParseADP(t *testing.T) {
	expectedContents := func(manifest []byte) []fileContent {
		return []fileContent{
			{Name: adpSignatureName, Size: int64(len(signatureContent)), Content: string(signatureContent)},
			{Name: variantPath, Size: int64(len(variantContent)), Content: string(variantContent)},
			{Name: deltaPath, Size: int64(len(deltaContent)), Content: string(deltaContent)},
			{Name: adpManifestName, Size: int64(len(manifest)), Content: string(manifest)},
		}
	}

	t.Run("Root", func(t *testing.T) {
		files := createADPFiles(t, adpManifestData())

		p, err := parseADP(t, files, palMetadata+"\n")
		require.NoError(t, err)
		assert.Equal(t, bundleIdentifier, p.Name)
		assert.Equal(t, "1.2.0+42", p.Version)
		assert.Equal(t, &Metadata{
			BundleIdentifier:     bundleIdentifier,
			Version:              "1.2.0",
			BuildVersion:         "42",
			MarketplaceID:        marketplaceID,
			Name:                 "App",
			DeveloperName:        packageAuthor,
			LocalizedDescription: packageDescription,
			IconURL:              packageIconURL,
			MinOSVersion:         "17.4",
			Size:                 int64(len(variantContent)),
		}, p.Metadata)
		assert.Equal(t, expectedContents(files[adpManifestName]), readContents(t, p.Files))
	})

	t.Run("Hash", func(t *testing.T) {
		files := createADPFiles(t, adpManifestData())

		p, err := parseADP(t, files, palMetadata)
		require.NoError(t, err)
		for _, f := range p.Files {
			h, err := f.Hash()
			require.NoError(t, err)
			data, err := io.ReadAll(h)
			require.NoError(t, err)
			require.NoError(t, h.Close())

			_, _, hashSHA256, _, _ := h.Sums()
			expected := sha256.Sum256(files[f.Name])
			assert.Equal(t, files[f.Name], data, f.Name)
			assert.Equal(t, int64(len(data)), h.Size(), f.Name)
			assert.Equal(t, expected[:], hashSHA256, f.Name)
			assert.Equal(t, f.Name == adpManifestName, f.IsLead, f.Name)
		}
	})

	t.Run("Wrapped", func(t *testing.T) {
		files := wrapFiles("App/", createADPFiles(t, adpManifestData()))
		files["App/"] = nil
		files["App/variant/"] = nil
		files["App/delta/"] = nil

		p, err := parseADP(t, files, palMetadata)
		require.NoError(t, err)
		assert.Equal(t, "1.2.0+42", p.Version)
		assert.Equal(t, expectedContents(files["App/"+adpManifestName]), readContents(t, p.Files))
	})

	t.Run("MinimalManifest", func(t *testing.T) {
		manifest := map[string]any{
			"appleItemId":        marketplaceID,
			"bundleId":           bundleIdentifier,
			"shortVersionString": "2.0",
			"bundleVersion":      "2024.1.5",
			"variants":           []any{map[string]any{"assetPath": variantPath, "variantDetails": map[string]any{"compressedSize": len(variantContent)}}},
			"unknownKey":         map[string]any{"nested": true},
		}
		files := createADPFiles(t, manifest)
		delete(files, deltaPath)

		p, err := parseADP(t, files, palMetadata)
		require.NoError(t, err)
		assert.Equal(t, "2.0+2024.1.5", p.Version)
		assert.Empty(t, p.Metadata.MinOSVersion)
		assert.Equal(t, []fileContent{
			{Name: adpSignatureName, Size: int64(len(signatureContent)), Content: string(signatureContent)},
			{Name: variantPath, Size: int64(len(variantContent)), Content: string(variantContent)},
			{Name: adpManifestName, Size: int64(len(files[adpManifestName])), Content: string(files[adpManifestName])},
		}, readContents(t, p.Files))
	})

	t.Run("MultipleVariants", func(t *testing.T) {
		largeVariantPath := "variant/LARGE_variant-2.ipa"
		largeVariantContent := []byte("large variant content")
		files := withManifest(t, func(manifest map[string]any) {
			manifest["variants"] = append(manifest["variants"].([]any), map[string]any{
				"assetPath":      largeVariantPath,
				"variantDetails": map[string]any{"compressedSize": len(largeVariantContent)},
			})
			manifest["deltas"] = []any{}
		})
		delete(files, deltaPath)
		files[largeVariantPath] = largeVariantContent

		p, err := parseADP(t, files, palMetadata)
		require.NoError(t, err)
		assert.Equal(t, int64(len(largeVariantContent)), p.Metadata.Size)
		names := make([]string, 0, len(p.Files))
		for _, f := range p.Files {
			names = append(names, f.Name)
		}
		assert.Equal(t, []string{adpSignatureName, variantPath, largeVariantPath, adpManifestName}, names)
	})

	t.Run("FullMetadata", func(t *testing.T) {
		p, err := parseADP(t, createADPFiles(t, adpManifestData()), `{
			"name": "Example",
			"developerName": "KN4CK3R",
			"subtitle": "Package Subtitle",
			"localizedDescription": "Package Description",
			"iconURL": "https://example.com/icon.png",
			"tintColor": "f54f32",
			"category": "utilities",
			"screenshots": {
				"iphone": [{"imageURL": "https://example.com/1.png"}],
				"ipad": [{"imageURL": "https://example.com/1.png", "width": 2064, "height": 2752}]
			},
			"beta": true,
			"versionDescription": "Bug fixes.",
			"marketingVersion": "1.2",
			"appPermissions": {
				"entitlements": ["keychain-access-groups", "com.apple.developer.associated-domains", "keychain-access-groups"],
				"privacy": {"NSCameraUsageDescription": "Scan documents."}
			}
		}`)
		require.NoError(t, err)
		assert.Equal(t, &Metadata{
			BundleIdentifier:     bundleIdentifier,
			Version:              "1.2.0",
			BuildVersion:         "42",
			MarketplaceID:        marketplaceID,
			Name:                 "Example",
			DeveloperName:        packageAuthor,
			Subtitle:             "Package Subtitle",
			LocalizedDescription: packageDescription,
			IconURL:              packageIconURL,
			TintColor:            "#F54F32",
			Category:             "utilities",
			Screenshots: &Screenshots{
				IPhone: []Screenshot{{ImageURL: "https://example.com/1.png"}},
				IPad:   []Screenshot{{ImageURL: "https://example.com/1.png", Width: 2064, Height: 2752}},
			},
			Beta:               true,
			VersionDescription: "Bug fixes.",
			MarketingVersion:   "1.2",
			MinOSVersion:       "17.4",
			Size:               int64(len(variantContent)),
			Entitlements:       []string{"com.apple.developer.associated-domains", "keychain-access-groups"},
			Privacy:            map[string]string{"NSCameraUsageDescription": "Scan documents."},
		}, p.Metadata)
	})

	t.Run("StoredMetadata", func(t *testing.T) {
		p, err := parseADP(t, createADPFiles(t, adpManifestData()), palMetadata)
		require.NoError(t, err)
		data, err := json.Marshal(p.Metadata)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"marketplace_id":"6740000001"`)
		assert.NotContains(t, string(data), "max_os_version")

		data, err = json.Marshal(&Metadata{BundleIdentifier: bundleIdentifier})
		require.NoError(t, err)
		assert.NotContains(t, string(data), "marketplace_id")
	})

	t.Run("InvalidMetadata", func(t *testing.T) {
		files := createADPFiles(t, adpManifestData())

		for name, metadata := range map[string]string{
			"Empty":                       ``,
			"MissingName":                 `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png"}`,
			"MissingDeveloperName":        `{"name":"App","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png"}`,
			"MissingLocalizedDescription": `{"name":"App","developerName":"KN4CK3R","iconURL":"https://example.com/icon.png"}`,
			"MissingIconURL":              `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description"}`,
			"UnknownAppPermission":        `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"network":[]}}`,
			"EmptyEntitlement":            `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"entitlements":[""]}}`,
			"InvalidUsageDescriptionKey":  `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"privacy":{"Camera":"Scan documents."}}}`,
			"EmptyUsageDescription":       `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"privacy":{"NSCameraUsageDescription":""}}}`,
			"MaxOSVersion":                `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","maxOSVersion":"18.1"}`,
			"UnknownKey":                  `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","marketplaceID":"6740000001"}`,
			"InvalidTintColor":            `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","tintColor":"#FFF"}`,
			"IPadScreenshotWithoutSize":   `{"name":"App","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"ipad":[{"imageURL":"https://example.com/1.png"}]}}`,
			"TrailingGarbage":             palMetadata + "garbage",
		} {
			t.Run(name, func(t *testing.T) {
				p, err := parseADP(t, files, metadata)
				assert.Nil(t, p)
				require.ErrorIs(t, err, util.ErrInvalidArgument)
			})
		}

		p, err := parseADP(t, files, `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png"}`)
		assert.Nil(t, p)
		require.EqualError(t, err, "name, developerName and localizedDescription are required")
	})

	t.Run("InvalidArchive", func(t *testing.T) {
		withVariant := func(modify func(variant map[string]any)) map[string][]byte {
			return withManifest(t, func(manifest map[string]any) { modify(adpVariant(manifest, 0)) })
		}
		withFile := func(name string, content []byte) map[string][]byte {
			files := createADPFiles(t, adpManifestData())
			files[name] = content
			return files
		}
		withoutFile := func(name string) map[string][]byte {
			files := createADPFiles(t, adpManifestData())
			delete(files, name)
			return files
		}
		withAssetPath := func(assetPath string) map[string][]byte {
			files := withVariant(func(variant map[string]any) { variant["assetPath"] = assetPath })
			delete(files, variantPath)
			files[assetPath] = variantContent
			return files
		}
		appleItemIDError := util.NewInvalidArgumentErrorf("appleItemId is invalid").Error()
		cases := []struct {
			name     string
			files    map[string][]byte
			rawFiles []rawFile
			expected string
		}{
			{name: "MissingManifest", files: withoutFile(adpManifestName), expected: "manifest.json is missing"},
			{name: "EmptyArchive", files: map[string][]byte{}, expected: "manifest.json is missing"},
			{name: "OnlyDirectories", files: map[string][]byte{"App/": nil}, expected: "manifest.json is missing"},
			{name: "UppercaseManifest", files: func() map[string][]byte {
				files := withoutFile(adpManifestName)
				files["Manifest.json"] = marshalManifest(t, adpManifestData())
				return files
			}(), expected: "manifest.json is missing"},
			{name: "NestedTwice", files: wrapFiles("App/Payload/", createADPFiles(t, adpManifestData())), expected: "manifest.json is missing"},
			{name: "AbsolutePaths", files: wrapFiles("/", createADPFiles(t, adpManifestData())), expected: "manifest.json is missing"},
			{name: "MultipleTopLevelDirectories", files: wrapFiles("App/", createADPFiles(t, adpManifestData())), rawFiles: []rawFile{storedRawFile("__MACOSX/App/._manifest.json", []byte("AppleDouble"), crc32.ChecksumIEEE([]byte("AppleDouble")))}, expected: "manifest.json is missing"},
			{name: "WrappedWithRootFile", files: wrapFiles("App/", createADPFiles(t, adpManifestData())), rawFiles: []rawFile{storedRawFile(".DS_Store", []byte("DS_Store"), crc32.ChecksumIEEE([]byte("DS_Store")))}, expected: "manifest.json is missing"},
			{name: "InvalidManifest", files: withFile(adpManifestName, []byte("manifest")), expected: "manifest.json is invalid"},
			{name: "ManifestWithTrailingData", files: withFile(adpManifestName, append(marshalManifest(t, adpManifestData()), "{}"...)), expected: "manifest.json is invalid"},
			{name: "NumericAppleItemID", files: withManifest(t, func(manifest map[string]any) { manifest["appleItemId"] = 6740000001 }), expected: "manifest.json is invalid"},
			{name: "NegativeCompressedSize", files: withVariant(func(variant map[string]any) {
				variant["variantDetails"].(map[string]any)["compressedSize"] = -1
			}), expected: "manifest.json is invalid"},
			{name: "FractionalCompressedSize", files: withVariant(func(variant map[string]any) {
				variant["variantDetails"].(map[string]any)["compressedSize"] = 1.5
			}), expected: "manifest.json is invalid"},
			{name: "MissingAppleItemID", files: withManifest(t, func(manifest map[string]any) { delete(manifest, "appleItemId") }), expected: appleItemIDError},
			{name: "ZeroAppleItemID", files: withManifest(t, func(manifest map[string]any) { manifest["appleItemId"] = "0" }), expected: appleItemIDError},
			{name: "LeadingZeroAppleItemID", files: withManifest(t, func(manifest map[string]any) { manifest["appleItemId"] = "0" + marketplaceID }), expected: appleItemIDError},
			{name: "SignedAppleItemID", files: withManifest(t, func(manifest map[string]any) { manifest["appleItemId"] = "+" + marketplaceID }), expected: appleItemIDError},
			{name: "NonDigitAppleItemID", files: withManifest(t, func(manifest map[string]any) { manifest["appleItemId"] = "674000000a" }), expected: appleItemIDError},
			{name: "OverflowingAppleItemID", files: withManifest(t, func(manifest map[string]any) { manifest["appleItemId"] = "18446744073709551616" }), expected: appleItemIDError},
			{name: "MissingBundleID", files: withManifest(t, func(manifest map[string]any) { delete(manifest, "bundleId") }), expected: ErrInvalidBundleIdentifier.Error()},
			{name: "InvalidBundleID", files: withManifest(t, func(manifest map[string]any) { manifest["bundleId"] = "com.example/App" }), expected: ErrInvalidBundleIdentifier.Error()},
			{name: "MissingShortVersionString", files: withManifest(t, func(manifest map[string]any) { delete(manifest, "shortVersionString") }), expected: ErrInvalidVersion.Error()},
			{name: "MissingBundleVersion", files: withManifest(t, func(manifest map[string]any) { delete(manifest, "bundleVersion") }), expected: ErrInvalidVersion.Error()},
			{name: "InvalidCombinedVersion", files: withManifest(t, func(manifest map[string]any) { manifest["bundleVersion"] = "1.0+5" }), expected: ErrInvalidVersion.Error()},
			{name: "VersionTooLong", files: withManifest(t, func(manifest map[string]any) {
				manifest["bundleId"] = strings.Repeat("a", maxFilenameSize-len("-1.2.0+42.ipa")+1)
			}), expected: "bundle identifier and version must not exceed 250 bytes in total"},
			{name: "InvalidMinimumOSVersion", files: withManifest(t, func(manifest map[string]any) {
				manifest["minimumSystemVersions"] = map[string]any{"ios": "17.x"}
			}), expected: "minimumSystemVersions.ios is invalid"},
			{name: "MissingVariants", files: withManifest(t, func(manifest map[string]any) { delete(manifest, "variants") }), expected: "variants is missing"},
			{name: "EmptyVariants", files: withManifest(t, func(manifest map[string]any) { manifest["variants"] = []any{} }), expected: "variants is missing"},
			{name: "MissingSignature", files: withoutFile(adpSignatureName), expected: "signature is missing"},
			{name: "EmptySignature", files: withFile(adpSignatureName, nil), expected: "signature is missing"},
			{name: "ParentDirectoryAssetPath", files: withAssetPath("variant/../signature"), expected: `assetPath "variant/../signature" is invalid`},
			{name: "RelativeAssetPath", files: withAssetPath("../variant/a.ipa"), expected: `assetPath "../variant/a.ipa" is invalid`},
			{name: "NestedAssetPath", files: withAssetPath("variant/a/b.ipa"), expected: `assetPath "variant/a/b.ipa" is invalid`},
			{name: "AssetPathWithPipe", files: withAssetPath("variant/a|b.ipa"), expected: `assetPath "variant/a|b.ipa" is invalid`},
			{name: "AssetPathWithPercent", files: withAssetPath("variant/a%20b.ipa"), expected: `assetPath "variant/a%20b.ipa" is invalid`},
			{name: "HiddenAssetPath", files: withAssetPath("variant/.a.ipa"), expected: `assetPath "variant/.a.ipa" is invalid`},
			{name: "AssetPathWithoutExtension", files: withAssetPath("variant/a"), expected: `assetPath "variant/a" is invalid`},
			{name: "RootAssetPath", files: withAssetPath("a.ipa"), expected: `assetPath "a.ipa" is invalid`},
			{name: "VariantInDeltaDirectory", files: withAssetPath("delta/a.ipa"), expected: `assetPath "delta/a.ipa" is invalid`},
			{name: "AssetPathTooLong", files: withAssetPath("variant/" + strings.Repeat("a", maxFilenameSize-len("variant/.ipa")+1) + ".ipa"), expected: fmt.Sprintf("assetPath %q is invalid", "variant/"+strings.Repeat("a", maxFilenameSize-len("variant/.ipa")+1)+".ipa")},
			{name: "DuplicateAssetPath", files: withManifest(t, func(manifest map[string]any) {
				manifest["variants"] = append(manifest["variants"].([]any), map[string]any{
					"assetPath":      "variant/0B6F3C2E-1A2B-3C4D-8E9F-0123456789AB.ipa",
					"variantDetails": map[string]any{"compressedSize": len(variantContent)},
				})
			}), expected: `duplicate assetPath "variant/0B6F3C2E-1A2B-3C4D-8E9F-0123456789AB.ipa"`},
			{name: "MissingVariant", files: withoutFile(variantPath), expected: variantPath + " is missing"},
			{name: "MissingDelta", files: withoutFile(deltaPath), expected: deltaPath + " is missing"},
			{name: "AssetPathCaseMismatch", files: func() map[string][]byte {
				files := withoutFile(variantPath)
				files[strings.ToUpper(variantPath)] = variantContent
				return files
			}(), expected: variantPath + " is missing"},
			{name: "VariantSizeMismatch", files: withVariant(func(variant map[string]any) {
				variant["variantDetails"].(map[string]any)["compressedSize"] = len(variantContent) + 1
			}), expected: "size of " + variantPath + " is invalid"},
			{name: "MissingVariantSize", files: withVariant(func(variant map[string]any) { delete(variant, "variantDetails") }), expected: "size of " + variantPath + " is invalid"},
			{name: "DeltaSizeMismatch", files: withFile(deltaPath, []byte("delta")), expected: "size of " + deltaPath + " is invalid"},
			{name: "UnexpectedFile", files: withFile(".DS_Store", []byte("DS_Store")), expected: `unexpected ".DS_Store"`},
			{name: "UnexpectedVariant", files: withFile("variant/other.ipa", variantContent), expected: `unexpected "variant/other.ipa"`},
			{name: "UnexpectedWrappedFile", files: func() map[string][]byte {
				files := wrapFiles("App/", createADPFiles(t, adpManifestData()))
				files["App/.DS_Store"] = []byte("DS_Store")
				return files
			}(), expected: `unexpected "App/.DS_Store"`},
			{name: "DuplicateFile", files: createADPFiles(t, adpManifestData()), rawFiles: []rawFile{storedRawFile("Signature", signatureContent, crc32.ChecksumIEEE(signatureContent))}, expected: `duplicate "Signature"`},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				p, err := parseADP(t, c.files, palMetadata, c.rawFiles...)
				assert.Nil(t, p)
				require.ErrorIs(t, err, util.ErrInvalidArgument)
				require.EqualError(t, err, c.expected)
			})
		}

		t.Run("NotAZip", func(t *testing.T) {
			p, err := ParseADP(strings.NewReader("not a zip"), int64(len("not a zip")), strings.NewReader(palMetadata))
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
		})

		t.Run("TooManyFiles", func(t *testing.T) {
			files := createADPFiles(t, adpManifestData())
			for i := len(files); i <= maxADPFiles; i++ {
				files[fmt.Sprintf("variant/%d/", i)] = nil
			}

			p, err := parseADP(t, files, palMetadata)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "archive must not contain more than 1024 files")
		})

		t.Run("ManifestTooLarge", func(t *testing.T) {
			p, err := parseADP(t, withoutFile(adpManifestName), palMetadata, rawFile{header: &zip.FileHeader{Name: adpManifestName, UncompressedSize64: maxJSONSize + 1}})
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "manifest.json is too large")
		})

		t.Run("SignatureTooLarge", func(t *testing.T) {
			p, err := parseADP(t, withoutFile(adpSignatureName), palMetadata, rawFile{header: &zip.FileHeader{Name: adpSignatureName, UncompressedSize64: maxSignatureSize + 1}})
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "signature is too large")
		})

		t.Run("AssetsTooLarge", func(t *testing.T) {
			const declaredSize = 1 << 40
			files := withVariant(func(variant map[string]any) {
				variant["variantDetails"].(map[string]any)["compressedSize"] = declaredSize
			})
			delete(files, variantPath)
			data := createIPA(t, files, rawFile{header: &zip.FileHeader{Name: variantPath, Method: zip.Deflate, UncompressedSize64: declaredSize}})

			p, err := ParseADP(bytes.NewReader(data), int64(len(data)), strings.NewReader(palMetadata))
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "variants and deltas are too large")
		})

		t.Run("CorruptManifest", func(t *testing.T) {
			manifest := marshalManifest(t, adpManifestData())
			p, err := parseADP(t, withoutFile(adpManifestName), palMetadata, storedRawFile(adpManifestName, manifest, crc32.ChecksumIEEE(manifest)^1))
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "manifest.json is invalid: zip: checksum error")
		})
	})

	t.Run("CorruptAsset", func(t *testing.T) {
		cases := []struct {
			name     string
			file     rawFile
			expected string
		}{
			{name: "Checksum", file: storedRawFile(variantPath, variantContent, crc32.ChecksumIEEE(variantContent)^1), expected: variantPath + " is invalid: zip: checksum error"},
			{name: "UnsupportedCompressionMethod", file: func() rawFile {
				f := storedRawFile(variantPath, variantContent, crc32.ChecksumIEEE(variantContent))
				f.header.Method = 99
				return f
			}(), expected: variantPath + " is invalid: zip: unsupported compression algorithm"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				files := createADPFiles(t, adpManifestData())
				delete(files, variantPath)

				p, err := parseADP(t, files, palMetadata, c.file)
				require.NoError(t, err)

				rc, err := p.Files[1].Open()
				if err == nil {
					_, err = io.ReadAll(rc)
					require.NoError(t, rc.Close())
				}
				require.ErrorIs(t, err, util.ErrInvalidArgument)
				require.EqualError(t, err, c.expected)

				h, err := p.Files[1].Hash()
				assert.Nil(t, h)
				require.ErrorIs(t, err, util.ErrInvalidArgument)
				require.EqualError(t, err, c.expected)
			})
		}
	})
}
