package v1

import (
	"context"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func (s *APIV1Service) diaryUser(ctx context.Context) (*store.User, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to resolve account")
	}
	if user == nil || user.RowStatus != store.Normal {
		return nil, status.Errorf(codes.Unauthenticated, "active account required")
	}
	return user, nil
}

// ListDiaryEntries returns compact previews for visible top-level entries.
func (s *APIV1Service) ListDiaryEntries(ctx context.Context, req *v1pb.ListDiaryEntriesRequest) (*v1pb.ListDiaryEntriesResponse, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := int(req.PageSize)
	if limit == 0 {
		limit = 300
	}
	if limit < 1 || limit > 500 {
		return nil, status.Errorf(codes.InvalidArgument, "page size must be between 1 and 500")
	}
	q := store.DiaryQuery{Viewer: user.ID, Workspace: req.Workspace, Status: store.Normal, ByUpdate: req.ByUpdate, Limit: limit + 1}
	if req.Archived {
		q.Status = store.Archived
	}
	if req.StartTime != nil {
		if !req.StartTime.IsValid() || req.StartTime.Nanos != 0 {
			return nil, status.Errorf(codes.InvalidArgument, "invalid start time")
		}
		q.Start = &req.StartTime.Seconds
	}
	if req.EndTime != nil {
		if !req.EndTime.IsValid() || req.EndTime.Nanos != 0 {
			return nil, status.Errorf(codes.InvalidArgument, "invalid end time")
		}
		q.End = &req.EndTime.Seconds
	}
	if q.Start != nil && q.End != nil && *q.Start >= *q.End {
		return nil, status.Errorf(codes.InvalidArgument, "invalid interval")
	}
	if req.PageToken != "" {
		stamp, id, ok := strings.Cut(req.PageToken, ".")
		seconds, e1 := strconv.ParseInt(stamp, 10, 64)
		number, e2 := strconv.ParseInt(id, 10, 32)
		if !ok || e1 != nil || e2 != nil || number <= 0 {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token")
		}
		q.BeforeTime, q.BeforeID = seconds, int32(number)
	}
	entries, err := s.Store.ListDiaryEntries(ctx, q)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to load diary")
	}
	res := &v1pb.ListDiaryEntriesResponse{}
	if len(entries) > limit {
		entries = entries[:limit]
		last := entries[limit-1]
		stamp := last.Created
		if q.ByUpdate {
			stamp = last.Updated
		}
		res.NextPageToken = strconv.FormatInt(stamp, 10) + "." + strconv.FormatInt(int64(last.ID), 10)
	}
	for _, m := range entries {
		item := &v1pb.DiaryEntry{Name: MemoNamePrefix + m.UID, CreateTime: timestamppb.New(time.Unix(m.Created, 0)), UpdateTime: timestamppb.New(time.Unix(m.Updated, 0)),
			Creator: UserNamePrefix + strconv.Itoa(int(m.CreatorID)), CreatorDisplayName: m.CreatorDisplayName,
			Excerpt: m.Excerpt, Tags: m.Tags, Place: m.Place, Hidden: m.Hidden}
		for _, f := range m.Media {
			item.Media = append(item.Media, &v1pb.DiaryMedia{Name: AttachmentNamePrefix + f.UID, Filename: f.Filename, Type: f.Type})
		}
		res.Entries = append(res.Entries, item)
	}
	return res, nil
}

// GetDiarySettings returns the shared birthday only to active workspace members.
func (s *APIV1Service) GetDiarySettings(ctx context.Context, _ *v1pb.GetDiarySettingsRequest) (*v1pb.DiarySettings, error) {
	if _, err := s.diaryUser(ctx); err != nil {
		return nil, err
	}
	setting, err := s.Store.GetInstanceSetting(ctx, &store.FindInstanceSetting{Name: storepb.InstanceSettingKey_DIARY.String()})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "cannot read diary settings")
	}
	return &v1pb.DiarySettings{Birthday: setting.GetDiarySetting().GetBirthday()}, nil
}

// UpdateDiarySettings saves an explicit administrator choice without copying personal dates.
func (s *APIV1Service) UpdateDiarySettings(ctx context.Context, req *v1pb.UpdateDiarySettingsRequest) (*v1pb.DiarySettings, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	if !isSuperUser(user) {
		return nil, status.Errorf(codes.PermissionDenied, "administrator required")
	}
	if req.Birthday == nil {
		return nil, status.Errorf(codes.InvalidArgument, "missing birthday")
	}
	date := req.GetBirthday()
	if date != "" {
		// Compare calendar days, allowing for a client in UTC+14.
		parsed, err := time.Parse(time.DateOnly, date)
		if err != nil || parsed.Year() < 1000 || date > time.Now().UTC().Add(14*time.Hour).Format(time.DateOnly) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid birthday")
		}
	}
	_, err = s.Store.UpsertInstanceSetting(ctx, &storepb.InstanceSetting{
		Key:   storepb.InstanceSettingKey_DIARY,
		Value: &storepb.InstanceSetting_DiarySetting{DiarySetting: &storepb.InstanceDiarySetting{Birthday: date}},
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "cannot save diary settings")
	}
	return &v1pb.DiarySettings{Birthday: date}, nil
}

// GetStorageUsage exposes disk capacity only to an administrator.
func (s *APIV1Service) GetStorageUsage(ctx context.Context, req *v1pb.GetStorageUsageRequest) (*v1pb.GetStorageUsageResponse, error) {
	user, err := s.diaryUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Workspace && req.Instance {
		return nil, status.Errorf(codes.InvalidArgument, "choose a single storage scope")
	}
	viewer := &user.ID
	if req.Workspace && isSuperUser(user) {
		viewer = nil
	}
	res := &v1pb.GetStorageUsageResponse{}
	if req.Instance {
		if user.Role != store.RoleAdmin {
			return nil, status.Errorf(codes.PermissionDenied, "administrator required")
		}
		viewer = nil
		if avail, capacity, ok := dataVolumeSpace(s.Profile.Data); ok {
			res.AvailableBytes = &avail
			res.CapacityBytes = &capacity
		}
	}
	stats, err := s.Store.GetAttachmentUsage(ctx, viewer, req.Workspace)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "unable to read attachment usage")
	}
	for _, stat := range stats {
		res.Categories = append(res.Categories, &v1pb.GetStorageUsageResponse_Category{Kind: stat.Kind, Count: stat.Count, Bytes: stat.Bytes})
		res.UnlinkedBytes += stat.UnlinkedBytes
		res.UnlinkedCount += stat.UnlinkedCount
	}
	return res, nil
}
