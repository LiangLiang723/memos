package fileserver

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memoexport"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// archiveQueryChunk bounds the number of IDs placed in one IN clause.
const archiveQueryChunk = 500

// memoExportData gathers everything one user's archive needs before any
// entry is written, so the manifest can carry accurate counts.
type memoExportData struct {
	memos            []*store.Memo
	attachmentsByID  map[int32][]*store.Attachment
	relatedIDsByID   map[int32][]int32
	reactionsByID    map[int32][]*store.Reaction
	memoUIDs         map[int32]string
	attachmentsCount int
}

// writeMemoExport writes a Memos export file holding every memo the user
// created, including comments and archived memos, and the attachments linked
// to them. Nothing another user created is included. exportTime is recorded
// in the manifest; callers name the download after the same instant. Every
// memo row the archive needs is loaded before the first byte is written, so a
// failure loading them surfaces before the response is committed. Attachment
// content is read while writing; a failure there truncates the archive.
func (s *FileServerService) writeMemoExport(ctx context.Context, user *store.User, w io.Writer, exportTime time.Time) error {
	if user == nil {
		return errors.New("user is required")
	}
	export, err := s.loadMemoExportData(ctx, user)
	if err != nil {
		return err
	}

	exportTime = exportTime.UTC().Truncate(time.Second)
	writer := memoexport.NewWriter(w, exportTime)
	if err := writer.WriteManifest(&memoexport.Manifest{
		Generator:  memoexport.Generator{Name: "memos", Version: s.Profile.Version},
		ExportTime: memoexport.FormatTime(exportTime.Unix()),
		Scope: memoexport.Scope{
			Kind: memoexport.ScopeKindUser,
			User: &memoexport.ScopeUser{Username: user.Username, DisplayName: user.Nickname},
		},
		Counts: &memoexport.Counts{Memos: len(export.memos), Attachments: export.attachmentsCount},
	}); err != nil {
		return err
	}

	for _, memo := range export.memos {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := s.buildMemoExportRecord(ctx, writer, user, export, memo)
		if err != nil {
			return err
		}
		if err := writer.WriteMemo(record, []byte(memo.Content)); err != nil {
			return err
		}
	}
	return writer.Close()
}

func (s *FileServerService) loadMemoExportData(ctx context.Context, user *store.User) (*memoExportData, error) {
	memos, err := s.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list memos")
	}
	export := &memoExportData{
		memos:           memos,
		attachmentsByID: make(map[int32][]*store.Attachment),
		relatedIDsByID:  make(map[int32][]int32),
		reactionsByID:   make(map[int32][]*store.Reaction),
		memoUIDs:        make(map[int32]string),
	}
	memoIDs := make([]int32, 0, len(memos))
	contentIDs := make(map[string]int32, len(memos))
	for _, m := range memos {
		memoIDs = append(memoIDs, m.ID)
		export.memoUIDs[m.ID] = m.UID
		contentIDs["memos/"+m.UID] = m.ID
	}
	relationType := store.MemoRelationReference
	for chunk := range slices.Chunk(memoIDs, archiveQueryChunk) {
		attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{MemoIDList: chunk})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list attachments")
		}
		for _, attachment := range attachments {
			if attachment.MemoID == nil || attachment.CreatorID != user.ID {
				continue
			}
			export.attachmentsByID[*attachment.MemoID] = append(export.attachmentsByID[*attachment.MemoID], attachment)
			if attachment.StorageType != storepb.AttachmentStorageType_EXTERNAL {
				export.attachmentsCount++
			}
		}

		relations, err := s.Store.ListMemoRelations(ctx, &store.FindMemoRelation{MemoIDList: chunk, Type: &relationType})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list memo relations")
		}
		inChunk := make(map[int32]bool, len(chunk))
		names := make([]string, 0, len(chunk))
		for _, id := range chunk {
			inChunk[id] = true
			names = append(names, "memos/"+export.memoUIDs[id])
		}
		for _, r := range relations {
			if inChunk[r.MemoID] && export.memoUIDs[r.RelatedMemoID] != "" {
				export.relatedIDsByID[r.MemoID] = append(export.relatedIDsByID[r.MemoID], r.RelatedMemoID)
			}
		}
		reactions, err := s.Store.ListReactions(ctx, &store.FindReaction{ContentIDList: names, CreatorID: &user.ID})
		if err != nil {
			return nil, errors.Wrap(err, "failed to list reactions")
		}
		for _, r := range reactions {
			if id, ok := contentIDs[r.ContentID]; ok && r.CreatorID == user.ID {
				export.reactionsByID[id] = append(export.reactionsByID[id], r)
			}
		}
	}
	return export, nil
}

func (s *FileServerService) buildMemoExportRecord(ctx context.Context, writer *memoexport.Writer, user *store.User, export *memoExportData, memo *store.Memo) (*memoexport.Memo, error) {
	record := &memoexport.Memo{
		UID:        memo.UID,
		Creator:    user.Username,
		CreateTime: memoexport.FormatTime(memo.CreatedTs),
		UpdateTime: memoexport.FormatTime(memo.UpdatedTs),
		State:      string(memo.RowStatus),
		Visibility: memo.Visibility.String(),
		Pinned:     memo.Pinned,
		Tags:       memo.Payload.GetTags(),
	}
	if location := memo.Payload.GetLocation(); location != nil {
		record.Location = &memoexport.Location{
			Placeholder: location.Placeholder,
			Latitude:    location.Latitude,
			Longitude:   location.Longitude,
		}
	}
	if memo.ParentUID != nil && *memo.ParentUID != "" {
		record.Parent = *memo.ParentUID
	}
	for _, relatedID := range export.relatedIDsByID[memo.ID] {
		uid, ok := export.memoUIDs[relatedID]
		if !ok {
			continue
		}
		record.Relations = append(record.Relations, memoexport.Relation{Type: memoexport.RelationReference, Memo: uid})
	}
	for _, reaction := range export.reactionsByID[memo.ID] {
		record.Reactions = append(record.Reactions, memoexport.Reaction{
			ReactionType: reaction.ReactionType,
			Creator:      user.Username,
			CreateTime:   memoexport.FormatTime(reaction.CreatedTs),
		})
	}
	for _, attachment := range export.attachmentsByID[memo.ID] {
		entry := memoexport.Attachment{
			UID:        attachment.UID,
			Filename:   attachment.Filename,
			Type:       memoexport.AttachmentMediaType(attachment.Type),
			Size:       attachment.Size,
			CreateTime: memoexport.FormatTime(attachment.CreatedTs),
		}
		if attachment.StorageType == storepb.AttachmentStorageType_EXTERNAL {
			entry.ExternalLink = attachment.Reference
		} else {
			content, err := s.openAttachmentContent(ctx, attachment)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to read attachment %s", attachment.UID)
			}
			entry.Path = memoexport.AttachmentPath(attachment.UID, attachment.Filename)
			digest, size, err := writer.WriteAttachment(entry.Path, &exportReader{ctx, content})
			_ = content.Close()
			if err != nil {
				return nil, err
			}
			if size != attachment.Size {
				return nil, errors.Errorf("attachment size mismatch: %s", attachment.UID)
			}
			entry.SHA256 = digest
			entry.Size = size
		}
		record.Attachments = append(record.Attachments, entry)
	}
	return record, nil
}

type exportReader struct {
	ctx context.Context
	io.Reader
}

func (r *exportReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func (s *FileServerService) openAttachmentContent(ctx context.Context, a *store.Attachment) (io.ReadCloser, error) {
	if a.StorageType == storepb.AttachmentStorageType_ATTACHMENT_STORAGE_TYPE_UNSPECIFIED {
		loaded, err := s.Store.GetAttachment(ctx, &store.FindAttachment{ID: &a.ID, CreatorID: &a.CreatorID, MemoID: a.MemoID, GetBlob: true})
		if err != nil {
			return nil, err
		}
		if loaded == nil || loaded.UID != a.UID {
			return nil, errors.New("attachment changed during export")
		}
		a = loaded
	}
	return s.getAttachmentReader(ctx, a)
}

// preparedExport lets the browser stream a large private archive to disk even
// when the File System Access API is unavailable. The opaque ID only selects
// a file. Download still requires the original administrator's active login.
type preparedExport struct {
	id             string
	viewer, target int32
	filename       string
	file           *os.File
}

func (s *FileServerService) discardExport(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
	s.exporting.Store(false)
}

func (s *FileServerService) expireExport(job *preparedExport) {
	if s.prepared.CompareAndSwap(job, nil) {
		s.discardExport(job.file)
	}
}

// serveMemoExport stages one private archive at a time. An unavailable file
// must not leave the user with a truncated ZIP and an HTTP success response.
func (s *FileServerService) serveMemoExport(c *echo.Context) error {
	req := c.Request()
	ctx := req.Context()
	c.Response().Header().Set("Cache-Control", "private, no-store")
	prepare := req.Method == http.MethodPost
	cookie := req.Header.Get("Cookie")
	if prepare {
		// Require an explicit bearer credential before starting a staged download.
		cookie = ""
	}
	viewer, err := s.authenticator.AuthenticateToUser(ctx, req.Header.Get("Authorization"), cookie)
	if err != nil || viewer == nil {
		return echo.NewHTTPError(http.StatusUnauthorized, "authentication required")
	}
	if viewer.Role != store.RoleAdmin {
		return echo.NewHTTPError(http.StatusForbidden, "administrator required")
	}
	name := c.Param("identifier")
	user, err := s.Store.GetUser(ctx, &store.FindUser{Username: &name})
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to read account")
	}
	if user == nil {
		return echo.NewHTTPError(http.StatusNotFound, "account not found")
	}
	if prepare {
		browser, err := s.authenticator.AuthenticateToUser(ctx, "", req.Header.Get("Cookie"))
		if err != nil || browser == nil || browser.ID != viewer.ID {
			return echo.NewHTTPError(http.StatusPreconditionFailed, "matching browser login required")
		}
	} else if req.URL.Query().Has("prepared") {
		job := s.prepared.Load()
		if job == nil || job.id != c.QueryParam("prepared") || job.viewer != viewer.ID ||
			job.target != user.ID || !s.prepared.CompareAndSwap(job, nil) {
			return echo.NewHTTPError(http.StatusNotFound, "export unavailable")
		}
		defer s.discardExport(job.file)
		return downloadExport(c, job.filename, job.file)
	}
	if !s.exporting.CompareAndSwap(false, true) {
		return echo.NewHTTPError(http.StatusTooManyRequests, "another export is running")
	}
	file, err := os.CreateTemp("", "memos-export-*.zip")
	if err != nil {
		s.exporting.Store(false)
		return echo.NewHTTPError(http.StatusInternalServerError, "cannot prepare export")
	}
	held := false
	defer func() {
		if !held {
			s.discardExport(file)
		}
	}()
	now := time.Now().UTC()
	if err := s.writeMemoExport(ctx, user, file, now); err != nil {
		slog.Warn("memo export failed", "user_id", user.ID, "error", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "export failed, check attachment storage and free space")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "cannot read export")
	}
	filename := fmt.Sprintf("memos-%d-%s.zip", user.ID, now.Format("20060102-150405"))
	if prepare {
		job := &preparedExport{id: rand.Text(), viewer: viewer.ID, target: user.ID, filename: filename, file: file}
		held = true
		s.prepared.Store(job)
		time.AfterFunc(time.Minute, func() { s.expireExport(job) })
		if err := c.JSON(http.StatusOK, map[string]string{"id": job.id}); err != nil {
			s.expireExport(job)
			return err
		}
		return nil
	}
	return downloadExport(c, filename, file)
}

func downloadExport(c *echo.Context, filename string, file *os.File) error {
	header := c.Response().Header()
	header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	header.Set("Content-Type", memoexport.MediaType)
	header.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Response(), c.Request(), filename, time.Time{}, file)
	return nil
}
