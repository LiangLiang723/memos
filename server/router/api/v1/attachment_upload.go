package v1

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/internal/ratelimit"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
)

type attachmentUploadState struct {
	meta   *v1pb.Attachment
	uid    string
	result *v1pb.Attachment
}

// UploadAttachment resumes an owner-scoped upload and commits its final attachment once.
func (s *APIV1Service) UploadAttachment(ctx context.Context, req *v1pb.UploadAttachmentRequest) (*v1pb.UploadAttachmentResponse, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get upload owner")
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "authentication required")
	}
	if len(req.GetData()) > uploadChunkSize {
		return nil, status.Errorf(codes.ResourceExhausted, "chunk exceeds upload limit")
	}
	var u *uploadSession[attachmentUploadState]
	id := req.GetUploadId()
	if spec := req.GetSpec(); spec != nil {
		if err := s.charge(ratelimit.ScopeUploadUser, strconv.Itoa(int(user.ID))); err != nil {
			return nil, err
		}
		if req.Cancel || req.WriteOffset != 0 || spec.TotalSize < int64(len(req.Data)) || len(spec.GetAttachment().GetContent()) != 0 || proto.Size(spec) > 64<<10 {
			return nil, status.Errorf(codes.InvalidArgument, "invalid upload metadata")
		}
		item, err := s.attachmentMetadata(ctx, user, spec.Attachment, spec.AttachmentId, spec.TotalSize)
		if err != nil {
			return nil, err
		}
		dir := filepath.Join(s.Profile.Data, ".memos-uploads")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, status.Errorf(codes.Internal, "could not create upload directory")
		}
		state := attachmentUploadState{meta: proto.Clone(spec.Attachment).(*v1pb.Attachment), uid: item.UID}
		var createErr error
		id, u, createErr = s.attachmentUploads.create(dir, "chunk-", user.ID, spec.TotalSize, state)
		if createErr != nil {
			return nil, createErr
		}
		u.mu.Lock()
	} else if id != "" {
		u, err = s.attachmentUploads.resume(id, user.ID)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, status.Errorf(codes.InvalidArgument, "spec or upload ID is required")
	}
	defer u.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	if req.Cancel {
		if !u.complete {
			u.expireTime = time.Time{}
			_ = os.Remove(u.path)
		}
		return &v1pb.UploadAttachmentResponse{UploadId: id, CommittedSize: u.committedSize}, nil
	}
	if !u.complete {
		if err := u.write(req.WriteOffset, req.Data, req.FinishWrite); err != nil {
			return nil, err
		}
		u.expireTime = time.Now().Add(uploadTTL)
		if req.FinishWrite {
			if u.committedSize != u.totalSize {
				return nil, status.Errorf(codes.FailedPrecondition, "upload incomplete")
			}
			file, err := os.Open(u.path)
			if err != nil {
				return nil, status.Errorf(codes.Internal, "upload data unavailable")
			}
			result, err := s.persistAttachment(ctx, user, u.state.meta, u.state.uid, file, u.totalSize)
			_ = file.Close()
			if err != nil {
				return nil, err
			}
			u.complete = true
			u.state.result = result
			_ = os.Remove(u.path)
		}
	}
	return &v1pb.UploadAttachmentResponse{UploadId: id, CommittedSize: u.committedSize, MaxChunkSize: uploadChunkSize, Attachment: u.state.result}, nil
}
