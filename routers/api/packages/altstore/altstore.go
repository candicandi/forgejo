// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package altstore

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	packages_model "forgejo.org/models/packages"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/json"
	"forgejo.org/modules/optional"
	packages_module "forgejo.org/modules/packages"
	altstore_module "forgejo.org/modules/packages/altstore"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/sync"
	"forgejo.org/modules/util"
	"forgejo.org/routers/api/packages/helper"
	"forgejo.org/services/context"
	packages_service "forgejo.org/services/packages"
)

const maxSourceMetadataSize = 65535

func apiError(ctx *context.Context, status int, obj any) {
	helper.LogAndProcessError(ctx, status, obj, func(message string) {
		type Error struct {
			Error string `json:"error"`
		}
		ctx.JSON(status, Error{
			Error: message,
		})
	})
}

// GetSource generates the AltStore source
func GetSource(ctx *context.Context) {
	value, err := user_model.GetSetting(ctx, ctx.Package.Owner.ID, altstore_module.SettingKeySource)
	if err != nil {
		if errors.Is(err, util.ErrNotExist) {
			apiError(ctx, http.StatusNotFound, err)
		} else {
			apiError(ctx, http.StatusInternalServerError, err)
		}
		return
	}

	sourceMetadata := &altstore_module.SourceMetadata{}
	if err := json.Unmarshal([]byte(value), sourceMetadata); err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}

	pvs, _, err := packages_model.SearchVersions(ctx, &packages_model.PackageSearchOptions{
		OwnerID:    ctx.Package.Owner.ID,
		Type:       packages_model.TypeAltStore,
		IsInternal: optional.Some(false),
	})
	if err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}

	baseURL := setting.AppURL + "api/packages/" + url.PathEscape(ctx.Package.Owner.Name) + "/altstore"

	versions := make([]*altstore_module.StoredVersion, 0, len(pvs))
	for _, pv := range pvs {
		metadata := &altstore_module.Metadata{}
		if err := json.Unmarshal([]byte(pv.MetadataJSON), metadata); err != nil {
			apiError(ctx, http.StatusInternalServerError, err)
			return
		}

		versions = append(versions, &altstore_module.StoredVersion{
			Metadata: metadata,
			Created:  pv.CreatedUnix.AsTime(),
			DownloadURL: strings.Join([]string{
				baseURL,
				url.PathEscape(metadata.BundleIdentifier),
				url.PathEscape(pv.Version),
				url.PathEscape(createFilename(metadata.BundleIdentifier, pv.Version)),
			}, "/"),
		})
	}

	ctx.JSON(http.StatusOK, altstore_module.BuildSource(sourceMetadata, versions))
}

// UpdateSourceMetadata sets the fields of the AltStore source
func UpdateSourceMetadata(ctx *context.Context) {
	sourceMetadata, err := altstore_module.ParseSourceMetadata(ctx.Req.Body)
	if err != nil {
		if errors.Is(err, util.ErrInvalidArgument) {
			apiError(ctx, http.StatusBadRequest, err)
		} else {
			apiError(ctx, http.StatusInternalServerError, err)
		}
		return
	}

	data, err := json.Marshal(sourceMetadata)
	if err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}
	if len(data) > maxSourceMetadataSize {
		apiError(ctx, http.StatusBadRequest, "source metadata is too large")
		return
	}

	if err := user_model.SetUserSetting(ctx, ctx.Package.Owner.ID, altstore_module.SettingKeySource, string(data)); err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

// DeleteSourceMetadata deletes the source metadata
func DeleteSourceMetadata(ctx *context.Context) {
	if _, err := user_model.GetSetting(ctx, ctx.Package.Owner.ID, altstore_module.SettingKeySource); err != nil {
		if errors.Is(err, util.ErrNotExist) {
			apiError(ctx, http.StatusNotFound, err)
		} else {
			apiError(ctx, http.StatusInternalServerError, err)
		}
		return
	}

	if err := user_model.DeleteUserSetting(ctx, ctx.Package.Owner.ID, altstore_module.SettingKeySource); err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

var uploadLock = sync.MutexMap{}

// UploadPackageFile creates a new package version from an .ipa file and its metadata
func UploadPackageFile(ctx *context.Context) {
	file, err := formFileReadCloser(ctx, "file")
	if err != nil {
		apiError(ctx, http.StatusBadRequest, "unable to read file")
		return
	}
	defer file.Close()

	metadata, err := formFileReadCloser(ctx, "metadata")
	if err != nil {
		apiError(ctx, http.StatusBadRequest, "unable to read metadata")
		return
	}
	defer metadata.Close()

	buf, err := packages_module.CreateHashedBufferFromReader(file)
	if err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}
	defer buf.Close()

	pck, err := altstore_module.ParseIPA(buf, metadata)
	if err != nil {
		if errors.Is(err, util.ErrInvalidArgument) {
			apiError(ctx, http.StatusBadRequest, err)
		} else {
			apiError(ctx, http.StatusInternalServerError, err)
		}
		return
	}

	defer uploadLock.Lock(fmt.Sprintf("%d/%s", ctx.Package.Owner.ID, strings.ToLower(pck.Name)))()

	p, err := packages_model.GetPackageByName(ctx, ctx.Package.Owner.ID, packages_model.TypeAltStore, pck.Name)
	if err != nil && !errors.Is(err, packages_model.ErrPackageNotExist) {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}
	if p != nil && p.Name != pck.Name {
		hasVersions, err := packages_model.ExistVersion(ctx, &packages_model.PackageSearchOptions{PackageID: p.ID})
		if err != nil {
			apiError(ctx, http.StatusInternalServerError, err)
			return
		}
		if !hasVersions {
			apiError(ctx, http.StatusBadRequest, fmt.Sprintf("bundle identifier %s differs in case from the package %s, which has no versions left and will be removed by the package cleanup task", pck.Name, p.Name))
			return
		}
		apiError(ctx, http.StatusBadRequest, fmt.Sprintf("bundle identifier %s differs in case from the existing package %s", pck.Name, p.Name))
		return
	}

	if _, err := buf.Seek(0, io.SeekStart); err != nil {
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}

	_, _, err = packages_service.CreatePackageAndAddFile(
		ctx,
		&packages_service.PackageCreationInfo{
			PackageInfo: packages_service.PackageInfo{
				Owner:       ctx.Package.Owner,
				PackageType: packages_model.TypeAltStore,
				Name:        pck.Name,
				Version:     pck.Version,
			},
			SemverCompatible: true,
			Creator:          ctx.Doer,
			Metadata:         pck.Metadata,
		},
		&packages_service.PackageFileCreationInfo{
			PackageFileInfo: packages_service.PackageFileInfo{
				Filename: createFilename(pck.Name, pck.Version),
			},
			Creator: ctx.Doer,
			Data:    buf,
			IsLead:  true,
		},
	)
	if err != nil {
		switch err {
		case packages_model.ErrDuplicatePackageVersion:
			apiError(ctx, http.StatusConflict, err)
		case packages_service.ErrQuotaTotalCount, packages_service.ErrQuotaTypeSize, packages_service.ErrQuotaTotalSize:
			apiError(ctx, http.StatusForbidden, err)
		default:
			apiError(ctx, http.StatusInternalServerError, err)
		}
		return
	}

	ctx.Status(http.StatusCreated)
}

// DownloadPackageFile serves the content of a package
func DownloadPackageFile(ctx *context.Context) {
	s, u, pf, err := packages_service.GetFileStreamByPackageNameAndVersion(
		ctx,
		&packages_service.PackageInfo{
			Owner:       ctx.Package.Owner,
			PackageType: packages_model.TypeAltStore,
			Name:        ctx.Params("name"),
			Version:     ctx.Params("version"),
		},
		&packages_service.PackageFileInfo{
			Filename: ctx.Params("filename"),
		},
	)
	if err != nil {
		if err == packages_model.ErrPackageNotExist || err == packages_model.ErrPackageFileNotExist {
			apiError(ctx, http.StatusNotFound, err)
			return
		}
		apiError(ctx, http.StatusInternalServerError, err)
		return
	}

	helper.ServePackageFile(ctx, s, u, pf)
}

func formFileReadCloser(ctx *context.Context, formKey string) (io.ReadCloser, error) {
	multipartFile, _, err := ctx.Req.FormFile(formKey)
	if !errors.Is(err, http.ErrMissingFile) {
		return multipartFile, err
	}

	content := ctx.Req.FormValue(formKey)
	if content == "" {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

func createFilename(name, version string) string {
	return name + "-" + version + ".ipa"
}
