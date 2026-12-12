package v1

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	"github.com/usememos/memos/store"
)

func (s *APIV1Service) SetMemoAttachments(ctx context.Context, request *v1pb.SetMemoAttachmentsRequest) (*emptypb.Empty, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	memoUID, err := ExtractMemoUIDFromName(request.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid memo name: %v", err)
	}
	memo, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &memoUID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get memo")
	}
	if memo == nil {
		return nil, status.Errorf(codes.NotFound, "memo not found")
	}
	if memo.CreatorID != user.ID && !isSuperUser(user) {
		return nil, status.Errorf(codes.PermissionDenied, "permission denied")
	}
	add, remove, err := s.planMemoAttachments(ctx, user, memo.ID, request.Attachments)
	if err != nil {
		return nil, err
	}
	if err := s.Store.ReplaceMemoAttachments(ctx, memo.ID, add, remove); err != nil {
		return nil, status.Errorf(codes.Aborted, "could not update attachments: %v", err)
	}
	return &emptypb.Empty{}, nil
}

// Validate the entire set, including removals, before changing an existing memo.
func (s *APIV1Service) planMemoAttachments(ctx context.Context, user *store.User, memoID int32, requested []*v1pb.Attachment) (add, remove []*store.Attachment, err error) {
	wanted := make(map[string]bool, len(requested))
	for _, entry := range requested {
		uid, err := ExtractAttachmentUIDFromName(entry.GetName())
		if err != nil || wanted[uid] {
			return nil, nil, status.Errorf(codes.InvalidArgument, "invalid or repeated attachment name")
		}
		wanted[uid] = true
		a, err := s.Store.GetAttachment(ctx, &store.FindAttachment{UID: &uid})
		if err != nil {
			return nil, nil, status.Errorf(codes.Internal, "failed to load attachment")
		}
		if a == nil {
			return nil, nil, status.Errorf(codes.NotFound, "attachment not found")
		}
		if a.CreatorID != user.ID && !isSuperUser(user) {
			return nil, nil, status.Errorf(codes.PermissionDenied, "cannot attach another user's file")
		}
		if a.MemoID != nil {
			if *a.MemoID != memoID {
				return nil, nil, status.Errorf(codes.FailedPrecondition, "attachment already bound to another memo")
			}
		} else {
			add = append(add, a)
		}
	}
	if memoID != 0 {
		current, err := s.Store.ListAttachments(ctx, &store.FindAttachment{MemoID: &memoID})
		if err != nil {
			return nil, nil, status.Errorf(codes.Internal, "failed to list attachments")
		}
		for _, a := range current {
			if wanted[a.UID] {
				continue
			}
			if a.CreatorID != user.ID && !isSuperUser(user) {
				return nil, nil, status.Errorf(codes.PermissionDenied, "cannot remove another user's file")
			}
			remove = append(remove, a)
		}
	}
	return add, remove, nil
}

func (s *APIV1Service) ListMemoAttachments(ctx context.Context, request *v1pb.ListMemoAttachmentsRequest) (*v1pb.ListMemoAttachmentsResponse, error) {
	memoUID, err := ExtractMemoUIDFromName(request.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid memo name: %v", err)
	}
	memo, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &memoUID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get memo: %v", err)
	}
	if memo == nil {
		return nil, status.Errorf(codes.NotFound, "memo not found")
	}

	// Check memo visibility.
	if memo.Visibility != store.Public {
		user, err := s.fetchCurrentUser(ctx)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to get user: %v", err)
		}
		if user == nil {
			return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
		}
		if memo.Visibility == store.Private && memo.CreatorID != user.ID && !isSuperUser(user) {
			return nil, status.Errorf(codes.PermissionDenied, "permission denied")
		}
	}

	attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{
		MemoID: &memo.ID,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list attachments: %v", err)
	}

	response := &v1pb.ListMemoAttachmentsResponse{
		Attachments: []*v1pb.Attachment{},
	}
	for _, attachment := range attachments {
		response.Attachments = append(response.Attachments, convertAttachmentFromStore(attachment))
	}
	return response, nil
}
