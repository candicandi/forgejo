// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"math"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"forgejo.org/modules/charset"
	"forgejo.org/modules/container"
	"forgejo.org/modules/json"
	"forgejo.org/modules/packages"
	"forgejo.org/modules/util"
	"forgejo.org/modules/validation"

	"github.com/hashicorp/go-version"
	"github.com/micromdm/plist"
)

const (
	SettingKeySource    = "altstore.source"
	SettingKeyPALSource = "altstorepal.source"

	maxPlistSize             = 1 << 20
	maxPlistsSize            = 4 << 20
	maxExecutablesSize       = 1 << 30
	maxAppExtensions         = 64
	maxUsageDescriptionsSize = 64 << 10
	maxEntitlementsSize      = 64 << 10
	maxFilenameSize          = 255
	maxJSONSize              = 1 << 20
)

var (
	// ErrMissingAppBundle indicates that the Payload directory does not contain exactly one app bundle
	ErrMissingAppBundle = util.NewInvalidArgumentErrorf("Payload directory must contain exactly one app bundle")
	// ErrMissingInfoPlist indicates a missing Info.plist file in the app bundle
	ErrMissingInfoPlist = util.NewInvalidArgumentErrorf("Info.plist file is missing")
	// ErrInvalidBundleIdentifier indicates an invalid CFBundleIdentifier
	ErrInvalidBundleIdentifier = util.NewInvalidArgumentErrorf("bundle identifier is invalid")
	// ErrInvalidVersion indicates an invalid CFBundleShortVersionString or CFBundleVersion
	ErrInvalidVersion = util.NewInvalidArgumentErrorf("package version is invalid")

	bundleIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)
	osVersionPattern        = regexp.MustCompile(`^\d+(\.\d+){0,2}$`)
	tintColorPattern        = regexp.MustCompile(`^#?[0-9A-Fa-f]{6}$`)

	categories = container.SetOf("developer", "entertainment", "games", "lifestyle", "photo-video", "social", "utilities", "other")
)

// Package represents an AltStore package
type Package struct {
	Name     string
	Version  string
	Metadata *Metadata
	Files    []*ADPFile
}

// Metadata represents the metadata of an AltStore package
type Metadata struct {
	BundleIdentifier     string            `json:"bundle_identifier"`
	Version              string            `json:"version"`
	BuildVersion         string            `json:"build_version"`
	MarketplaceID        string            `json:"marketplace_id,omitempty"`
	Name                 string            `json:"name"`
	DeveloperName        string            `json:"developer_name"`
	Subtitle             string            `json:"subtitle,omitempty"`
	LocalizedDescription string            `json:"localized_description"`
	IconURL              string            `json:"icon_url"`
	TintColor            string            `json:"tint_color,omitempty"`
	Category             string            `json:"category,omitempty"`
	Screenshots          *Screenshots      `json:"screenshots,omitempty"`
	Beta                 bool              `json:"beta,omitempty"`
	VersionDescription   string            `json:"version_description,omitempty"`
	MarketingVersion     string            `json:"marketing_version,omitempty"`
	MinOSVersion         string            `json:"min_os_version,omitempty"`
	MaxOSVersion         string            `json:"max_os_version,omitempty"`
	Size                 int64             `json:"size"`
	SHA256               string            `json:"sha256"`
	Entitlements         []string          `json:"entitlements,omitempty"`
	Privacy              map[string]string `json:"privacy,omitempty"`
}

// Screenshots represents the screenshots of an app
type Screenshots struct {
	IPhone []Screenshot `json:"iphone,omitempty"`
	IPad   []Screenshot `json:"ipad,omitempty"`
}

// Screenshot represents a screenshot of an app
type Screenshot struct {
	ImageURL string `json:"imageURL"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

type commonUploadMetadata struct {
	Name                 string       `json:"name"`
	DeveloperName        string       `json:"developerName"`
	Subtitle             string       `json:"subtitle"`
	LocalizedDescription string       `json:"localizedDescription"`
	IconURL              string       `json:"iconURL"`
	TintColor            string       `json:"tintColor"`
	Category             string       `json:"category"`
	Screenshots          *Screenshots `json:"screenshots"`
	Beta                 bool         `json:"beta"`
	VersionDescription   string       `json:"versionDescription"`
	MarketingVersion     string       `json:"marketingVersion"`
}

type uploadMetadata struct {
	commonUploadMetadata
	AppPermissions struct {
		Privacy map[string]string `json:"privacy"`
	} `json:"appPermissions"`
	MaxOSVersion string `json:"maxOSVersion"`
}

type appBundle struct {
	info         map[string]any
	privacy      map[string]string
	entitlements container.Set[string]
}

// ParseIPA parses the AltStore package upload
func ParseIPA(buf *packages.HashedBuffer, metadata io.Reader) (*Package, error) {
	var um uploadMetadata
	if err := decodeJSON(metadata, &um); err != nil {
		return nil, err
	}

	m, err := um.toMetadata()
	if err != nil {
		return nil, err
	}

	app, err := readAppBundle(buf, buf.Size())
	if err != nil {
		return nil, err
	}

	info := app.info
	m.BundleIdentifier = plistString(info, "CFBundleIdentifier")
	m.Version = plistString(info, "CFBundleShortVersionString")
	m.BuildVersion = plistString(info, "CFBundleVersion")
	packageVersion, err := validatePackageVersion(m)
	if err != nil {
		return nil, err
	}

	bundleName := cmp.Or(plistString(info, "CFBundleDisplayName"), plistString(info, "CFBundleName"))
	if bundleName == "" {
		return nil, util.NewInvalidArgumentErrorf("bundle name is missing")
	}
	m.Name = cmp.Or(m.Name, bundleName)

	m.MinOSVersion = plistString(info, "MinimumOSVersion")
	if m.MinOSVersion != "" && !osVersionPattern.MatchString(m.MinOSVersion) {
		return nil, util.NewInvalidArgumentErrorf("MinimumOSVersion is invalid")
	}

	if m.Privacy, err = privacyPermissions(app.privacy, um.AppPermissions.Privacy); err != nil {
		return nil, err
	}
	m.Entitlements = slices.Sorted(app.entitlements.Seq())

	_, _, hashSHA256, _, _ := buf.Sums()
	m.SHA256 = hex.EncodeToString(hashSHA256)
	m.Size = buf.Size()

	return &Package{
		Name:     m.BundleIdentifier,
		Version:  packageVersion,
		Metadata: m,
	}, nil
}

func validatePackageVersion(m *Metadata) (string, error) {
	if !isValidBundleIdentifier(m.BundleIdentifier) {
		return "", ErrInvalidBundleIdentifier
	}
	packageVersion := m.Version + "+" + m.BuildVersion
	if !isValidVersion(m.Version) || !isValidVersion(m.BuildVersion) || !isValidVersion(packageVersion) {
		return "", ErrInvalidVersion
	}
	if len(m.BundleIdentifier)+len(packageVersion)+len("-.ipa") > maxFilenameSize {
		return "", util.NewInvalidArgumentErrorf("bundle identifier and version must not exceed %d bytes in total", maxFilenameSize-len("-.ipa"))
	}
	return packageVersion, nil
}

func (um *uploadMetadata) toMetadata() (*Metadata, error) {
	if um.DeveloperName == "" || um.LocalizedDescription == "" {
		return nil, util.NewInvalidArgumentErrorf("developerName and localizedDescription are required")
	}
	if !isValidURL(um.IconURL) {
		return nil, util.NewInvalidArgumentErrorf("iconURL must be an absolute http(s) URL")
	}
	tintColor, err := normalizeTintColor("tintColor", um.TintColor)
	if err != nil {
		return nil, err
	}
	if um.Category != "" && !categories.Contains(um.Category) {
		return nil, util.NewInvalidArgumentErrorf("category %q is unknown", um.Category)
	}
	if um.MaxOSVersion != "" && !osVersionPattern.MatchString(um.MaxOSVersion) {
		return nil, util.NewInvalidArgumentErrorf("maxOSVersion is invalid")
	}

	screenshots := um.Screenshots
	if screenshots != nil && len(screenshots.IPhone) == 0 && len(screenshots.IPad) == 0 {
		screenshots = nil
	}
	if screenshots != nil {
		if err := validateScreenshots("iphone", screenshots.IPhone, false); err != nil {
			return nil, err
		}
		if err := validateScreenshots("ipad", screenshots.IPad, true); err != nil {
			return nil, err
		}
	}

	return &Metadata{
		Name:                 um.Name,
		DeveloperName:        um.DeveloperName,
		Subtitle:             um.Subtitle,
		LocalizedDescription: um.LocalizedDescription,
		IconURL:              um.IconURL,
		TintColor:            tintColor,
		Category:             um.Category,
		Screenshots:          screenshots,
		Beta:                 um.Beta,
		VersionDescription:   um.VersionDescription,
		MarketingVersion:     um.MarketingVersion,
		MaxOSVersion:         um.MaxOSVersion,
	}, nil
}

func validateScreenshots(device string, screenshots []Screenshot, sizeRequired bool) error {
	imageURLs := make(container.Set[string], len(screenshots))
	for _, s := range screenshots {
		if !isValidURL(s.ImageURL) {
			return util.NewInvalidArgumentErrorf("screenshots.%s: imageURL %q must be an absolute http(s) URL", device, s.ImageURL)
		}
		if !imageURLs.Add(s.ImageURL) {
			return util.NewInvalidArgumentErrorf("screenshots.%s: duplicate imageURL %q", device, s.ImageURL)
		}
		hasSize := s.Width != 0 || s.Height != 0
		if (sizeRequired || hasSize) && (!isValidScreenshotDimension(s.Width) || !isValidScreenshotDimension(s.Height)) {
			return util.NewInvalidArgumentErrorf("screenshots.%s: width and height of %q must be between 1 and %d", device, s.ImageURL, math.MaxInt16)
		}
	}
	return nil
}

func isValidScreenshotDimension(v int) bool {
	return v >= 1 && v <= math.MaxInt16
}

func readAppBundle(r io.ReaderAt, size int64) (*appBundle, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("file is not a valid .ipa archive: %v", err)
	}

	files := make(map[string]*zip.File, len(zr.File))
	apps := make(container.Set[string])
	for _, f := range zr.File {
		files[f.Name] = f
		if rest, ok := strings.CutPrefix(f.Name, "Payload/"); ok {
			if dir, _, _ := strings.Cut(rest, "/"); strings.EqualFold(path.Ext(dir), ".app") {
				apps.Add(dir)
			}
		}
	}
	if len(apps) != 1 {
		return nil, appBundleError(apps)
	}

	appDir := "Payload/" + apps.Values()[0] + "/"
	pluginsDir := appDir + "PlugIns/"
	var extensionDirs []string
	for name := range files {
		if rest, ok := strings.CutPrefix(name, pluginsDir); ok {
			if dir, file, _ := strings.Cut(rest, "/"); file == "Info.plist" && strings.EqualFold(path.Ext(dir), ".appex") {
				extensionDirs = append(extensionDirs, pluginsDir+dir+"/")
			}
		}
	}
	if len(extensionDirs) > maxAppExtensions {
		return nil, util.NewInvalidArgumentErrorf("app must not contain more than %d app extensions", maxAppExtensions)
	}
	slices.Sort(extensionDirs)

	app := &appBundle{
		privacy:      make(map[string]string),
		entitlements: make(container.Set[string]),
	}
	var mainEntitlements map[string]any
	usageDescriptionsSize, entitlementsSize := 0, 0
	remainingExecutablesSize, remainingPlistsSize := uint64(maxExecutablesSize), uint64(maxPlistsSize)
	for i, dir := range append([]string{appDir}, extensionDirs...) {
		info, entitlements, err := readBundle(files, dir, &remainingExecutablesSize, &remainingPlistsSize)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			app.info, mainEntitlements = info, entitlements
		}

		for _, key := range slices.Sorted(maps.Keys(info)) {
			if !isUsageDescriptionKey(key) {
				continue
			}
			description, _ := info[key].(string)
			if usageDescriptionsSize += len(key) + len(description); usageDescriptionsSize > maxUsageDescriptionsSize {
				return nil, util.NewInvalidArgumentErrorf("usage descriptions must not exceed %d bytes", maxUsageDescriptionsSize)
			}
			if key = unqualifiedKey(key); app.privacy[key] == "" {
				app.privacy[key] = description
			}
		}
		for key := range entitlements {
			if !app.entitlements.Add(key) {
				continue
			}
			if entitlementsSize += len(key); entitlementsSize > maxEntitlementsSize {
				return nil, util.NewInvalidArgumentErrorf("entitlements must not exceed %d bytes", maxEntitlementsSize)
			}
		}
	}

	app.entitlements.Remove("application-identifier")
	app.entitlements.Remove("com.apple.developer.team-identifier")
	if debuggable, ok := mainEntitlements["get-task-allow"].(bool); ok && !debuggable {
		app.entitlements.Remove("get-task-allow")
	}
	return app, nil
}

func appBundleError(apps container.Set[string]) error {
	if len(apps) == 0 {
		return ErrMissingAppBundle
	}
	names := slices.Sorted(apps.Seq())
	return fmt.Errorf("%w: %s", ErrMissingAppBundle, strings.Join(names[:min(len(names), 5)], ", "))
}

func readBundle(files map[string]*zip.File, dir string, remainingExecutablesSize, remainingPlistsSize *uint64) (info, entitlements map[string]any, err error) {
	f, ok := files[dir+"Info.plist"]
	if !ok {
		return nil, nil, ErrMissingInfoPlist
	}
	if f.UncompressedSize64 > maxPlistSize {
		return nil, nil, util.NewInvalidArgumentErrorf("%s is too large", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", f.Name, err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", f.Name, err)
	}
	if info, err = decodeInfoPlist(f.Name, data, remainingPlistsSize); err != nil {
		return nil, nil, err
	}

	executableName := plistString(info, "CFBundleExecutable")
	executable, ok := files[dir+executableName]
	if executableName == "" || !ok {
		return nil, nil, util.NewInvalidArgumentErrorf("%s: CFBundleExecutable must name the executable of the bundle", f.Name)
	}
	if executable.UncompressedSize64 > *remainingExecutablesSize {
		return nil, nil, util.NewInvalidArgumentErrorf("executables must not exceed %d bytes in total", maxExecutablesSize)
	}
	*remainingExecutablesSize -= executable.UncompressedSize64
	if entitlements, err = readExecutableEntitlements(executable, remainingPlistsSize); err != nil {
		return nil, nil, err
	}

	return info, entitlements, nil
}

func readExecutableEntitlements(f *zip.File, remainingPlistsSize *uint64) (map[string]any, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", f.Name, err)
	}
	defer rc.Close()

	data, err := readEntitlements(&forwardReaderAt{r: bufio.NewReader(rc)}, int64(f.UncompressedSize64))
	if err == nil {
		_, err = io.Copy(io.Discard, rc)
	}
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", f.Name, err)
	}
	var entitlements map[string]any
	if data != nil {
		if err := consumePlistsSize(remainingPlistsSize, uint64(len(data))); err != nil {
			return nil, err
		}
		if err := newXMLPlistDecoder(data).Decode(&entitlements); err != nil {
			return nil, util.NewInvalidArgumentErrorf("entitlements of %s are invalid", f.Name)
		}
	}
	return entitlements, nil
}

func newXMLPlistDecoder(data []byte) *plist.Decoder {
	return plist.NewXMLDecoder(bytes.NewReader(bytes.TrimPrefix(data, charset.UTF8BOM)))
}

func decodeInfoPlist(name string, data []byte, remainingPlistsSize *uint64) (map[string]any, error) {
	dec, size := newXMLPlistDecoder(data), uint64(len(data))
	if bytes.HasPrefix(data, []byte(binaryPlistMagic)) {
		expandedSize, err := expandedBinaryPlistSize(data)
		if err != nil {
			return nil, util.NewInvalidArgumentErrorf("%s is invalid", name)
		}
		if expandedSize > maxPlistSize {
			return nil, util.NewInvalidArgumentErrorf("%s is too large", name)
		}
		dec, size = plist.NewBinaryDecoder(bytes.NewReader(data)), expandedSize
	}
	if err := consumePlistsSize(remainingPlistsSize, size); err != nil {
		return nil, err
	}
	var info map[string]any
	if err := dec.Decode(&info); err != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid", name)
	}
	return info, nil
}

func consumePlistsSize(remainingPlistsSize *uint64, size uint64) error {
	if size > *remainingPlistsSize {
		return util.NewInvalidArgumentErrorf("property lists must not exceed %d bytes in total", maxPlistsSize)
	}
	*remainingPlistsSize -= size
	return nil
}

func privacyPermissions(privacy, descriptions map[string]string) (map[string]string, error) {
	for key, description := range descriptions {
		if _, ok := privacy[key]; !ok {
			return nil, util.NewInvalidArgumentErrorf("appPermissions.privacy: %s is not a usage description key of the app", key)
		}
		if description == "" {
			return nil, util.NewInvalidArgumentErrorf("appPermissions.privacy: %s must not be empty", key)
		}
		privacy[key] = description
	}

	var missing []string
	for key, description := range privacy {
		if description == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, util.NewInvalidArgumentErrorf("appPermissions.privacy must provide usage descriptions for %s", strings.Join(missing, ", "))
	}
	return privacy, nil
}

func plistString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func isValidBundleIdentifier(id string) bool {
	return bundleIdentifierPattern.MatchString(id) && id != "." && id != ".."
}

func isUsageDescriptionKey(key string) bool {
	return key != "" && strings.Contains(key[1:], "UsageDescription")
}

func unqualifiedKey(key string) string {
	for _, device := range []string{"~iphone", "~ipad", "~ipod"} {
		if base, ok := strings.CutSuffix(key, device); ok {
			key = base
			break
		}
	}
	return strings.TrimSuffix(key, "-iphoneos")
}

func isValidURL(s string) bool {
	if !validation.IsValidURL(s) || strings.ContainsFunc(s, func(r rune) bool {
		return r <= ' ' || r > '~' || strings.ContainsRune("\"<>\\^`{|}", r)
	}) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Hostname() != ""
}

func isValidVersion(v string) bool {
	_, err := version.NewVersion(v)
	return err == nil
}

func normalizeTintColor(field, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !tintColorPattern.MatchString(value) {
		return "", util.NewInvalidArgumentErrorf("%s must be a hex color like #RRGGBB", field)
	}
	return "#" + strings.ToUpper(strings.TrimPrefix(value, "#")), nil
}

func decodeJSON(r io.Reader, v any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxJSONSize+1))
	if err != nil {
		return util.NewInvalidArgumentErrorf("invalid JSON: %v", err)
	}
	if len(data) > maxJSONSize {
		return util.NewInvalidArgumentErrorf("JSON must not exceed %d bytes", maxJSONSize)
	}
	if !json.Valid(data) {
		return util.NewInvalidArgumentErrorf("invalid JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return util.NewInvalidArgumentErrorf("invalid JSON: %v", err)
	}
	return nil
}
