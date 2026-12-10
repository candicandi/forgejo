// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"forgejo.org/modules/container"
	"forgejo.org/modules/json"
	"forgejo.org/modules/packages"
	"forgejo.org/modules/util"
)

const (
	adpManifestName  = "manifest.json"
	adpSignatureName = "signature"

	maxADPFiles      = 1024
	maxSignatureSize = 1 << 20
)

var (
	marketplaceIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
	assetFilenamePattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]*\.ipa$`)
)

// ADPFile represents a file of an alternative distribution package
type ADPFile struct {
	Name   string
	Size   int64
	IsLead bool
	file   *zip.File
}

type adpUploadMetadata struct {
	commonUploadMetadata
	AppPermissions AppPermissions `json:"appPermissions"`
}

type adpManifest struct {
	AppleItemID           string `json:"appleItemId"`
	BundleID              string `json:"bundleId"`
	ShortVersionString    string `json:"shortVersionString"`
	BundleVersion         string `json:"bundleVersion"`
	MinimumSystemVersions struct {
		IOS string `json:"ios"`
	} `json:"minimumSystemVersions"`
	Variants []struct {
		AssetPath      string          `json:"assetPath"`
		VariantDetails adpAssetDetails `json:"variantDetails"`
	} `json:"variants"`
	Deltas []struct {
		AssetPath    string          `json:"assetPath"`
		DeltaDetails adpAssetDetails `json:"deltaDetails"`
	} `json:"deltas"`
}

type adpAssetDetails struct {
	CompressedSize uint64 `json:"compressedSize"`
}

// ParseADP parses the AltStore PAL package upload and lists manifest.json as the last file
func ParseADP(r io.ReaderAt, size int64, metadata io.Reader) (*Package, error) {
	var um adpUploadMetadata
	if err := decodeJSON(metadata, &um); err != nil {
		return nil, err
	}
	if um.Name == "" || um.DeveloperName == "" || um.LocalizedDescription == "" {
		return nil, util.NewInvalidArgumentErrorf("name, developerName and localizedDescription are required")
	}

	m, err := (&uploadMetadata{commonUploadMetadata: um.commonUploadMetadata}).toMetadata()
	if err != nil {
		return nil, err
	}

	if err := validateAppPermissions(&um.AppPermissions); err != nil {
		return nil, err
	}
	m.Entitlements = slices.Sorted(container.SetOf(um.AppPermissions.Entitlements...).Seq())
	m.Privacy = um.AppPermissions.Privacy

	files, err := readADPFiles(r, size)
	if err != nil {
		return nil, err
	}

	manifest, err := readADPManifest(files[adpManifestName])
	if err != nil {
		return nil, err
	}

	m.BundleIdentifier = manifest.BundleID
	m.Version = manifest.ShortVersionString
	m.BuildVersion = manifest.BundleVersion
	packageVersion, err := validatePackageVersion(m)
	if err != nil {
		return nil, err
	}

	m.MarketplaceID = manifest.AppleItemID
	if !marketplaceIDPattern.MatchString(m.MarketplaceID) {
		return nil, util.NewInvalidArgumentErrorf("appleItemId is invalid")
	}
	if _, err := strconv.ParseUint(m.MarketplaceID, 10, 64); err != nil {
		return nil, util.NewInvalidArgumentErrorf("appleItemId is invalid")
	}

	m.MinOSVersion = manifest.MinimumSystemVersions.IOS
	if m.MinOSVersion != "" && !osVersionPattern.MatchString(m.MinOSVersion) {
		return nil, util.NewInvalidArgumentErrorf("minimumSystemVersions.ios is invalid")
	}

	if len(manifest.Variants) == 0 {
		return nil, util.NewInvalidArgumentErrorf("variants is missing")
	}

	signature, ok := files[adpSignatureName]
	if !ok || signature.UncompressedSize64 == 0 {
		return nil, util.NewInvalidArgumentErrorf("signature is missing")
	}
	if signature.UncompressedSize64 > maxSignatureSize {
		return nil, util.NewInvalidArgumentErrorf("signature is too large")
	}

	pck := &Package{
		Name:     m.BundleIdentifier,
		Version:  packageVersion,
		Metadata: m,
		Files:    []*ADPFile{newADPFile(adpSignatureName, signature)},
	}

	assetPaths := make(container.Set[string], len(manifest.Variants)+len(manifest.Deltas))
	maxAssetsSize, assetsSize := 2*uint64(size), uint64(0)
	addAsset := func(dir, assetPath string, details adpAssetDetails) error {
		filename, ok := strings.CutPrefix(assetPath, dir)
		if !ok || len(assetPath) > maxFilenameSize || !assetFilenamePattern.MatchString(filename) {
			return util.NewInvalidArgumentErrorf("assetPath %q is invalid", assetPath)
		}
		if !assetPaths.Add(strings.ToLower(assetPath)) {
			return util.NewInvalidArgumentErrorf("duplicate assetPath %q", assetPath)
		}
		f, ok := files[assetPath]
		if !ok {
			return util.NewInvalidArgumentErrorf("%s is missing", assetPath)
		}
		if f.UncompressedSize64 != details.CompressedSize {
			return util.NewInvalidArgumentErrorf("size of %s is invalid", assetPath)
		}
		if f.UncompressedSize64 > maxAssetsSize-assetsSize {
			return util.NewInvalidArgumentErrorf("variants and deltas are too large")
		}
		assetsSize += f.UncompressedSize64
		pck.Files = append(pck.Files, newADPFile(assetPath, f))
		return nil
	}
	for _, v := range manifest.Variants {
		if err := addAsset("variant/", v.AssetPath, v.VariantDetails); err != nil {
			return nil, err
		}
		m.Size = max(m.Size, int64(v.VariantDetails.CompressedSize))
	}
	for _, d := range manifest.Deltas {
		if err := addAsset("delta/", d.AssetPath, d.DeltaDetails); err != nil {
			return nil, err
		}
	}

	pck.Files = append(pck.Files, newADPFile(adpManifestName, files[adpManifestName]))
	if len(pck.Files) != len(files) {
		stored := make(container.Set[string], len(pck.Files))
		for _, f := range pck.Files {
			stored.Add(f.Name)
		}
		for _, name := range slices.Sorted(maps.Keys(files)) {
			if !stored.Contains(name) {
				return nil, util.NewInvalidArgumentErrorf("unexpected %q", files[name].Name)
			}
		}
	}

	return pck, nil
}

func validateAppPermissions(permissions *AppPermissions) error {
	if slices.Contains(permissions.Entitlements, "") {
		return util.NewInvalidArgumentErrorf("appPermissions.entitlements must not contain empty values")
	}
	for key, description := range permissions.Privacy {
		if !isUsageDescriptionKey(key) {
			return util.NewInvalidArgumentErrorf("appPermissions.privacy: %s is not a usage description key", key)
		}
		if description == "" {
			return util.NewInvalidArgumentErrorf("appPermissions.privacy: %s must not be empty", key)
		}
	}
	return nil
}

func readADPFiles(r io.ReaderAt, size int64) (map[string]*zip.File, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("file is not a valid .zip archive: %v", err)
	}
	if len(zr.File) > maxADPFiles {
		return nil, util.NewInvalidArgumentErrorf("archive must not contain more than %d files", maxADPFiles)
	}

	entries := make([]*zip.File, 0, len(zr.File))
	names := make(container.Set[string], len(zr.File))
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, "/") {
			entries = append(entries, f)
			names.Add(f.Name)
		}
	}

	root := ""
	if !names.Contains(adpManifestName) {
		if len(entries) == 0 {
			return nil, util.NewInvalidArgumentErrorf("%s is missing", adpManifestName)
		}
		dir, _, _ := strings.Cut(entries[0].Name, "/")
		root = dir + "/"
		if dir == "" || !names.Contains(root+adpManifestName) {
			return nil, util.NewInvalidArgumentErrorf("%s is missing", adpManifestName)
		}
		for _, f := range entries {
			if !strings.HasPrefix(f.Name, root) {
				return nil, util.NewInvalidArgumentErrorf("%s is missing", adpManifestName)
			}
		}
	}

	files := make(map[string]*zip.File, len(entries))
	lowerNames := make(container.Set[string], len(entries))
	for _, f := range entries {
		name := strings.TrimPrefix(f.Name, root)
		if !lowerNames.Add(strings.ToLower(name)) {
			return nil, util.NewInvalidArgumentErrorf("duplicate %q", f.Name)
		}
		files[name] = f
	}
	return files, nil
}

func readADPManifest(f *zip.File) (*adpManifest, error) {
	if f.UncompressedSize64 > maxJSONSize {
		return nil, util.NewInvalidArgumentErrorf("%s is too large", adpManifestName)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", adpManifestName, err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", adpManifestName, err)
	}

	manifest := &adpManifest{}
	if !json.Valid(data) || json.Unmarshal(data, manifest) != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid", adpManifestName)
	}
	return manifest, nil
}

func newADPFile(name string, f *zip.File) *ADPFile {
	return &ADPFile{
		Name:   name,
		Size:   int64(f.UncompressedSize64),
		IsLead: name == adpManifestName,
		file:   f,
	}
}

// Open opens the file for reading and reports corrupt content as an invalid argument
func (f *ADPFile) Open() (io.ReadCloser, error) {
	rc, err := f.file.Open()
	if err != nil {
		return nil, util.NewInvalidArgumentErrorf("%s is invalid: %v", f.Name, err)
	}
	return &adpFileReader{ReadCloser: rc, name: f.Name}, nil
}

type adpFileReader struct {
	io.ReadCloser
	name string
}

func (r *adpFileReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if err != nil && err != io.EOF && !errors.As(err, new(*fs.PathError)) {
		err = util.NewInvalidArgumentErrorf("%s is invalid: %v", r.name, err)
	}
	return n, err
}

// HashedADPFile represents a hashed file of an alternative distribution package that is read again lazily
type HashedADPFile struct {
	file *ADPFile
	hash *packages.MultiHasher
	rc   io.ReadCloser
}

// Hash reads the file once to compute its hashes
func (f *ADPFile) Hash() (*HashedADPFile, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	hash := packages.NewMultiHasher()
	if _, err := io.Copy(hash, rc); err != nil {
		return nil, err
	}
	return &HashedADPFile{file: f, hash: hash}, nil
}

// Read implements io.Reader
func (f *HashedADPFile) Read(p []byte) (int, error) {
	if f.rc == nil {
		rc, err := f.file.Open()
		if err != nil {
			return 0, err
		}
		f.rc = rc
	}
	return f.rc.Read(p)
}

// Close implements io.Closer
func (f *HashedADPFile) Close() error {
	if f.rc == nil {
		return nil
	}
	return f.rc.Close()
}

// Size returns the size of the file
func (f *HashedADPFile) Size() int64 {
	return f.file.Size
}

// Sums gets the MD5, SHA1, SHA256, SHA512 and BLAKE2B checksums of the file
func (f *HashedADPFile) Sums() (hashMD5, hashSHA1, hashSHA256, hashSHA512, hashBlake2b []byte) {
	return f.hash.Sums()
}
