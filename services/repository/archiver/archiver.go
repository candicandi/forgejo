// Copyright 2020 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package archiver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"forgejo.org/models/db"
	repo_model "forgejo.org/models/repo"
	"forgejo.org/modules/git"
	"forgejo.org/modules/gitrepo"
	"forgejo.org/modules/graceful"
	"forgejo.org/modules/httplib"
	"forgejo.org/modules/log"
	"forgejo.org/modules/process"
	"forgejo.org/modules/queue"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/storage"
)

// ArchiveRequest defines the parameters of an archive request, which notably
// includes the specific repository being archived as well as the commit, the
// name by which it was requested, and the kind of archive being requested.
// This is entirely opaque to external entities, though, and mostly used as a
// handle elsewhere.
type ArchiveRequest struct {
	RepoID    int64
	refName   string
	Type      git.ArchiveType
	CommitID  string
	ReleaseID int64
}

// UnknownArchiveFormatError request archive format is not supported
type UnknownArchiveFormatError struct {
	RequestFormat string
}

// Error implements error
func (err UnknownArchiveFormatError) Error() string {
	return fmt.Sprintf("unknown format: %s", err.RequestFormat)
}

func IsUnknownArchiveFormatError(err error) bool {
	_, ok := errors.AsType[UnknownArchiveFormatError](err)
	return ok
}

// RepoRefNotFoundError is returned when a requested reference (commit, tag) was not found.
type RepoRefNotFoundError struct {
	RefName string
}

// Error implements error.
func (e RepoRefNotFoundError) Error() string {
	return fmt.Sprintf("unrecognized repository reference: %s", e.RefName)
}

func IsRepoRefNotFoundError(err error) bool {
	_, ok := errors.AsType[RepoRefNotFoundError](err)
	return ok
}

func ParseFileName(uri string) (ext string, tp git.ArchiveType, err error) {
	switch {
	case strings.HasSuffix(uri, ".zip"):
		ext = ".zip"
		tp = git.ZIP
	case strings.HasSuffix(uri, ".tar.gz"):
		ext = ".tar.gz"
		tp = git.TARGZ
	case strings.HasSuffix(uri, ".bundle"):
		ext = ".bundle"
		tp = git.BUNDLE
	default:
		return "", 0, UnknownArchiveFormatError{RequestFormat: uri}
	}
	return ext, tp, nil
}

// NewRequest creates an archival request, based on the URI.  The
// resulting ArchiveRequest is suitable for being passed to Await()
// if it's determined that the request still needs to be satisfied.
func NewRequest(ctx context.Context, repoID int64, repo *git.Repository, refName string, fileType git.ArchiveType) (*ArchiveRequest, error) {
	if fileType < git.ZIP || fileType > git.BUNDLE {
		return nil, UnknownArchiveFormatError{RequestFormat: fileType.String()}
	}

	r := &ArchiveRequest{
		RepoID:  repoID,
		refName: refName,
		Type:    fileType,
	}

	// Get corresponding commit.
	commitID, err := repo.ConvertToGitID(r.refName)
	if err != nil {
		return nil, RepoRefNotFoundError{RefName: r.refName}
	}

	r.CommitID = commitID.String()

	release, err := repo_model.GetRelease(ctx, repoID, r.refName)
	if err != nil {
		if !repo_model.IsErrReleaseNotExist(err) {
			return nil, err
		}
	}
	if release != nil {
		r.ReleaseID = release.ID
	}

	return r, nil
}

// GetArchiveName returns the name of the caller, based on the ref used by the
// caller to create this request.
func (aReq *ArchiveRequest) GetArchiveName() string {
	return strings.ReplaceAll(aReq.refName, "/", "-") + "." + aReq.Type.String()
}

// Await awaits the completion of an ArchiveRequest. If the archive has
// already been prepared the method returns immediately. Otherwise an archiver
// process will be started and its completion awaited. On success the returned
// RepoArchiver may be used to download the archive. Note that even if the
// context is cancelled/times out a started archiver will still continue to run
// in the background.
func (aReq *ArchiveRequest) Await(ctx context.Context) (*repo_model.RepoArchiver, error) {
	archiver, err := repo_model.GetRepoArchiver(ctx, aReq.RepoID, aReq.Type, aReq.CommitID)
	if err != nil {
		return nil, fmt.Errorf("repo_model.GetRepoArchiver: %w", err)
	}

	if setting.Repository.Archive.CacheBehavior == setting.RepoArchiveCacheNever {
		// No archive is going to be generated for this request, stream it.
		// (This instance isn't going to be committed.)
		archiver = &repo_model.RepoArchiver{
			RepoID:   aReq.RepoID,
			Type:     aReq.Type,
			CommitID: aReq.CommitID,
			Status:   repo_model.ArchiverReady,
		}
	}

	if archiver != nil {
		if repo, err := repo_model.GetRepositoryByID(ctx, aReq.RepoID); err == nil {
			archiver.DownloadName = repo.Name + "-" + aReq.GetArchiveName()
		} else {
			return nil, fmt.Errorf("repo_model.GetRepositoryByID: %w", err)
		}
		archiver.ReleaseID = aReq.ReleaseID
	}

	if archiver != nil && archiver.Status == repo_model.ArchiverReady {
		// Archive already generated or will be streamed, we're done.
		return archiver, nil
	}

	if err := StartArchive(aReq); err != nil {
		return nil, fmt.Errorf("archiver.StartArchive: %w", err)
	}

	poll := time.NewTicker(time.Second * 1)
	defer poll.Stop()

	for {
		select {
		case <-graceful.GetManager().HammerContext().Done():
			// System stopped.
			return nil, graceful.GetManager().HammerContext().Err()
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-poll.C:
			archiver, err = repo_model.GetRepoArchiver(ctx, aReq.RepoID, aReq.Type, aReq.CommitID)
			if err != nil {
				return nil, fmt.Errorf("repo_model.GetRepoArchiver: %w", err)
			}
			if archiver != nil && archiver.Status == repo_model.ArchiverReady {
				archiver.ReleaseID = aReq.ReleaseID
				return archiver, nil
			}
		}
	}
}

// doArchive satisfies the ArchiveRequest being passed in.  Processing
// will occur in a separate goroutine, as this phase may take a while to
// complete.  If the archive already exists, doArchive will not do
// anything.  In all cases, the caller should be examining the *ArchiveRequest
// being returned for completion, as it may be different than the one they passed
// in.
func doArchive(ctx context.Context, r *ArchiveRequest) (*repo_model.RepoArchiver, error) {
	ctx, _, finished := process.GetManager().AddContext(ctx, fmt.Sprintf("ArchiveRequest[%d]: %s", r.RepoID, r.GetArchiveName()))
	defer finished()

	archiver, err := repo_model.GetRepoArchiver(ctx, r.RepoID, r.Type, r.CommitID)
	if err != nil {
		return nil, err
	}

	if archiver != nil {
		// FIXME: If another process are generating it, we think it's not ready and just return
		// Or we should wait until the archive generated.
		if archiver.Status == repo_model.ArchiverGenerating {
			return nil, nil
		}
	} else {
		archiver = &repo_model.RepoArchiver{
			RepoID:   r.RepoID,
			Type:     r.Type,
			CommitID: r.CommitID,
			Status:   repo_model.ArchiverGenerating,
		}
		if err := db.Insert(ctx, archiver); err != nil {
			return nil, err
		}
	}

	archiveRelPath := archiver.RelativePath()
	_, err = storage.RepoArchives.Stat(archiveRelPath)
	if err == nil {
		if archiver.Status == repo_model.ArchiverGenerating {
			archiver.Status = repo_model.ArchiverReady
			if err = repo_model.UpdateRepoArchiverStatus(ctx, archiver); err != nil {
				return nil, err
			}
		}
		return archiver, nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("unable to stat archive: %w", err)
	}

	rd, wr := io.Pipe()
	defer func() {
		wr.Close()
		rd.Close()
	}()
	repo, err := repo_model.GetRepositoryByID(ctx, archiver.RepoID)
	if err != nil {
		return nil, fmt.Errorf("archiver.LoadRepo failed: %w", err)
	}

	gitRepo, err := gitrepo.OpenRepository(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer gitRepo.Close()

	done := gitRepo.CreateArchive(ctx, archiver.CommitID, archiver.Type, wr)

	if _, err := storage.RepoArchives.Save(archiveRelPath, rd, -1); err != nil {
		return nil, fmt.Errorf("unable to write archive: %w", err)
	}

	err = <-done
	if err != nil {
		return nil, err
	}

	if archiver.Status == repo_model.ArchiverGenerating {
		archiver.Status = repo_model.ArchiverReady
		if err = repo_model.UpdateRepoArchiverStatus(ctx, archiver); err != nil {
			return nil, err
		}
	}

	return archiver, nil
}

// AddImmutableLink fulfills the Lockable HTTP Tarball Protocol as specified in
// https://nix.dev/manual/nix/2.25/protocols/tarball-fetcher
func AddImmutableLink(header http.Header, repo *repo_model.Repository, archiver *repo_model.RepoArchiver) {
	// Only tarballs are supported by Nix
	if archiver.Type == git.TARGZ {
		header.Add("Link", fmt.Sprintf(`<%s/archive/%s.%s?rev=%s>; rel="immutable"`,
			repo.APIURL(),
			archiver.CommitID,
			archiver.Type.String(),
			archiver.CommitID,
		))
	}
}

// GetDirectServeURL returns a direct URL to the archive, if configured for S3 storage
func GetDirectServeURL(archiver *repo_model.RepoArchiver) (*url.URL, error) {
	if setting.RepoArchive.Storage.MinioConfig.ServeDirect {
		// If we have a signed url (S3, object storage), redirect to this directly.
		return storage.RepoArchives.URL(archiver.RelativePath(), archiver.DownloadName, nil)
	}
	return nil, nil
}

// ServeArchiveReader fulfills an HTTP request
func ServeArchiveReader(w http.ResponseWriter, r *http.Request, archiver *repo_model.RepoArchiver) error {
	contentType := ""
	switch archiver.Type {
	case git.ZIP:
		contentType = "application/zip"
	case git.TARGZ:
		// Per RFC6713.
		contentType = "application/gzip"
	}

	opts := &httplib.ServeHeaderOptions{
		ContentType:  contentType,
		Filename:     archiver.DownloadName,
		LastModified: archiver.CreatedUnix.AsLocalTime(),
	}

	obj, err := storage.RepoArchives.Open(archiver.RelativePath())
	if err == nil {
		httplib.ServeSetHeaders(w, opts)
		http.ServeContent(w, r, opts.Filename, opts.LastModified, obj)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	repo, err := repo_model.GetRepositoryByID(r.Context(), archiver.RepoID)
	if err != nil {
		return fmt.Errorf("archiver.LoadRepo failed: %w", err)
	}

	gitRepo, err := gitrepo.OpenRepository(r.Context(), repo)
	if err != nil {
		return err
	}
	defer gitRepo.Close()

	done := gitRepo.CreateArchive(r.Context(), archiver.CommitID, archiver.Type, w)
	if err = <-done; err != nil {
		// This error condition is problematic. This branch is reading data from `git archive` and
		// writing it as the HTTP response body using `Transfer-Encoding: chunked` without buffering
		// (to minimize server resource use). if `git archive` crashes, it's not possible to write
		// an Internal Server Error (headers are already sent) nor just terminate the processing of
		// the request (the user-agent will save a truncated file). The only way to abort the TCP
		// connection underlying this HTTP request that Go allows is panicking with this specific
		// error. It also has to be special-cased in all middleware.
		panic(http.ErrAbortHandler)
	}
	return nil
}

var archiverQueue *queue.WorkerPoolQueue[*ArchiveRequest]

// Init initializes archiver
func Init(ctx context.Context) error {
	handler := func(items ...*ArchiveRequest) []*ArchiveRequest {
		for _, archiveReq := range items {
			log.Trace("ArchiverData Process: %#v", archiveReq)
			if archiver, err := doArchive(ctx, archiveReq); err != nil {
				log.Error("Archive %v failed: %v", archiveReq, err)
			} else {
				log.Trace("ArchiverData Success: %#v", archiver)
			}
		}
		return nil
	}

	archiverQueue = queue.CreateUniqueQueue(graceful.GetManager().ShutdownContext(), "repo-archive", handler)
	if archiverQueue == nil {
		return errors.New("unable to create repo-archive queue")
	}
	go graceful.GetManager().RunWithCancel(archiverQueue)

	return nil
}

// StartArchive push the archive request to the queue
func StartArchive(request *ArchiveRequest) error {
	has, err := archiverQueue.Has(request)
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	return archiverQueue.Push(request)
}

func deleteOldRepoArchiver(ctx context.Context, archiver *repo_model.RepoArchiver) error {
	if _, err := db.DeleteByID[repo_model.RepoArchiver](ctx, archiver.ID); err != nil {
		return err
	}
	p := archiver.RelativePath()
	if err := storage.RepoArchives.Delete(p); err != nil {
		log.Error("delete repo archive file failed: %v", err)
	}
	return nil
}

// DeleteOldRepositoryArchives deletes old repository archives.
func DeleteOldRepositoryArchives(ctx context.Context, olderThan time.Duration) error {
	log.Trace("Doing: ArchiveCleanup")

	for {
		archivers, err := db.Find[repo_model.RepoArchiver](ctx, repo_model.FindRepoArchiversOption{
			ListOptions: db.ListOptions{
				PageSize: 100,
				Page:     1,
			},
			OlderThan: olderThan,
		})
		if err != nil {
			log.Trace("Error: ArchiveClean: %v", err)
			return err
		}

		for _, archiver := range archivers {
			if err := deleteOldRepoArchiver(ctx, archiver); err != nil {
				return err
			}
		}
		if len(archivers) < 100 {
			break
		}
	}

	log.Trace("Finished: ArchiveCleanup")
	return nil
}

// DeleteRepositoryArchives deletes all repositories' archives.
func DeleteRepositoryArchives(ctx context.Context) error {
	if err := repo_model.DeleteAllRepoArchives(ctx); err != nil {
		return err
	}
	return storage.Clean(storage.RepoArchives)
}
