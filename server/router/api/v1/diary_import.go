package v1

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/internal/ratelimit"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	"github.com/usememos/memos/store"
)

const (
	maxArchiveSize   = 16 << 30
	importFreeMargin = 128 << 20
)

type importState struct {
	target    int32
	username  string
	preview   *v1pb.ImportMemoArchiveResponse
	selection [32]byte
}

func (s *APIV1Service) enoughImportSpace(size int64) bool {
	available, _, ok := dataVolumeSpace(s.Profile.Data)
	return !ok || (size >= 0 && available >= uint64(size)+importFreeMargin)
}

// ImportMemoArchive binds every chunk and the confirmation to one administrator
// and a specific target account. Preview is read-only with respect to user data.
func (s *APIV1Service) ImportMemoArchive(ctx context.Context, req *v1pb.ImportMemoArchiveRequest) (*v1pb.ImportMemoArchiveResponse, error) {
	admin, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	if admin.Role != store.RoleAdmin {
		return nil, status.Errorf(codes.PermissionDenied, "administrator required")
	}
	if len(req.Data) > uploadChunkSize {
		return nil, status.Errorf(codes.ResourceExhausted, "chunk exceeds upload limit")
	}
	if req.Action == v1pb.ImportMemoArchiveRequest_OPEN {
		return s.openImport(ctx, admin.ID, req)
	}
	u, err := s.importUploads.resume(req.UploadId, admin.ID)
	if err != nil {
		return nil, err
	}
	defer u.mu.Unlock()
	if u.complete {
		return proto.CloneOf(u.state.preview), nil
	}
	if req.Action == v1pb.ImportMemoArchiveRequest_CANCEL {
		u.expireTime = time.Time{}
		_ = os.Remove(u.path)
		return &v1pb.ImportMemoArchiveResponse{}, nil
	}
	if req.Target != "" || req.TotalSize != 0 || (req.Action != v1pb.ImportMemoArchiveRequest_WRITE && (len(req.Data) != 0 || req.WriteOffset != 0)) {
		return nil, status.Errorf(codes.InvalidArgument, "invalid archive request")
	}
	u.expireTime = time.Now().Add(uploadTTL)
	switch req.Action {
	case v1pb.ImportMemoArchiveRequest_WRITE:
		if u.state.preview != nil {
			return nil, status.Errorf(codes.FailedPrecondition, "archive is sealed")
		}
		if !s.enoughImportSpace(int64(len(req.Data))) {
			return nil, status.Errorf(codes.ResourceExhausted, "insufficient disk space")
		}
		if err := u.write(req.WriteOffset, req.Data, false); err != nil {
			return nil, err
		}
		return &v1pb.ImportMemoArchiveResponse{UploadId: req.UploadId, CommittedSize: u.committedSize, MaxChunkSize: uploadChunkSize}, nil
	case v1pb.ImportMemoArchiveRequest_PREVIEW, v1pb.ImportMemoArchiveRequest_COMMIT:
		if u.committedSize != u.totalSize {
			return nil, status.Errorf(codes.FailedPrecondition, "incomplete archive")
		}
		commit := req.Action == v1pb.ImportMemoArchiveRequest_COMMIT
		if commit && u.state.preview == nil {
			return nil, status.Errorf(codes.FailedPrecondition, "preview is required")
		}
		if !s.migrationMu.TryLock() {
			return nil, status.Errorf(codes.ResourceExhausted, "another storage operation is running")
		}
		defer s.migrationMu.Unlock()
		result, err := s.reviewImport(ctx, u, commit, req.KeepVisibility)
		if err != nil {
			return nil, err
		}
		result.UploadId = req.UploadId
		result.CommittedSize = u.committedSize
		result.MaxChunkSize = uploadChunkSize
		u.state.preview = proto.CloneOf(result)
		u.expireTime = time.Now().Add(uploadTTL)
		if commit {
			u.complete = true
			_ = os.Remove(u.path)
			if result.Memos > 0 {
				s.broadcastDiaryRefresh()
			}
		}
		return result, nil
	default:
		return nil, status.Errorf(codes.InvalidArgument, "unknown import action")
	}
}

func (s *APIV1Service) openImport(ctx context.Context, admin int32, req *v1pb.ImportMemoArchiveRequest) (*v1pb.ImportMemoArchiveResponse, error) {
	if req.UploadId != "" || req.TotalSize < 1 || req.TotalSize > maxArchiveSize || req.WriteOffset != 0 || len(req.Data) != 0 {
		return nil, status.Errorf(codes.InvalidArgument, "expected an archive of up to 16 GiB")
	}
	uid, err := ExtractUserIDFromName(req.Target)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid target")
	}
	account, err := s.Store.GetUser(ctx, &store.FindUser{ID: &uid})
	if err != nil || account == nil || account.RowStatus != store.Normal {
		return nil, status.Errorf(codes.NotFound, "active account required")
	}
	if err := s.charge(ratelimit.ScopeUploadUser, strconv.Itoa(int(admin))); err != nil {
		return nil, err
	}
	if !s.enoughImportSpace(req.TotalSize) {
		return nil, status.Errorf(codes.ResourceExhausted, "insufficient disk space")
	}
	dir := filepath.Join(s.Profile.Data, ".memos-uploads")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, status.Errorf(codes.Internal, "cannot stage archive")
	}
	id, _, err := s.importUploads.create(dir, "archive-", admin, req.TotalSize, importState{target: uid, username: account.Username})
	if err != nil {
		return nil, err
	}
	return &v1pb.ImportMemoArchiveResponse{UploadId: id, MaxChunkSize: uploadChunkSize, Account: account.Username}, nil
}

func (s *APIV1Service) reviewImport(ctx context.Context, u *uploadSession[importState], commit, keepVisibility bool) (*v1pb.ImportMemoArchiveResponse, error) {
	file, err := os.Open(u.path)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "archive is unavailable")
	}
	defer file.Close()
	archive, err := memoexport.Read(file, u.totalSize)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid Memos ZIP")
	}
	if archive.Manifest.Scope.Kind != memoexport.ScopeKindUser || archive.Manifest.Scope.User == nil ||
		archive.Manifest.Scope.User.Username != u.state.username {
		return nil, status.Errorf(codes.InvalidArgument, "archive account mismatch")
	}
	plan, result, err := s.planRestore(ctx, archive, u.state.target)
	if err != nil {
		return nil, err
	}
	// A concurrent import may have changed which UIDs are new even when
	// the preview totals still look identical.
	selection, err := json.Marshal(plan.Existing)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "could not check selection")
	}
	signature := sha256.Sum256(selection)
	if commit {
		previous := proto.CloneOf(u.state.preview)
		previous.UploadId, previous.CommittedSize, previous.MaxChunkSize = "", 0, 0
		if !proto.Equal(previous, result) || signature != u.state.selection {
			return nil, status.Errorf(codes.FailedPrecondition, "selection changed, preview again")
		}
		if !s.enoughImportSpace(result.AttachmentBytes) {
			return nil, status.Errorf(codes.ResourceExhausted, "insufficient disk space")
		}
	}
	// Files are addressed by validated UIDs in an exclusively created directory.
	// No entry name from the ZIP is used as an operating system path.
	var dir string
	if commit && result.Attachments > 0 {
		dir, err = os.MkdirTemp(s.Profile.Data, "restore-")
		if err != nil {
			return nil, status.Errorf(codes.Internal, "cannot prepare import directory")
		}
		defer func() {
			if !result.Committed {
				_ = os.RemoveAll(dir)
			}
		}()
	}
	if err := stageImportFiles(ctx, archive, plan, dir); err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Errorf(codes.InvalidArgument, "attachment verification or staging failed")
	}
	if !commit {
		u.state.selection = signature
		return result, nil
	}
	if !keepVisibility {
		for _, entry := range plan.New {
			entry.Memo.Visibility = store.Private
		}
	}
	if err := s.Store.RestoreDiary(ctx, plan); err != nil {
		if errors.Is(err, store.ErrDiarySelection) {
			return nil, status.Errorf(codes.FailedPrecondition, "selection changed, preview again")
		}
		return nil, status.Errorf(codes.Internal, "unable to restore entries")
	}
	result.Committed = true
	return result, nil
}

type importWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w importWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(p)
}

func stageImportFiles(ctx context.Context, archive *memoexport.File, plan *store.DiaryRestore, dir string) error {
	targets := make(map[string]*store.Attachment)
	for _, item := range plan.New {
		for _, a := range item.Files {
			targets[a.UID] = a
		}
	}
	for _, item := range archive.Memos {
		for k := range item.Attachments {
			a := &item.Attachments[k]
			if a.Path == "" {
				continue
			}
			dest := targets[a.UID]
			if dir == "" || dest == nil {
				// Preview checks the integrity of every binary, including duplicates.
				if dir == "" {
					if err := archive.CopyAttachment(importWriter{ctx, io.Discard}, a); err != nil {
						return err
					}
				}
				continue
			}
			path := filepath.Join(dir, a.UID+".blob")
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			err = archive.CopyAttachment(importWriter{ctx, f}, a)
			if err == nil {
				err = f.Sync()
			}
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			dest.Reference = filepath.ToSlash(filepath.Join(filepath.Base(dir), filepath.Base(path)))
		}
	}
	return ctx.Err()
}
