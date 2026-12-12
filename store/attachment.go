package store

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pkg/errors"

	"github.com/usememos/memos/internal/base"
	"github.com/usememos/memos/plugin/storage/s3"
	storepb "github.com/usememos/memos/proto/gen/store"
)

type Attachment struct {
	// ID is the system generated unique identifier for the attachment.
	ID int32
	// UID is the user defined unique identifier for the attachment.
	UID string

	// Standard fields
	CreatorID int32
	CreatedTs int64
	UpdatedTs int64

	// Domain specific fields
	Filename    string
	Blob        []byte
	Type        string
	Size        int64
	StorageType storepb.AttachmentStorageType
	Reference   string
	Payload     *storepb.AttachmentPayload

	// The related memo ID.
	MemoID *int32

	// Composed field
	MemoUID *string
	// Loaded by the file service alongside the original attachment row.
	MemoCreatorID  int32
	MemoVisibility Visibility
	MemoStatus     RowStatus
}

// ThumbnailCacheFolder is reserved for derived attachment previews.
const ThumbnailCacheFolder = ".thumbnail_cache"

// ThumbnailPath returns the cache location shared by the file server and attachment cleanup.
func (a *Attachment) ThumbnailPath(dir string) string {
	return filepath.Join(dir, ThumbnailCacheFolder, strconv.FormatInt(int64(a.ID), 10)+filepath.Ext(a.Filename))
}

type FindAttachment struct {
	IncludeMemoAccess bool
	GetBlob           bool
	ID                *int32
	UID               *string
	CreatorID         *int32
	// ViewerID filters by memo visibility or ownership before pagination.
	ViewerID       *int32
	Filename       *string
	Reference      *string
	FilenameSearch *string
	TypePrefix     *string
	MemoID         *int32
	MemoIDList     []int32
	HasRelatedMemo bool
	StorageType    *storepb.AttachmentStorageType
	Filters        []string
	Limit          *int
	Offset         *int
}

type UpdateAttachment struct {
	ID          int32
	UID         *string
	UpdatedTs   *int64
	Filename    *string
	Blob        *[]byte
	MemoID      *int32
	StorageType *storepb.AttachmentStorageType
	Reference   *string
	Payload     *storepb.AttachmentPayload
}

type DeleteAttachment struct {
	ID     int32
	MemoID *int32
}

func (s *Store) CreateAttachment(ctx context.Context, create *Attachment) (*Attachment, error) {
	if !base.UIDMatcher.MatchString(create.UID) {
		return nil, errors.New("invalid uid")
	}
	return s.driver.CreateAttachment(ctx, create)
}

func (s *Store) ListAttachments(ctx context.Context, find *FindAttachment) ([]*Attachment, error) {
	// Set default limits to prevent loading too many attachments at once
	shouldApplyDefaultLimit := find.Limit == nil && len(find.MemoIDList) == 0 && find.MemoID == nil
	if shouldApplyDefaultLimit && find.GetBlob {
		// When fetching blobs, we should be especially careful with limits
		defaultLimit := 10
		find.Limit = &defaultLimit
	} else if shouldApplyDefaultLimit {
		// Even without blobs, let's default to a reasonable limit
		defaultLimit := 100
		find.Limit = &defaultLimit
	}

	return s.driver.ListAttachments(ctx, find)
}

func (s *Store) GetAttachment(ctx context.Context, find *FindAttachment) (*Attachment, error) {
	attachments, err := s.ListAttachments(ctx, find)
	if err != nil {
		return nil, err
	}

	if len(attachments) == 0 {
		return nil, nil
	}

	return attachments[0], nil
}

func (s *Store) UpdateAttachment(ctx context.Context, update *UpdateAttachment) error {
	if update.UID != nil && !base.UIDMatcher.MatchString(*update.UID) {
		return errors.New("invalid uid")
	}
	if update.Filename == nil {
		return s.driver.UpdateAttachment(ctx, update)
	}
	old, err := s.GetAttachment(ctx, &FindAttachment{ID: &update.ID})
	if err != nil {
		return err
	}
	if err := s.driver.UpdateAttachment(ctx, update); err != nil {
		return err
	}
	if old != nil && filepath.Ext(old.Filename) != filepath.Ext(*update.Filename) {
		s.cleanupThumbnail(ctx, old)
	}
	return nil
}

func (s *Store) DeleteAttachment(ctx context.Context, delete *DeleteAttachment) error {
	attachment, err := s.GetAttachment(ctx, &FindAttachment{ID: &delete.ID})
	if err != nil {
		return errors.Wrap(err, "failed to get attachment")
	}
	if attachment == nil {
		return errors.New("attachment not found")
	}

	if delete.MemoID != nil && (attachment.MemoID == nil || *attachment.MemoID != *delete.MemoID) {
		return errors.New("attachment no longer belongs to memo")
	}
	if err := s.driver.DeleteAttachment(ctx, delete); err != nil {
		return err
	}
	return s.cleanupAttachmentFile(ctx, attachment)
}

// RemoveUnreferencedLocalFile preserves legacy files referenced by multiple attachments.
func (s *Store) RemoveUnreferencedLocalFile(ctx context.Context, reference string) error {
	if reference == "" {
		return errors.New("empty local file reference")
	}
	path := filepath.FromSlash(reference)
	if !filepath.IsAbs(path) {
		if !filepath.IsLocal(path) {
			return errors.New("invalid local file reference")
		}
		path = filepath.Join(s.profile.Data, path)
	}
	local := storepb.AttachmentStorageType_LOCAL
	refs := []string{reference, filepath.ToSlash(path)}
	if rel, err := filepath.Rel(s.profile.Data, path); err == nil && filepath.IsLocal(rel) {
		refs = append(refs, filepath.ToSlash(rel))
	}
	seen := make(map[string]bool)
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		linked, err := s.GetAttachment(ctx, &FindAttachment{StorageType: &local, Reference: &ref})
		if err != nil {
			return errors.Wrap(err, "check shared attachment")
		}
		if linked != nil {
			return nil
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return errors.Wrap(err, "delete local attachment")
	}
	return nil
}

func (s *Store) cleanupThumbnail(ctx context.Context, attachment *Attachment) {
	thumbnail := attachment.ThumbnailPath(s.profile.Data)
	if info, err := os.Lstat(thumbnail); err == nil && info.Mode().IsRegular() {
		if err := s.RemoveUnreferencedLocalFile(ctx, attachment.ThumbnailPath("")); err != nil {
			slog.Warn("Failed to remove cached thumbnail", "id", attachment.ID, "error", err)
		}
	}
}

func (s *Store) cleanupAttachmentFile(ctx context.Context, attachment *Attachment) error {
	s.cleanupThumbnail(ctx, attachment)
	if attachment.StorageType == storepb.AttachmentStorageType_LOCAL {
		return s.RemoveUnreferencedLocalFile(ctx, attachment.Reference)
	} else if attachment.StorageType == storepb.AttachmentStorageType_S3 {
		if err := func() error {
			s3ObjectPayload := attachment.Payload.GetS3Object()
			if s3ObjectPayload == nil {
				return errors.Errorf("No s3 object found")
			}
			s3Config := s3ObjectPayload.S3Config
			if s3Config == nil {
				instanceStorageSetting, err := s.GetInstanceStorageSetting(ctx)
				if err != nil {
					return errors.Wrap(err, "failed to get instance storage setting")
				}
				if instanceStorageSetting.S3Config == nil {
					return errors.Errorf("S3 config is not found")
				}
				s3Config = instanceStorageSetting.S3Config
			}

			s3Client, err := s3.NewClient(ctx, s3Config)
			if err != nil {
				return errors.Wrap(err, "Failed to create s3 client")
			}
			if err := s3Client.DeleteObject(ctx, s3ObjectPayload.Key); err != nil {
				return errors.Wrap(err, "Failed to delete s3 object")
			}
			return nil
		}(); err != nil {
			slog.Warn("Failed to delete s3 object", slog.Any("err", err))
		}
	}

	return nil
}

// ReplaceMemoAttachments commits all bindings and removals before deleting any bytes.
// Conditional writes also protect against another request binding a file after validation.
func (s *Store) ReplaceMemoAttachments(ctx context.Context, memoID int32, add, remove []*Attachment) error {
	if len(add)+len(remove) == 0 {
		return nil
	}
	tx, err := s.driver.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin attachment changes")
	}
	defer tx.Rollback()
	attach := "UPDATE attachment SET memo_id = ? WHERE id = ? AND creator_id = ? AND memo_id IS NULL"
	detach := "DELETE FROM attachment WHERE memo_id = ? AND id = ? AND creator_id = ?"
	if s.profile.Driver == "postgres" {
		attach = "UPDATE attachment SET memo_id = $1 WHERE id = $2 AND creator_id = $3 AND memo_id IS NULL"
		detach = "DELETE FROM attachment WHERE memo_id = $1 AND id = $2 AND creator_id = $3"
	}
	apply := func(stmt string, items []*Attachment) error {
		for _, a := range items {
			result, err := tx.ExecContext(ctx, stmt, memoID, a.ID, a.CreatorID)
			if err != nil {
				return errors.Wrap(err, "write attachment binding")
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return errors.New("attachment binding changed concurrently")
			}
		}
		return nil
	}
	if err := apply(attach, add); err != nil {
		return err
	}
	if err := apply(detach, remove); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit attachment changes")
	}
	for _, a := range remove {
		if err := s.cleanupAttachmentFile(ctx, a); err != nil {
			slog.Warn("Failed to clean up removed attachment", "id", a.ID, "error", err)
		}
	}
	return nil
}
