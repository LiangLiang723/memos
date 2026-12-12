package v1

import (
	"bytes"
	"context"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/core/memoexport"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/runner/memopayload"
	"github.com/usememos/memos/store"
)

func (s *APIV1Service) planRestore(ctx context.Context, archive *memoexport.File, account int32) (*store.DiaryRestore, *v1pb.ImportMemoArchiveResponse, error) {
	user := archive.Manifest.Scope.User.Username
	result := &v1pb.ImportMemoArchiveResponse{Account: user, Warnings: int32(len(archive.Warnings))}
	all := make(map[string]bool, len(archive.Memos))
	uids := make([]string, 0, len(archive.Memos))
	for _, record := range archive.Memos {
		if all[record.UID] || record.Creator != user || record.ContentPath != memoexport.ContentPath(record.UID) {
			return nil, nil, status.Errorf(codes.InvalidArgument, "invalid archive ownership or UID")
		}
		all[record.UID] = true
		uids = append(uids, record.UID)
	}
	existing, err := s.Store.CheckRestoreUIDs(ctx, account, uids, nil)
	if err != nil {
		return nil, nil, status.Errorf(codes.FailedPrecondition, "memo identifier conflict")
	}
	plan := &store.DiaryRestore{Account: account, Username: user, Existing: existing}
	settings, err := s.Store.GetInstanceMemoRelatedSetting(ctx)
	if err != nil {
		return nil, nil, status.Errorf(codes.Internal, "cannot read settings")
	}
	config, err := s.Store.GetInstanceStorageSetting(ctx)
	if err != nil {
		return nil, nil, status.Errorf(codes.Internal, "cannot read storage settings")
	}
	fileLimit := config.UploadSizeLimitMb * MebiByte
	if fileLimit <= 0 {
		fileLimit = MaxUploadBufferSizeBytes
	}
	seen := make(map[string]bool)
	seenFiles := make(map[string]bool)
	var fileIDs []string
	binaryCount := 0
	for _, item := range archive.Memos {
		if err := ctx.Err(); err != nil {
			return nil, nil, status.FromContextError(err).Err()
		}
		// The reader orders parents before their comments. Reject cycles.
		if all[item.Parent] && !seen[item.Parent] {
			return nil, nil, status.Errorf(codes.InvalidArgument, "cyclic comment tree")
		}
		seen[item.UID] = true
		skip := existing[item.UID] != 0
		for _, a := range item.Attachments {
			if seenFiles[a.UID] || (a.Path != "" && !strings.HasPrefix(a.Path, memoexport.AttachmentsDir+a.UID+"/")) {
				return nil, nil, status.Errorf(codes.InvalidArgument, "invalid attachment identity")
			}
			seenFiles[a.UID] = true
			if a.Path != "" {
				binaryCount++
			}
			if !skip {
				fileIDs = append(fileIDs, a.UID)
			}
		}
		data, err := archive.Content(item)
		if err != nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, nil, status.Errorf(codes.InvalidArgument, "invalid memo content")
		}
		if skip {
			result.Skipped++
			continue
		}
		if int64(len(data)) > int64(settings.ContentLengthLimit) {
			return nil, nil, status.Errorf(codes.InvalidArgument, "content exceeds instance limit")
		}
		created, _ := memoexport.ParseTime(item.CreateTime)
		updated, _ := memoexport.ParseTime(item.UpdateTime)
		m := &store.Memo{UID: item.UID, CreatorID: account, Content: string(data), CreatedTs: created, UpdatedTs: updated, RowStatus: store.RowStatus(item.State),
			Visibility: store.Visibility(item.Visibility), Pinned: item.Pinned, Payload: &storepb.MemoPayload{}}
		restore := &store.RestoredMemo{Memo: m}
		if item.Location != nil {
			m.Payload.Location = &storepb.MemoPayload_Location{Latitude: item.Location.Latitude, Longitude: item.Location.Longitude, Placeholder: item.Location.Placeholder}
		}
		if err := memopayload.RebuildMemoPayload(m, s.MarkdownService); err != nil {
			return nil, nil, status.Errorf(codes.InvalidArgument, "invalid memo Markdown")
		}
		if m.Visibility == "SPACE" || settings.DisallowPublicVisibility && m.Visibility == store.Public {
			m.Visibility = store.Private
			result.Warnings++
		}
		if item.Parent != "" {
			if all[item.Parent] {
				restore.Parent = item.Parent
				result.Comments++
			} else {
				// Per-user exports may refer to another account's original.
				// Preserve the text privately, never fabricate a cross-user link.
				result.MissingParents++
				m.RowStatus, m.Visibility = store.Archived, store.Private
			}
		}
		if m.Visibility != store.Private {
			result.NonPrivate++
		}
		for _, rel := range item.Relations {
			if all[rel.Memo] && rel.Memo != item.UID && !slices.Contains(restore.References, rel.Memo) {
				restore.References = append(restore.References, rel.Memo)
			} else {
				result.Warnings++
			}
		}
		for _, f := range item.Attachments {
			attachment, err := restoreAttachment(account, f, fileLimit)
			if err != nil {
				return nil, nil, err
			}
			restore.Files = append(restore.Files, attachment)
			if f.Path != "" {
				result.Attachments++
				result.AttachmentBytes += f.Size
			}
		}
		known := make(map[string]bool)
		for _, r := range item.Reactions {
			stamp := m.CreatedTs
			if r.CreateTime != "" {
				ts, err := memoexport.ParseTime(r.CreateTime)
				if err != nil {
					return nil, nil, status.Errorf(codes.InvalidArgument, "invalid reaction time")
				}
				stamp = ts
			}
			if known[r.ReactionType] || r.Creator != user || len(r.ReactionType) > 256 {
				result.Warnings++
				continue
			}
			known[r.ReactionType] = true
			restore.Reactions = append(restore.Reactions, &store.Reaction{CreatorID: account, ReactionType: r.ReactionType, CreatedTs: stamp})
		}
		plan.New = append(plan.New, restore)
		result.Memos++
	}
	counts := archive.Manifest.Counts
	if counts != nil && (counts.Memos != len(archive.Memos) || counts.Attachments != binaryCount) {
		return nil, nil, status.Errorf(codes.InvalidArgument, "manifest count mismatch")
	}
	if _, err := s.Store.CheckRestoreUIDs(ctx, account, nil, fileIDs); err != nil {
		return nil, nil, status.Errorf(codes.FailedPrecondition, "attachment identifier conflict")
	}
	return plan, result, nil
}

func restoreAttachment(owner int32, record memoexport.Attachment, limit int64) (*store.Attachment, error) {
	if !validateFilename(record.Filename) || strings.ContainsAny(record.Filename, "\x00\r\n") ||
		record.Size > limit || !isValidMimeType(record.Type) {
		return nil, status.Errorf(codes.InvalidArgument, "attachment metadata or size is invalid")
	}
	stamp, _ := memoexport.ParseTime(record.CreateTime)
	file := &store.Attachment{UID: record.UID, CreatorID: owner, CreatedTs: stamp, UpdatedTs: stamp, Filename: record.Filename,
		Type: strings.ToLower(record.Type), Size: record.Size, StorageType: storepb.AttachmentStorageType_LOCAL}
	if record.ExternalLink != "" {
		link, err := url.Parse(record.ExternalLink)
		if err != nil || link.Hostname() == "" || link.User != nil || (link.Scheme != "http" && link.Scheme != "https") {
			return nil, status.Errorf(codes.InvalidArgument, "invalid external attachment")
		}
		file.StorageType = storepb.AttachmentStorageType_EXTERNAL
		file.Reference = record.ExternalLink
	}
	return file, nil
}
