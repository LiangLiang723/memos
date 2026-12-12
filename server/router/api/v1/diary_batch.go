package v1

import (
	"context"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/internal/base"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	"github.com/usememos/memos/server/runner/memopayload"
	"github.com/usememos/memos/store"
)

func (s *APIV1Service) validDiaryTag(tag string) bool {
	if tag == "" || len(tag) > 400 {
		return false
	}
	tags, err := s.MarkdownService.ExtractTags([]byte("#" + tag))
	return err == nil && len(tags) == 1 && tags[0] == tag
}

// BatchUpdateDiaryEntries commits a selection only after every memo passes
// ownership, state, Markdown and content-size checks.
func (s *APIV1Service) BatchUpdateDiaryEntries(ctx context.Context, req *v1pb.BatchUpdateDiaryEntriesRequest) (*v1pb.BatchUpdateDiaryEntriesResponse, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	if len(req.Names) < 1 || len(req.Names) > 100 {
		return nil, status.Errorf(codes.InvalidArgument, "select between 1 and 100 entries")
	}
	ids := make([]string, 0, len(req.Names))
	for _, name := range req.Names {
		uid, err := ExtractMemoUIDFromName(name)
		if err != nil || !base.UIDMatcher.MatchString(uid) || slices.Contains(ids, uid) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid selection")
		}
		ids = append(ids, uid)
	}
	source := store.Normal
	switch req.Action {
	case v1pb.BatchUpdateDiaryEntriesRequest_RESTORE:
		source = store.Archived
	case v1pb.BatchUpdateDiaryEntriesRequest_ARCHIVE:
	case v1pb.BatchUpdateDiaryEntriesRequest_ADD_TAG, v1pb.BatchUpdateDiaryEntriesRequest_REMOVE_TAG, v1pb.BatchUpdateDiaryEntriesRequest_RENAME_TAG:
		if !s.validDiaryTag(req.Tag) || (req.Action == v1pb.BatchUpdateDiaryEntriesRequest_RENAME_TAG && (!s.validDiaryTag(req.NewTag) || req.Tag == req.NewTag)) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid tag")
		}
	default:
		return nil, status.Errorf(codes.InvalidArgument, "invalid batch action")
	}
	limit, err := s.getContentLengthLimit(ctx)
	if err != nil {
		return nil, err
	}
	changed, err := s.Store.UpdateDiaryBatch(ctx, user.ID, source, ids, func(m *store.Memo) error {
		var content string
		var parseErr error
		switch req.Action {
		case v1pb.BatchUpdateDiaryEntriesRequest_ARCHIVE:
			m.RowStatus = store.Archived
			return nil
		case v1pb.BatchUpdateDiaryEntriesRequest_RESTORE:
			m.RowStatus = store.Normal
			return nil
		case v1pb.BatchUpdateDiaryEntriesRequest_ADD_TAG:
			tags, e := s.MarkdownService.ExtractTags([]byte(m.Content))
			if e != nil {
				return e
			}
			if slices.Contains(tags, req.Tag) {
				return nil
			}
			content = m.Content + "\n\n#" + req.Tag
		case v1pb.BatchUpdateDiaryEntriesRequest_RENAME_TAG:
			content, parseErr = s.MarkdownService.RenameTag([]byte(m.Content), req.Tag, req.NewTag)
		case v1pb.BatchUpdateDiaryEntriesRequest_REMOVE_TAG:
			content, parseErr = s.MarkdownService.RenameTag([]byte(m.Content), req.Tag, "")
		default:
			return status.Errorf(codes.InvalidArgument, "invalid action")
		}
		if parseErr != nil {
			return parseErr
		}
		if m.Content == content {
			return nil
		}
		if strings.TrimSpace(content) == "" || len(content) > limit {
			return status.Errorf(codes.FailedPrecondition, "invalid resulting content")
		}
		m.Content = content
		if err := memopayload.RebuildMemoPayload(m, s.MarkdownService); err != nil {
			return err
		}
		if slices.Contains(m.Payload.Tags, req.Tag) != (req.Action == v1pb.BatchUpdateDiaryEntriesRequest_ADD_TAG) ||
			req.Action == v1pb.BatchUpdateDiaryEntriesRequest_RENAME_TAG && !slices.Contains(m.Payload.Tags, req.NewTag) {
			return status.Errorf(codes.FailedPrecondition, "tag change could not be represented")
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, store.ErrDiarySelection) {
			return nil, status.Errorf(codes.FailedPrecondition, "selection changed")
		}
		if status.Code(err) == codes.FailedPrecondition {
			return nil, err
		}
		return nil, status.Errorf(codes.Internal, "unable to apply batch")
	}
	if changed > 0 {
		s.broadcastDiaryRefresh()
	}
	return &v1pb.BatchUpdateDiaryEntriesResponse{Changed: int32(changed)}, nil
}

// Invalidate lists once, without broadcasting private identifiers.
func (s *APIV1Service) broadcastDiaryRefresh() {
	if s.SSEHub != nil {
		s.SSEHub.Broadcast(&SSEEvent{Type: SSEEventDiaryChanged})
	}
}
