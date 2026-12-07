// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"forgejo.org/modules/charset"
	"forgejo.org/modules/packages"
	"forgejo.org/modules/util"

	"github.com/micromdm/plist"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	bundleIdentifier   = "com.example.App"
	packageAuthor      = "KN4CK3R"
	packageDescription = "Package Description"
	packageIconURL     = "https://example.com/icon.png"
	minimalMetadata    = `{"developerName":"` + packageAuthor + `","localizedDescription":"` + packageDescription + `","iconURL":"` + packageIconURL + `"}`
)

func appInfo() map[string]any {
	return map[string]any{
		"CFBundleIdentifier":         bundleIdentifier,
		"CFBundleShortVersionString": "1.2.0",
		"CFBundleVersion":            "42",
		"CFBundleExecutable":         "App",
		"CFBundleName":               "App",
		"MinimumOSVersion":           "15.0",
		"NSCameraUsageDescription":   "Scan documents.",
	}
}

func appEntitlements() map[string]any {
	return map[string]any{
		"application-identifier":              "TEAM.com.example.App",
		"com.apple.developer.team-identifier": "TEAM",
		"get-task-allow":                      false,
		"keychain-access-groups":              []string{"TEAM.com.example.App"},
	}
}

func createApp(t *testing.T, info, entitlements map[string]any) map[string][]byte {
	return map[string][]byte{
		"Payload/App.app/Info.plist": createXMLPlist(t, info),
		"Payload/App.app/App":        createMachO(t, entitlements),
	}
}

func createAppWithExtensions(t *testing.T, count int) map[string][]byte {
	files := createApp(t, appInfo(), nil)
	for i := range count {
		dir := fmt.Sprintf("Payload/App.app/PlugIns/Ext%d.appex/", i)
		files[dir+"Info.plist"] = createXMLPlist(t, map[string]any{"CFBundleExecutable": "Ext", "NSLocationUsageDescription": fmt.Sprintf("Extension %d.", i)})
		files[dir+"Ext"] = createMachO(t, nil)
	}
	return files
}

type rawFile struct {
	header  *zip.FileHeader
	content []byte
}

func createIPA(t *testing.T, files map[string][]byte, rawFiles ...rawFile) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write(content)
		require.NoError(t, err)
	}
	for _, f := range rawFiles {
		w, err := zw.CreateRaw(f.header)
		require.NoError(t, err)
		_, err = w.Write(f.content)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func parseIPA(t *testing.T, data []byte, metadata string) (*Package, error) {
	buf, err := packages.CreateHashedBufferFromReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer buf.Close()

	return ParseIPA(buf, strings.NewReader(metadata))
}

func createXMLPlist(t *testing.T, v any) []byte {
	data, err := plist.Marshal(v)
	require.NoError(t, err)
	return data
}

func createBinaryPlist(root int, objects ...[]byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(binaryPlistMagic)
	offsets := make([]uint16, 0, len(objects))
	for _, object := range objects {
		offsets = append(offsets, uint16(buf.Len()))
		buf.Write(object)
	}
	offsetTable := buf.Len()
	_ = binary.Write(&buf, binary.BigEndian, offsets)
	_ = binary.Write(&buf, binary.BigEndian, struct {
		_             [6]byte
		OffsetIntSize uint8
		ObjectRefSize uint8
		NumObjects    uint64
		RootObject    uint64
		OffsetTable   uint64
	}{OffsetIntSize: 2, ObjectRefSize: 1, NumObjects: uint64(len(objects)), RootObject: uint64(root), OffsetTable: uint64(offsetTable)})
	return buf.Bytes()
}

func binaryPlistObject(objectType byte, count int, content []byte) []byte {
	if count < 15 {
		return append([]byte{objectType<<4 | byte(count)}, content...)
	}
	return append(binary.BigEndian.AppendUint16([]byte{objectType<<4 | 0xf, 0x11}, uint16(count)), content...)
}

func encodeBinaryPlist(v any) []byte {
	var objects [][]byte
	add := func(object []byte) byte {
		objects = append(objects, object)
		return byte(len(objects) - 1)
	}
	stringRefs := make(map[string]byte)
	var encode func(v any) byte
	encode = func(v any) byte {
		switch v := v.(type) {
		case bool:
			marker := byte(0x08)
			if v {
				marker = 0x09
			}
			return add([]byte{marker})
		case string:
			if _, ok := stringRefs[v]; !ok {
				units := utf16.Encode([]rune(v))
				if len(units) == len(v) {
					stringRefs[v] = add(binaryPlistObject(binaryPlistASCIIString, len(v), []byte(v)))
				} else {
					var content []byte
					for _, unit := range units {
						content = binary.BigEndian.AppendUint16(content, unit)
					}
					stringRefs[v] = add(binaryPlistObject(binaryPlistUTF16String, len(units), content))
				}
			}
			return stringRefs[v]
		case []any:
			refs := make([]byte, 0, len(v))
			for _, item := range v {
				refs = append(refs, encode(item))
			}
			return add(binaryPlistObject(binaryPlistArray, len(v), refs))
		case map[string]any:
			keys := slices.Sorted(maps.Keys(v))
			refs := make([]byte, 0, 2*len(keys))
			for _, key := range keys {
				refs = append(refs, encode(key))
			}
			for _, key := range keys {
				refs = append(refs, encode(v[key]))
			}
			return add(binaryPlistObject(binaryPlistDict, len(keys), refs))
		}
		panic(fmt.Sprintf("unsupported type %T", v))
	}
	root := encode(v)
	return createBinaryPlist(int(root), objects...)
}

func encodeUint32s(order binary.ByteOrder, values ...uint32) []byte {
	data, _ := binary.Append(nil, order, values)
	return data
}

func createCodeSignature(entitlements []byte) []byte {
	return append(encodeUint32s(binary.BigEndian,
		csMagicEmbeddedSignature, uint32(44+len(entitlements)), 2,
		0, 28,
		csSlotEntitlements, 36,
		0xfade0c02, 8,
		csMagicEmbeddedEntitlements, uint32(8+len(entitlements)),
	), entitlements...)
}

func createThinMachO(signature []byte) []byte {
	if signature == nil {
		return encodeUint32s(binary.LittleEndian, macho.Magic64, uint32(macho.CpuArm64), 0, uint32(macho.TypeExec), 0, 0, 0, 0)
	}
	return append(encodeUint32s(binary.LittleEndian,
		macho.Magic64, uint32(macho.CpuArm64), 0, uint32(macho.TypeExec), 1, 16, 0, 0,
		uint32(loadCmdCodeSignature), 16, 48, uint32(len(signature)),
	), signature...)
}

func createMachO(t *testing.T, entitlements map[string]any) []byte {
	if entitlements == nil {
		return createThinMachO(nil)
	}
	return createThinMachO(createCodeSignature(createXMLPlist(t, entitlements)))
}

func createFatMachO(arches ...[]byte) []byte {
	data := encodeUint32s(binary.BigEndian, macho.MagicFat, uint32(len(arches)))
	offset := len(data) + 20*len(arches)
	for _, arch := range arches {
		data = append(data, encodeUint32s(binary.BigEndian, uint32(macho.CpuArm64), 0, uint32(offset), uint32(len(arch)), 0)...)
		offset += len(arch)
	}
	for _, arch := range arches {
		data = append(data, arch...)
	}
	return data
}

func TestParseIPA(t *testing.T) {
	t.Run("Minimal", func(t *testing.T) {
		data := createIPA(t, createApp(t, appInfo(), appEntitlements()))

		p, err := parseIPA(t, data, minimalMetadata+"\n")
		require.NoError(t, err)

		sum := sha256.Sum256(data)
		assert.Equal(t, bundleIdentifier, p.Name)
		assert.Equal(t, "1.2.0+42", p.Version)
		assert.Equal(t, &Metadata{
			BundleIdentifier:     bundleIdentifier,
			Version:              "1.2.0",
			BuildVersion:         "42",
			Name:                 "App",
			DeveloperName:        packageAuthor,
			LocalizedDescription: packageDescription,
			IconURL:              packageIconURL,
			MinOSVersion:         "15.0",
			Size:                 int64(len(data)),
			SHA256:               hex.EncodeToString(sum[:]),
			Entitlements:         []string{"keychain-access-groups"},
			Privacy:              map[string]string{"NSCameraUsageDescription": "Scan documents."},
		}, p.Metadata)
	})

	t.Run("BinaryInfoPlist", func(t *testing.T) {
		data := createIPA(t, map[string][]byte{
			"Payload/App.app/Info.plist": encodeBinaryPlist(map[string]any{
				"CFBundleIdentifier":         bundleIdentifier,
				"CFBundleShortVersionString": "2.0",
				"CFBundleVersion":            "2024.1.5",
				"CFBundleExecutable":         "App",
				"CFBundleDisplayName":        "Exämple App",
				"CFBundleName":               "App",
				"NSCameraUsageDescription":   "Scan documents.",
			}),
			"Payload/App.app/App": createMachO(t, nil),
		})

		p, err := parseIPA(t, data, minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, "2.0+2024.1.5", p.Version)
		assert.Equal(t, "Exämple App", p.Metadata.Name)
		assert.Empty(t, p.Metadata.MinOSVersion)
		assert.Empty(t, p.Metadata.Entitlements)
		assert.Equal(t, map[string]string{"NSCameraUsageDescription": "Scan documents."}, p.Metadata.Privacy)
	})

	t.Run("UTF8BOM", func(t *testing.T) {
		data := createIPA(t, map[string][]byte{
			"Payload/App.app/Info.plist": slices.Concat(charset.UTF8BOM, createXMLPlist(t, appInfo())),
			"Payload/App.app/App":        createThinMachO(createCodeSignature(slices.Concat(charset.UTF8BOM, createXMLPlist(t, appEntitlements())))),
		})

		p, err := parseIPA(t, data, minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, bundleIdentifier, p.Name)
		assert.Equal(t, []string{"keychain-access-groups"}, p.Metadata.Entitlements)
	})

	t.Run("FullMetadata", func(t *testing.T) {
		data := createIPA(t, createApp(t, appInfo(), nil))

		p, err := parseIPA(t, data, `{
			"name": "Example",
			"developerName": "KN4CK3R",
			"subtitle": "Package Subtitle",
			"localizedDescription": "Package Description",
			"iconURL": "https://example.com/icon.png",
			"tintColor": "f54f32",
			"category": "utilities",
			"screenshots": {
				"iphone": [{"imageURL": "https://example.com/1.png"}, {"imageURL": "https://example.com/2.png", "width": 1179, "height": 2556}],
				"ipad": [{"imageURL": "https://example.com/1.png", "width": 2064, "height": 2752}, {"imageURL": "https://example.com/2.png", "width": 1, "height": 32767}]
			},
			"beta": true,
			"appPermissions": {"privacy": {"NSCameraUsageDescription": "Scan receipts."}},
			"versionDescription": "Bug fixes.",
			"marketingVersion": "1.2",
			"maxOSVersion": "18.1"
		}`)
		require.NoError(t, err)

		m := p.Metadata
		assert.Equal(t, "Example", m.Name)
		assert.Equal(t, "Package Subtitle", m.Subtitle)
		assert.Equal(t, "#F54F32", m.TintColor)
		assert.Equal(t, "utilities", m.Category)
		assert.Equal(t, &Screenshots{
			IPhone: []Screenshot{{ImageURL: "https://example.com/1.png"}, {ImageURL: "https://example.com/2.png", Width: 1179, Height: 2556}},
			IPad:   []Screenshot{{ImageURL: "https://example.com/1.png", Width: 2064, Height: 2752}, {ImageURL: "https://example.com/2.png", Width: 1, Height: 32767}},
		}, m.Screenshots)
		assert.True(t, m.Beta)
		assert.Equal(t, map[string]string{"NSCameraUsageDescription": "Scan receipts."}, m.Privacy)
		assert.Equal(t, "Bug fixes.", m.VersionDescription)
		assert.Equal(t, "1.2", m.MarketingVersion)
		assert.Equal(t, "18.1", m.MaxOSVersion)
	})

	t.Run("EmptyScreenshots", func(t *testing.T) {
		data := createIPA(t, createApp(t, appInfo(), nil))

		p, err := parseIPA(t, data, `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"iphone":[]}}`)
		require.NoError(t, err)
		assert.Nil(t, p.Metadata.Screenshots)
	})

	t.Run("AppExtension", func(t *testing.T) {
		info := appInfo()
		info["NSLocationUsageDescription"] = ""
		files := createApp(t, info, appEntitlements())
		files["Payload/App.app/PlugIns/Widget.APPEX/Info.plist"] = createXMLPlist(t, map[string]any{
			"CFBundleIdentifier":               bundleIdentifier + ".Widget",
			"CFBundleExecutable":               "Widget",
			"NSCameraUsageDescription":         "Widget camera.",
			"NSLocationUsageDescription":       "Show nearby places.",
			"NSUsageDescription":               "Not a permission.",
			"Foo\nUsageDescription":            "Newline key.",
			"UsageDescriptionOnlyIsIgnored":    "Ignored.",
			"UsageDescriptionUsageDescription": "Repeated.",
		})
		files["Payload/App.app/PlugIns/Widget.APPEX/Widget"] = createMachO(t, map[string]any{
			"application-identifier":                   "TEAM.com.example.App.Widget",
			"get-task-allow":                           true,
			"com.apple.security.application-groups":    []string{"group.com.example"},
			"com.apple.developer.healthkit.background": true,
		})
		files["Payload/App.app/PlugIns/Widget.APPEX/Nested.appex/Info.plist"] = createXMLPlist(t, map[string]any{"NSMicrophoneUsageDescription": ""})
		files["Payload/App.app/PlugIns/Resources.bundle/Info.plist"] = createXMLPlist(t, map[string]any{"NSContactsUsageDescription": "Not an app extension."})
		files["Payload/App.app/Frameworks/Lib.framework/Info.plist"] = createXMLPlist(t, map[string]any{"NSContactsUsageDescription": ""})
		data := createIPA(t, files)

		p, err := parseIPA(t, data, minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"com.apple.developer.healthkit.background",
			"com.apple.security.application-groups",
			"keychain-access-groups",
		}, p.Metadata.Entitlements)
		assert.Equal(t, map[string]string{
			"NSCameraUsageDescription":         "Scan documents.",
			"NSLocationUsageDescription":       "Show nearby places.",
			"NSUsageDescription":               "Not a permission.",
			"Foo\nUsageDescription":            "Newline key.",
			"UsageDescriptionUsageDescription": "Repeated.",
		}, p.Metadata.Privacy)
	})

	t.Run("UppercaseAppBundleExtension", func(t *testing.T) {
		data := createIPA(t, map[string][]byte{
			"Payload/App.APP/Info.plist": createXMLPlist(t, appInfo()),
			"Payload/App.APP/App":        createMachO(t, nil),
		})

		p, err := parseIPA(t, data, minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, bundleIdentifier, p.Name)
	})

	t.Run("MaxAppExtensions", func(t *testing.T) {
		p, err := parseIPA(t, createIPA(t, createAppWithExtensions(t, maxAppExtensions)), minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, "Extension 0.", p.Metadata.Privacy["NSLocationUsageDescription"])
	})

	t.Run("QualifiedUsageDescriptions", func(t *testing.T) {
		info := appInfo()
		delete(info, "NSCameraUsageDescription")
		info["NSCameraUsageDescription~ipad"] = "Scan documents on iPad."
		info["NSMicrophoneUsageDescription-iphoneos"] = "Record audio."
		info["NSContactsUsageDescription"] = "Find friends."
		info["NSContactsUsageDescription~iphone"] = "Find friends on iPhone."
		info["NSPhotoLibraryUsageDescription"] = ""
		info["NSPhotoLibraryUsageDescription-iphoneos~ipod"] = "Pick photos."

		p, err := parseIPA(t, createIPA(t, createApp(t, info, nil)), minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"NSCameraUsageDescription":       "Scan documents on iPad.",
			"NSMicrophoneUsageDescription":   "Record audio.",
			"NSContactsUsageDescription":     "Find friends.",
			"NSPhotoLibraryUsageDescription": "Pick photos.",
		}, p.Metadata.Privacy)
	})

	t.Run("GetTaskAllow", func(t *testing.T) {
		cases := []struct {
			name      string
			main      any
			extension any
			expected  bool
		}{
			{name: "MainTrue", main: true, expected: true},
			{name: "MainFalse", main: false, extension: true, expected: false},
			{name: "MainAbsent", extension: true, expected: true},
			{name: "MainNotBool", main: "false", expected: true},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				mainEntitlements := map[string]any{}
				if c.main != nil {
					mainEntitlements["get-task-allow"] = c.main
				}
				extensionEntitlements := map[string]any{}
				if c.extension != nil {
					extensionEntitlements["get-task-allow"] = c.extension
				}
				files := createApp(t, appInfo(), mainEntitlements)
				files["Payload/App.app/PlugIns/Ext.appex/Info.plist"] = createXMLPlist(t, map[string]any{"CFBundleExecutable": "Ext"})
				files["Payload/App.app/PlugIns/Ext.appex/Ext"] = createMachO(t, extensionEntitlements)

				p, err := parseIPA(t, createIPA(t, files), minimalMetadata)
				require.NoError(t, err)
				assert.Equal(t, c.expected, slices.Contains(p.Metadata.Entitlements, "get-task-allow"))
			})
		}
	})

	t.Run("FatExecutable", func(t *testing.T) {
		files := createApp(t, appInfo(), nil)
		files["Payload/App.app/App"] = createFatMachO(
			createMachO(t, nil),
			createMachO(t, map[string]any{"com.apple.developer.associated-domains": []string{"applinks:example.com"}}),
			createMachO(t, map[string]any{"keychain-access-groups": []string{"TEAM.*"}}),
		)

		p, err := parseIPA(t, createIPA(t, files), minimalMetadata)
		require.NoError(t, err)
		assert.Equal(t, []string{"com.apple.developer.associated-domains"}, p.Metadata.Entitlements)
	})

	t.Run("FilenameLength", func(t *testing.T) {
		parse := func(bundleIdentifierLength int) (*Package, error) {
			info := appInfo()
			info["CFBundleIdentifier"] = strings.Repeat("a", bundleIdentifierLength)
			return parseIPA(t, createIPA(t, createApp(t, info, nil)), minimalMetadata)
		}
		maxBundleIdentifierLength := maxFilenameSize - len("-1.2.0+42.ipa")

		p, err := parse(maxBundleIdentifierLength)
		require.NoError(t, err)
		assert.Len(t, p.Name+"-"+p.Version+".ipa", maxFilenameSize)

		p, err = parse(maxBundleIdentifierLength + 1)
		assert.Nil(t, p)
		require.ErrorIs(t, err, util.ErrInvalidArgument)
	})

	t.Run("PrivacyDescriptions", func(t *testing.T) {
		info := appInfo()
		info["NSPhotoLibraryUsageDescription"] = ""
		info["NSLocationTemporaryUsageDescriptionDictionary"] = map[string]any{"Purpose": "Explain."}
		data := createIPA(t, createApp(t, info, nil))

		p, err := parseIPA(t, data, minimalMetadata)
		assert.Nil(t, p)
		require.ErrorIs(t, err, util.ErrInvalidArgument)
		require.ErrorContains(t, err, "NSLocationTemporaryUsageDescriptionDictionary, NSPhotoLibraryUsageDescription")

		p, err = parseIPA(t, data, `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"privacy":{
			"NSPhotoLibraryUsageDescription": "Pick photos.",
			"NSLocationTemporaryUsageDescriptionDictionary": "Precise location for navigation."
		}}}`)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"NSCameraUsageDescription":                      "Scan documents.",
			"NSPhotoLibraryUsageDescription":                "Pick photos.",
			"NSLocationTemporaryUsageDescriptionDictionary": "Precise location for navigation.",
		}, p.Metadata.Privacy)

		for privacy, expected := range map[string]string{
			`"NSMicrophoneUsageDescription": "Not used by the app."`: "NSMicrophoneUsageDescription is not a usage description key of the app",
			`"NSCameraUsageDescription": ""`:                         "NSCameraUsageDescription must not be empty",
		} {
			p, err = parseIPA(t, data, `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"privacy":{
				"NSPhotoLibraryUsageDescription": "Pick photos.",
				"NSLocationTemporaryUsageDescriptionDictionary": "Precise location for navigation.",
				`+privacy+`
			}}}`)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.ErrorContains(t, err, expected)
		}
	})

	t.Run("InvalidArchive", func(t *testing.T) {
		withInfo := func(modify func(map[string]any)) map[string][]byte {
			info := appInfo()
			modify(info)
			return createApp(t, info, nil)
		}
		withFile := func(name string, content []byte) map[string][]byte {
			files := createApp(t, appInfo(), nil)
			files[name] = content
			return files
		}
		cases := []struct {
			name     string
			files    map[string][]byte
			expected error
		}{
			{name: "MissingAppBundle", files: map[string][]byte{"App.app/Info.plist": createXMLPlist(t, appInfo())}, expected: ErrMissingAppBundle},
			{name: "MultipleAppBundles", files: withFile("Payload/Other.app/Info.plist", createXMLPlist(t, appInfo())), expected: ErrMissingAppBundle},
			{name: "MissingInfoPlist", files: map[string][]byte{"Payload/App.app/App": createMachO(t, nil)}, expected: ErrMissingInfoPlist},
			{name: "InfoPlistTooLarge", files: withInfo(func(info map[string]any) { info["Padding"] = strings.Repeat("a", maxPlistSize) }), expected: util.ErrInvalidArgument},
			{name: "InvalidInfoPlist", files: withFile("Payload/App.app/Info.plist", []byte("<plist><array></array></plist>")), expected: util.ErrInvalidArgument},
			{name: "InvalidBinaryInfoPlist", files: withFile("Payload/App.app/Info.plist", []byte(binaryPlistMagic)), expected: util.ErrInvalidArgument},
			{name: "MissingBundleIdentifier", files: withInfo(func(info map[string]any) { delete(info, "CFBundleIdentifier") }), expected: ErrInvalidBundleIdentifier},
			{name: "InvalidBundleIdentifier", files: withInfo(func(info map[string]any) { info["CFBundleIdentifier"] = "com.example/App" }), expected: ErrInvalidBundleIdentifier},
			{name: "DotBundleIdentifier", files: withInfo(func(info map[string]any) { info["CFBundleIdentifier"] = "." }), expected: ErrInvalidBundleIdentifier},
			{name: "DotDotBundleIdentifier", files: withInfo(func(info map[string]any) { info["CFBundleIdentifier"] = ".." }), expected: ErrInvalidBundleIdentifier},
			{name: "MissingVersion", files: withInfo(func(info map[string]any) { delete(info, "CFBundleShortVersionString") }), expected: ErrInvalidVersion},
			{name: "MissingBuildVersion", files: withInfo(func(info map[string]any) { delete(info, "CFBundleVersion") }), expected: ErrInvalidVersion},
			{name: "InvalidBuildVersion", files: withInfo(func(info map[string]any) { info["CFBundleVersion"] = "build 42" }), expected: ErrInvalidVersion},
			{name: "InvalidCombinedVersion", files: withInfo(func(info map[string]any) { info["CFBundleVersion"] = "1.0+5" }), expected: ErrInvalidVersion},
			{name: "MissingName", files: withInfo(func(info map[string]any) { delete(info, "CFBundleName") }), expected: util.ErrInvalidArgument},
			{name: "InvalidMinimumOSVersion", files: withInfo(func(info map[string]any) { info["MinimumOSVersion"] = "15.0.0.1" }), expected: util.ErrInvalidArgument},
			{name: "MissingExecutableKey", files: withInfo(func(info map[string]any) { delete(info, "CFBundleExecutable") }), expected: util.ErrInvalidArgument},
			{name: "MissingExecutable", files: withInfo(func(info map[string]any) { info["CFBundleExecutable"] = "Other" }), expected: util.ErrInvalidArgument},
			{name: "InvalidExecutable", files: withFile("Payload/App.app/App", []byte("#!/bin/sh\necho")), expected: util.ErrInvalidArgument},
			{name: "BinaryEntitlements", files: withFile("Payload/App.app/App", createThinMachO(createCodeSignature(encodeBinaryPlist(map[string]any{"get-task-allow": true})))), expected: util.ErrInvalidArgument},
			{name: "InvalidExtensionInfoPlist", files: withFile("Payload/App.app/PlugIns/Ext.appex/Info.plist", []byte("<plist>")), expected: util.ErrInvalidArgument},
			{name: "TooManyAppExtensions", files: createAppWithExtensions(t, maxAppExtensions+1), expected: util.ErrInvalidArgument},
			{name: "UsageDescriptionsTooLarge", files: withInfo(func(info map[string]any) {
				info["NSCameraUsageDescription"] = strings.Repeat("a", maxUsageDescriptionsSize)
			}), expected: util.ErrInvalidArgument},
			{name: "EntitlementsTooLarge", files: withFile("Payload/App.app/App", createMachO(t, map[string]any{strings.Repeat("a", maxEntitlementsSize+1): true})), expected: util.ErrInvalidArgument},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				p, err := parseIPA(t, createIPA(t, c.files), minimalMetadata)
				assert.Nil(t, p)
				require.ErrorIs(t, err, c.expected)
			})
		}

		t.Run("AppleDoubleAppBundle", func(t *testing.T) {
			p, err := parseIPA(t, createIPA(t, withFile("Payload/._App.app", []byte("AppleDouble"))), minimalMetadata)
			assert.Nil(t, p)
			require.ErrorIs(t, err, ErrMissingAppBundle)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "Payload directory must contain exactly one app bundle: ._App.app, App.app")
		})

		t.Run("ExpandedBinaryInfoPlistTooLarge", func(t *testing.T) {
			info := appInfo()
			info["UIStrings"] = slices.Repeat([]any{strings.Repeat("a", 1024)}, 1024)
			files := withFile("Payload/App.app/Info.plist", encodeBinaryPlist(info))

			p, err := parseIPA(t, createIPA(t, files), minimalMetadata)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.ErrorContains(t, err, "Payload/App.app/Info.plist is too large")
		})

		t.Run("ShortPlistErrors", func(t *testing.T) {
			invalidPlist := []byte("<plist><data>" + strings.Repeat("a", 1<<16) + "</data></plist>")
			for name, files := range map[string]map[string][]byte{
				"InfoPlist":    withFile("Payload/App.app/Info.plist", invalidPlist),
				"Entitlements": withFile("Payload/App.app/App", createThinMachO(createCodeSignature(invalidPlist))),
			} {
				t.Run(name, func(t *testing.T) {
					p, err := parseIPA(t, createIPA(t, files), minimalMetadata)
					assert.Nil(t, p)
					require.ErrorIs(t, err, util.ErrInvalidArgument)
					assert.Less(t, len(err.Error()), 100)
				})
			}
		})

		t.Run("NotAZip", func(t *testing.T) {
			p, err := parseIPA(t, []byte("not a zip"), minimalMetadata)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
		})

		t.Run("MissingNameWithOverride", func(t *testing.T) {
			files := withInfo(func(info map[string]any) { delete(info, "CFBundleName") })
			p, err := parseIPA(t, createIPA(t, files), `{"name":"Example","developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png"}`)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
		})

		t.Run("ExecutableTooLarge", func(t *testing.T) {
			files := map[string][]byte{"Payload/App.app/Info.plist": createXMLPlist(t, appInfo())}
			data := createIPA(t, files, rawFile{header: &zip.FileHeader{Name: "Payload/App.app/App", UncompressedSize64: maxExecutablesSize + 1}})

			p, err := parseIPA(t, data, minimalMetadata)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "executables must not exceed 1073741824 bytes in total")
		})

		t.Run("ExecutablesTooLarge", func(t *testing.T) {
			files := createApp(t, appInfo(), nil)
			files["Payload/App.app/PlugIns/Ext.appex/Info.plist"] = createXMLPlist(t, map[string]any{"CFBundleExecutable": "Ext"})
			data := createIPA(t, files, rawFile{header: &zip.FileHeader{
				Name:               "Payload/App.app/PlugIns/Ext.appex/Ext",
				UncompressedSize64: maxExecutablesSize - uint64(len(files["Payload/App.app/App"])) + 1,
			}})

			p, err := parseIPA(t, data, minimalMetadata)
			assert.Nil(t, p)
			require.ErrorIs(t, err, util.ErrInvalidArgument)
			require.EqualError(t, err, "executables must not exceed 1073741824 bytes in total")
		})

		t.Run("PropertyListsTooLarge", func(t *testing.T) {
			padding := slices.Repeat([]any{strings.Repeat("a", 1024)}, maxPlistSize/2048)
			cases := map[string]func(info map[string]any) (infoPlist, executable []byte){
				"XMLInfoPlists": func(info map[string]any) ([]byte, []byte) {
					info["Padding"] = padding
					return createXMLPlist(t, info), createMachO(t, nil)
				},
				"BinaryInfoPlists": func(info map[string]any) ([]byte, []byte) {
					info["Padding"] = padding
					return encodeBinaryPlist(info), createMachO(t, nil)
				},
				"Entitlements": func(info map[string]any) ([]byte, []byte) {
					return createXMLPlist(t, info), createMachO(t, map[string]any{"Padding": padding})
				},
			}
			for name, createBundle := range cases {
				t.Run(name, func(t *testing.T) {
					files := make(map[string][]byte)
					files["Payload/App.app/Info.plist"], files["Payload/App.app/App"] = createBundle(appInfo())
					for i := range 2 * maxPlistsSize / maxPlistSize {
						dir := fmt.Sprintf("Payload/App.app/PlugIns/Ext%d.appex/", i)
						files[dir+"Info.plist"], files[dir+"Ext"] = createBundle(map[string]any{"CFBundleExecutable": "Ext"})
					}

					p, err := parseIPA(t, createIPA(t, files), minimalMetadata)
					assert.Nil(t, p)
					require.ErrorIs(t, err, util.ErrInvalidArgument)
					require.EqualError(t, err, "property lists must not exceed 4194304 bytes in total")
				})
			}
		})

		t.Run("CorruptFile", func(t *testing.T) {
			cases := []struct {
				name     string
				file     string
				method   uint16
				expected string
			}{
				{name: "InfoPlistChecksum", file: "Payload/App.app/Info.plist", method: zip.Store, expected: "checksum error"},
				{name: "ExecutableChecksum", file: "Payload/App.app/App", method: zip.Store, expected: "checksum error"},
				{name: "InfoPlistUnsupportedCompressionMethod", file: "Payload/App.app/Info.plist", method: 99, expected: "unsupported compression algorithm"},
				{name: "ExecutableUnsupportedCompressionMethod", file: "Payload/App.app/App", method: 99, expected: "unsupported compression algorithm"},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					files := createApp(t, appInfo(), nil)
					content := files[c.file]
					delete(files, c.file)
					data := createIPA(t, files, rawFile{
						header: &zip.FileHeader{
							Name:               c.file,
							Method:             c.method,
							CRC32:              crc32.ChecksumIEEE(content) ^ 1,
							CompressedSize64:   uint64(len(content)),
							UncompressedSize64: uint64(len(content)),
						},
						content: content,
					})

					p, err := parseIPA(t, data, minimalMetadata)
					assert.Nil(t, p)
					require.ErrorIs(t, err, util.ErrInvalidArgument)
					require.ErrorContains(t, err, c.expected)
				})
			}
		})

		t.Run("LargeExecutable", func(t *testing.T) {
			content := make([]byte, packages.DefaultMemorySize+1)
			var compressed bytes.Buffer
			fw, err := flate.NewWriter(&compressed, flate.BestSpeed)
			require.NoError(t, err)
			_, err = fw.Write(content)
			require.NoError(t, err)
			require.NoError(t, fw.Close())

			createLargeExecutableIPA := func(checksum uint32) []byte {
				files := createApp(t, appInfo(), nil)
				delete(files, "Payload/App.app/App")
				return createIPA(t, files, rawFile{
					header: &zip.FileHeader{
						Name:               "Payload/App.app/App",
						Method:             zip.Deflate,
						CRC32:              checksum,
						CompressedSize64:   uint64(compressed.Len()),
						UncompressedSize64: uint64(len(content)),
					},
					content: compressed.Bytes(),
				})
			}

			t.Run("Corrupt", func(t *testing.T) {
				tempDir := t.TempDir()
				t.Setenv("TMPDIR", tempDir)

				p, err := parseIPA(t, createLargeExecutableIPA(crc32.ChecksumIEEE(content)^1), minimalMetadata)
				assert.Nil(t, p)
				require.ErrorIs(t, err, util.ErrInvalidArgument)

				entries, err := os.ReadDir(tempDir)
				require.NoError(t, err)
				assert.Empty(t, entries)
			})

			t.Run("TempStorageUnavailable", func(t *testing.T) {
				t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

				p, err := parseIPA(t, createLargeExecutableIPA(crc32.ChecksumIEEE(content)), minimalMetadata)
				assert.Nil(t, p)
				require.ErrorAs(t, err, new(*fs.PathError))
				require.NotErrorIs(t, err, util.ErrInvalidArgument)
			})
		})
	})

	t.Run("InvalidMetadata", func(t *testing.T) {
		data := createIPA(t, createApp(t, appInfo(), nil))

		for name, metadata := range map[string]string{
			"Empty":                       ``,
			"NotAnObject":                 `[]`,
			"UnknownKey":                  `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","version":"1.0"}`,
			"UnknownNestedKey":            `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","appPermissions":{"entitlements":[]}}`,
			"MissingDeveloperName":        `{"localizedDescription":"Package Description","iconURL":"https://example.com/icon.png"}`,
			"MissingLocalizedDescription": `{"developerName":"KN4CK3R","iconURL":"https://example.com/icon.png"}`,
			"MissingIconURL":              `{"developerName":"KN4CK3R","localizedDescription":"Package Description"}`,
			"RelativeIconURL":             `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"/icon.png"}`,
			"IconURLWithoutHost":          `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://"}`,
			"IconURLWithAngleBrackets":    `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://<your-cdn>/icon.png"}`,
			"InvalidTintColor":            `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","tintColor":"#FFF"}`,
			"UnknownCategory":             `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","category":"Games"}`,
			"InvalidMaxOSVersion":         `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","maxOSVersion":"18.x"}`,
			"InvalidScreenshotURL":        `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"iphone":[{"imageURL":"ftp://example.com/1.png"}]}}`,
			"ScreenshotURLWithQuote":      `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"iphone":[{"imageURL":"https://cdn.example.com\"/1.png"}]}}`,
			"DuplicateScreenshot":         `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"iphone":[{"imageURL":"https://example.com/1.png"},{"imageURL":"https://example.com/1.png"}]}}`,
			"IPhoneScreenshotOneSize":     `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"iphone":[{"imageURL":"https://example.com/1.png","width":1179}]}}`,
			"IPadScreenshotWithoutSize":   `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"ipad":[{"imageURL":"https://example.com/1.png"}]}}`,
			"ScreenshotTooLarge":          `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"ipad":[{"imageURL":"https://example.com/1.png","width":40000,"height":2752}]}}`,
			"ScreenshotNotAnInteger":      `{"developerName":"KN4CK3R","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png","screenshots":{"ipad":[{"imageURL":"https://example.com/1.png","width":20.5,"height":2752}]}}`,
			"TrailingGarbage":             minimalMetadata + "garbage",
			"TrailingBrackets":            minimalMetadata + "}}}",
			"TrailingObject":              minimalMetadata + `{"version":"1.0"}`,
			"TooLarge":                    `{"developerName":"` + strings.Repeat("a", maxJSONSize) + `","localizedDescription":"Package Description","iconURL":"https://example.com/icon.png"}`,
		} {
			t.Run(name, func(t *testing.T) {
				p, err := parseIPA(t, data, metadata)
				assert.Nil(t, p)
				require.ErrorIs(t, err, util.ErrInvalidArgument)
			})
		}
	})
}
