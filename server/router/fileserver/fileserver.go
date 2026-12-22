package fileserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/disintegration/imaging"
	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"
	"golang.org/x/sync/semaphore"
	"golang.org/x/sync/singleflight"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/util"
	"github.com/usememos/memos/plugin/storage/s3"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// Constants for file serving configuration.
const (
	// ThumbnailCacheFolder is the folder name where thumbnail images are stored.
	ThumbnailCacheFolder = store.ThumbnailCacheFolder

	// thumbnailMaxSize is the maximum dimension (width or height) for thumbnails.
	thumbnailMaxSize = 600

	// maxConcurrentThumbnails limits concurrent thumbnail generation to prevent memory exhaustion.
	maxConcurrentThumbnails = 3

	// cacheMaxAge is the max-age value for Cache-Control headers (1 hour).
	cacheMaxAge = "public, max-age=3600"
)

// xssUnsafeTypes contains MIME types that could execute scripts if served directly.
// These are served as application/octet-stream to prevent XSS attacks.
var xssUnsafeTypes = map[string]bool{
	"text/html":                true,
	"text/javascript":          true,
	"application/javascript":   true,
	"application/x-javascript": true,
	"text/xml":                 true,
	"application/xml":          true,
	"application/xhtml+xml":    true,
	"image/svg+xml":            true,
}

// thumbnailSupportedTypes contains image MIME types that support thumbnail generation.
var thumbnailSupportedTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/heic": true,
	"image/heif": true,
	"image/webp": true,
}

// avatarAllowedTypes contains MIME types allowed for user avatars.
var avatarAllowedTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/jpg":  true,
	"image/gif":  true,
	"image/webp": true,
	"image/heic": true,
	"image/heif": true,
}

// SupportedThumbnailMimeTypes is the exported list of thumbnail-supported MIME types.
var SupportedThumbnailMimeTypes = []string{
	"image/png",
	"image/jpeg",
	"image/heic",
	"image/heif",
	"image/webp",
}

// dataURIRegex parses data URI format: data:image/png;base64,iVBORw0KGgo...
var dataURIRegex = regexp.MustCompile(`^data:(?P<type>[^;]+);base64,(?P<base64>.+)`)

// FileServerService handles HTTP file serving with proper range request support.
type FileServerService struct {
	Profile       *profile.Profile
	Store         *store.Store
	authenticator *auth.Authenticator
	exporting     atomic.Bool
	prepared      atomic.Pointer[preparedExport]

	// thumbnailSemaphore limits concurrent thumbnail generation.
	thumbnailSemaphore *semaphore.Weighted
	thumbnails         singleflight.Group
}

// NewFileServerService creates a new file server service.
func NewFileServerService(profile *profile.Profile, store *store.Store, secret string) *FileServerService {
	return &FileServerService{
		Profile:            profile,
		Store:              store,
		authenticator:      auth.NewAuthenticator(store, secret),
		thumbnailSemaphore: semaphore.NewWeighted(maxConcurrentThumbnails),
	}
}

// RegisterRoutes registers HTTP file serving routes.
func (s *FileServerService) RegisterRoutes(echoServer *echo.Echo) {
	fileGroup := echoServer.Group("/file")
	fileGroup.GET("/attachments/:uid/:filename", s.serveAttachmentFile)
	fileGroup.GET("/users/:identifier/avatar", s.serveUserAvatar)
	fileGroup.GET("/workspace/export", s.serveWorkspaceExport)
	fileGroup.POST("/workspace/export", s.serveWorkspaceExport)
	fileGroup.GET("/users/:identifier/export", s.serveMemoExport)
	fileGroup.POST("/users/:identifier/export", s.serveMemoExport)
}

// =============================================================================
// HTTP Handlers
// =============================================================================

// serveAttachmentFile serves attachment binary content using native HTTP.
func (s *FileServerService) serveAttachmentFile(c *echo.Context) error {
	ctx := c.Request().Context()
	uid := c.Param("uid")
	wantThumbnail := c.QueryParam("thumbnail") == "true"

	// Step 1: Load metadata WITHOUT blob (cheap SQL read — the blob can be tens of MB).
	attachment, err := s.Store.GetAttachment(ctx, &store.FindAttachment{
		UID:     &uid,
		GetBlob: false, IncludeMemoAccess: true,
	})
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to get attachment").Wrap(err)
	}
	if attachment == nil {
		return echo.NewHTTPError(http.StatusNotFound, "attachment not found")
	}

	if err := s.checkAttachmentPermission(ctx, c, attachment); err != nil {
		return err
	}

	// Always revalidate permissions, including conditional and range requests.
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-cache")
	contentType := s.sanitizeContentType(attachment.Type)

	modTime := time.Unix(attachment.UpdatedTs, 0)
	videoPoster := wantThumbnail && strings.HasPrefix(attachment.Type, "video/")
	thumbnail := wantThumbnail && (thumbnailSupportedTypes[attachment.Type] || videoPoster)
	if attachment.StorageType == storepb.AttachmentStorageType_LOCAL && thumbnail {
		// Do not expose a stale thumbnail for a missing local original.
		name, err := s.resolveLocalPath(attachment.Reference)
		if err != nil {
			return attachmentReadError(err)
		}
		if info, err := os.Stat(name); err != nil {
			return attachmentReadError(err)
		} else if !info.Mode().IsRegular() {
			return attachmentReadError(os.ErrNotExist)
		}
	}
	// Check the cache before loading a database blob, a local original or an S3 object.
	if thumbnail {
		if file, err := os.Open(attachment.ThumbnailPath(s.Profile.Data)); err == nil {
			defer file.Close()
			if info, e := file.Stat(); e == nil && info.Mode().IsRegular() && info.Size() > 0 {
				return serveThumbnail(c, attachment, file, modTime)
			}
		}
	}
	// Local and S3 metadata already holds the storage reference. Reload only
	// database-backed bytes, and recheck permissions if the row moved.
	if attachment.StorageType == storepb.AttachmentStorageType_ATTACHMENT_STORAGE_TYPE_UNSPECIFIED {
		if videoPoster && attachment.Size > maxStagedVideoSize {
			return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "video too large to stage")
		}
		if !thumbnail && isNotModifiedSince(c.Request(), modTime) && c.Request().Header.Get("If-None-Match") == "" {
			c.Response().WriteHeader(http.StatusNotModified)
			return nil
		}
		full, err := s.Store.GetAttachment(ctx, &store.FindAttachment{ID: &attachment.ID, GetBlob: true, IncludeMemoAccess: true})
		if err != nil {
			return attachmentReadError(err)
		}
		if full == nil || full.UID != uid {
			return attachmentReadError(os.ErrNotExist)
		}
		if err := s.checkAttachmentPermission(ctx, c, full); err != nil {
			return err
		}
		attachment = full
		contentType = s.sanitizeContentType(full.Type)
	}
	if videoPoster {
		// A poster request must never fall through to sending the entire video.
		data, err := s.getOrGenerateThumbnail(ctx, attachment)
		if err != nil {
			return echo.NewHTTPError(http.StatusUnprocessableEntity, "video preview unavailable").Wrap(err)
		}
		return serveThumbnail(c, attachment, bytes.NewReader(data), modTime)
	}
	if isMediaType(attachment.Type) {
		return s.serveMediaStream(c, attachment, contentType)
	}

	return s.serveStaticFile(c, attachment, contentType, wantThumbnail)
}

// serveUserAvatar serves user avatar images.
func (s *FileServerService) serveUserAvatar(c *echo.Context) error {
	ctx := c.Request().Context()
	identifier := c.Param("identifier")

	user, err := s.getUserByIdentifier(ctx, identifier)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to get user").Wrap(err)
	}
	if user == nil {
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}
	if user.AvatarURL == "" {
		return echo.NewHTTPError(http.StatusNotFound, "avatar not found")
	}

	imageType, imageData, err := s.parseDataURI(user.AvatarURL)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to parse avatar data").Wrap(err)
	}

	if !avatarAllowedTypes[imageType] {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid avatar image type")
	}

	setSecurityHeaders(c)
	c.Response().Header().Set(echo.HeaderContentType, imageType)
	c.Response().Header().Set(echo.HeaderCacheControl, cacheMaxAge)

	return c.Blob(http.StatusOK, imageType, imageData)
}

// =============================================================================
// File Serving Methods
// =============================================================================

// serveMediaStream serves video/audio files using streaming to avoid memory exhaustion.
func (s *FileServerService) serveMediaStream(c *echo.Context, attachment *store.Attachment, contentType string) error {
	setSecurityHeaders(c)
	switch attachment.StorageType {
	case storepb.AttachmentStorageType_LOCAL:
		filePath, err := s.resolveLocalPath(attachment.Reference)
		if err != nil {
			return echo.NewHTTPError(http.StatusInternalServerError, "failed to resolve file path").Wrap(err)
		}
		file, err := os.Open(filePath)
		if err != nil {
			return attachmentReadError(err)
		}
		defer file.Close()
		setMediaHeaders(c, contentType, attachment.Type)
		http.ServeContent(c.Response(), c.Request(), attachment.Filename, time.Unix(attachment.UpdatedTs, 0), file)
		return nil

	case storepb.AttachmentStorageType_S3:
		presignURL, err := s.getS3PresignedURL(c.Request().Context(), attachment)
		if err != nil {
			return echo.NewHTTPError(http.StatusInternalServerError, "failed to generate presigned URL").Wrap(err)
		}
		return c.Redirect(http.StatusTemporaryRedirect, presignURL)

	default:
		// Database storage fallback.
		setMediaHeaders(c, contentType, attachment.Type)
		modTime := time.Unix(attachment.UpdatedTs, 0)
		http.ServeContent(c.Response(), c.Request(), attachment.Filename, modTime, bytes.NewReader(attachment.Blob))
		return nil
	}
}

// serveStaticFile serves non-streaming files (images, documents, etc.).
// Uses http.ServeContent for proper range-request, ETag, and conditional-request support,
// which prevents ERR_CACHE_WRITE_FAILURE on large files and enables efficient 304 responses.
func (s *FileServerService) serveStaticFile(c *echo.Context, attachment *store.Attachment, contentType string, wantThumbnail bool) error {
	if wantThumbnail && thumbnailSupportedTypes[attachment.Type] {
		data, err := s.getOrGenerateThumbnail(c.Request().Context(), attachment)
		if err == nil {
			return serveThumbnail(c, attachment, bytes.NewReader(data), time.Unix(attachment.UpdatedTs, 0))
		}
		if c.Request().Context().Err() != nil {
			return c.Request().Context().Err()
		}
		slog.Warn("failed to get thumbnail", "error", err)
	}
	// ServeContent seeks only the requested range and can answer a 304
	// without reading the entire local file into memory.
	var source io.ReadSeeker
	switch attachment.StorageType {
	case storepb.AttachmentStorageType_LOCAL:
		path, err := s.resolveLocalPath(attachment.Reference)
		if err != nil {
			return attachmentReadError(err)
		}
		file, err := os.Open(path)
		if err != nil {
			return attachmentReadError(err)
		}
		defer file.Close()
		if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
			return attachmentReadError(os.ErrNotExist)
		}
		source = file
	case storepb.AttachmentStorageType_S3:
		blob, err := s.downloadFromS3(attachment)
		if err != nil {
			return attachmentReadError(err)
		}
		source = bytes.NewReader(blob)
	default:
		source = bytes.NewReader(attachment.Blob)
	}
	setSecurityHeaders(c)
	setMediaHeaders(c, contentType, attachment.Type)

	// Force download for non-media files to prevent XSS execution.
	if !strings.HasPrefix(contentType, "image/") && contentType != "application/pdf" {
		c.Response().Header().Set(echo.HeaderContentDisposition, mime.FormatMediaType("attachment", map[string]string{"filename": attachment.Filename}))
	}

	http.ServeContent(c.Response(), c.Request(), attachment.Filename, time.Unix(attachment.UpdatedTs, 0), source)
	return nil
}

func serveThumbnail(c *echo.Context, attachment *store.Attachment, src io.ReadSeeker, modTime time.Time) error {
	setSecurityHeaders(c)
	// Never take a cached preview's MIME type from a user-supplied extension.
	var head [32]byte
	n, err := src.Read(head[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return attachmentReadError(err)
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return attachmentReadError(err)
	}
	mimeType := http.DetectContentType(head[:n])
	if !strings.HasPrefix(mimeType, "image/") {
		return attachmentReadError(os.ErrNotExist)
	}
	setMediaHeaders(c, mimeType, attachment.Type)
	http.ServeContent(c.Response(), c.Request(), attachment.Filename, modTime, src)
	return nil
}

// getAttachmentReader returns a reader for streaming attachment content.
func (s *FileServerService) getAttachmentReader(ctx context.Context, attachment *store.Attachment) (io.ReadCloser, error) {
	switch attachment.StorageType {
	case storepb.AttachmentStorageType_LOCAL:
		filePath, err := s.resolveLocalPath(attachment.Reference)
		if err != nil {
			return nil, err
		}
		file, err := os.Open(filePath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, errors.Wrap(err, "file not found")
			}
			return nil, errors.Wrap(err, "failed to open file")
		}
		return file, nil

	case storepb.AttachmentStorageType_S3:
		s3Client, s3Object, err := s.createS3Client(attachment)
		if err != nil {
			return nil, err
		}
		reader, err := s3Client.GetObjectStream(ctx, s3Object.Key)
		if err != nil {
			return nil, errors.Wrap(err, "failed to stream from S3")
		}
		return reader, nil

	default:
		return io.NopCloser(bytes.NewReader(attachment.Blob)), nil
	}
}

// resolveLocalPath converts a storage reference to an absolute file path.
func (s *FileServerService) resolveLocalPath(reference string) (string, error) {
	filePath := filepath.FromSlash(reference)
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(s.Profile.Data, filePath)
	}
	return filePath, nil
}

// createS3Client creates an S3 client from attachment payload.
func (*FileServerService) createS3Client(attachment *store.Attachment) (*s3.Client, *storepb.AttachmentPayload_S3Object, error) {
	if attachment.Payload == nil {
		return nil, nil, errors.New("attachment payload is missing")
	}
	s3Object := attachment.Payload.GetS3Object()
	if s3Object == nil {
		return nil, nil, errors.New("S3 object payload is missing")
	}
	if s3Object.S3Config == nil {
		return nil, nil, errors.New("S3 config is missing")
	}
	if s3Object.Key == "" {
		return nil, nil, errors.New("S3 object key is missing")
	}

	client, err := s3.NewClient(context.Background(), s3Object.S3Config)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to create S3 client")
	}
	return client, s3Object, nil
}

// downloadFromS3 downloads the entire object from S3.
func (s *FileServerService) downloadFromS3(attachment *store.Attachment) ([]byte, error) {
	client, s3Object, err := s.createS3Client(attachment)
	if err != nil {
		return nil, err
	}

	blob, err := client.GetObject(context.Background(), s3Object.Key)
	if err != nil {
		return nil, errors.Wrap(err, "failed to download from S3")
	}
	return blob, nil
}

// getS3PresignedURL generates a presigned URL for direct S3 access.
func (s *FileServerService) getS3PresignedURL(ctx context.Context, attachment *store.Attachment) (string, error) {
	client, s3Object, err := s.createS3Client(attachment)
	if err != nil {
		return "", err
	}

	url, err := client.PresignGetObject(ctx, s3Object.Key)
	if err != nil {
		return "", errors.Wrap(err, "failed to presign URL")
	}
	return url, nil
}

// =============================================================================
// Thumbnail Generation
// =============================================================================

// getOrGenerateThumbnail returns the thumbnail image of the attachment.
// Uses semaphore to limit concurrent thumbnail generation and prevent memory exhaustion.
func (s *FileServerService) getOrGenerateThumbnail(ctx context.Context, attachment *store.Attachment) ([]byte, error) {
	thumbnailPath, err := s.getThumbnailPath(attachment)
	if err != nil {
		return nil, err
	}

	// Concurrent requests for the same asset share decoding and resizing.
	result, err, _ := s.thumbnails.Do(thumbnailPath, func() (any, error) {
		weight := int64(1)
		if strings.HasPrefix(attachment.Type, "video/") {
			weight = 2 // At most one video decoder at a time, with room for an image.
		}
		if err := s.thumbnailSemaphore.Acquire(ctx, weight); err != nil {
			return nil, errors.Wrap(err, "acquire thumbnail slot")
		}
		defer s.thumbnailSemaphore.Release(weight)
		if data, err := os.ReadFile(thumbnailPath); err == nil && len(data) > 0 {
			return data, nil
		}
		return s.generateThumbnail(ctx, attachment, thumbnailPath)
	})
	if err != nil {
		return nil, err
	}
	data, ok := result.([]byte)
	if !ok {
		return nil, errors.New("invalid thumbnail content")
	}
	return data, nil
}

func (s *FileServerService) getThumbnailPath(attachment *store.Attachment) (string, error) {
	cacheFolder := filepath.Join(s.Profile.Data, ThumbnailCacheFolder)
	if err := os.MkdirAll(cacheFolder, os.ModePerm); err != nil {
		return "", errors.Wrap(err, "failed to create thumbnail cache folder")
	}
	return attachment.ThumbnailPath(s.Profile.Data), nil
}

// generateThumbnail creates a new thumbnail and saves it to disk.
func (s *FileServerService) generateThumbnail(ctx context.Context, attachment *store.Attachment, thumbnailPath string) ([]byte, error) {
	if strings.HasPrefix(attachment.Type, "video/") {
		data, err := s.videoPoster(ctx, attachment)
		if err != nil {
			return nil, err
		}
		if err := cacheThumbnail(thumbnailPath, data); err != nil {
			slog.Warn("could not cache video poster", "attachment_id", attachment.ID)
		}
		return data, nil
	}
	reader, err := s.getAttachmentReader(ctx, attachment)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get attachment reader")
	}
	defer reader.Close()

	img, err := imaging.Decode(reader, imaging.AutoOrientation(true))
	if err != nil {
		return nil, errors.Wrap(err, "failed to decode image")
	}

	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	thumbnailWidth, thumbnailHeight := calculateThumbnailDimensions(width, height)

	thumbnailImage := imaging.Resize(img, thumbnailWidth, thumbnailHeight, imaging.Lanczos)

	format := imaging.JPEG
	if attachment.Type == "image/png" || attachment.Type == "image/webp" {
		format = imaging.PNG
	}
	var output bytes.Buffer
	if err := imaging.Encode(&output, thumbnailImage, format); err != nil {
		return nil, errors.Wrap(err, "encode thumbnail")
	}
	// Publish only a complete preview. A failed cache write should not
	// force the client to download a multi-megabyte original.
	if err := cacheThumbnail(thumbnailPath, output.Bytes()); err != nil {
		slog.Warn("could not cache thumbnail", "attachment_id", attachment.ID)
	}
	return output.Bytes(), nil
}

func cacheThumbnail(name string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".preview-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

// calculateThumbnailDimensions calculates the target dimensions for a thumbnail.
// The largest dimension is constrained to thumbnailMaxSize while maintaining aspect ratio.
// Small images are not enlarged.
func calculateThumbnailDimensions(width, height int) (int, int) {
	if max(width, height) <= thumbnailMaxSize {
		return width, height
	}
	if width >= height {
		return thumbnailMaxSize, 0 // Landscape: constrain width.
	}
	return 0, thumbnailMaxSize // Portrait: constrain height.
}

// =============================================================================
// Authentication & Authorization
// =============================================================================

// checkAttachmentPermission verifies the user has permission to access the attachment.
func (s *FileServerService) checkAttachmentPermission(ctx context.Context, c *echo.Context, attachment *store.Attachment) error {
	// For unlinked attachments, only the creator can access.
	if attachment.MemoID == nil {
		user, err := s.getCurrentUser(ctx, c)
		if err != nil {
			return echo.NewHTTPError(http.StatusInternalServerError, "failed to get current user").Wrap(err)
		}
		if user == nil {
			return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized access")
		}
		if user.ID != attachment.CreatorID && user.Role != store.RoleAdmin {
			return echo.NewHTTPError(http.StatusForbidden, "forbidden access")
		}
		return nil
	}

	// The same indexed lookup supplies the memo's current access policy.
	// Do not fetch or parse the entire parent memo on every media request.
	if attachment.MemoUID == nil || attachment.MemoCreatorID <= 0 {
		return echo.NewHTTPError(http.StatusNotFound, "memo not found")
	}
	if attachment.MemoVisibility == store.Public && attachment.MemoStatus == store.Normal {
		return nil
	}

	user, err := s.getCurrentUser(ctx, c)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "failed to get current user").Wrap(err)
	}
	if user == nil {
		return echo.NewHTTPError(http.StatusUnauthorized, "unauthorized access")
	}

	if (attachment.MemoVisibility == store.Private || attachment.MemoStatus != store.Normal) && user.ID != attachment.MemoCreatorID && user.Role != store.RoleAdmin {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden access")
	}

	return nil
}

// getCurrentUser retrieves the current authenticated user from the request.
// Authentication priority: Bearer token (Access Token V2 or PAT) > Refresh token cookie.
func (s *FileServerService) getCurrentUser(ctx context.Context, c *echo.Context) (*store.User, error) {
	authHeader := c.Request().Header.Get(echo.HeaderAuthorization)
	cookieHeader := c.Request().Header.Get("Cookie")
	user, err := s.authenticator.AuthenticateToUser(ctx, authHeader, cookieHeader)
	if errors.Is(err, auth.ErrInvalidSession) {
		return nil, nil
	}
	return user, err
}

// getUserByIdentifier finds a user by either ID or username.
func (s *FileServerService) getUserByIdentifier(ctx context.Context, identifier string) (*store.User, error) {
	if userID, err := util.ConvertStringToInt32(identifier); err == nil {
		return s.Store.GetUser(ctx, &store.FindUser{ID: &userID})
	}
	return s.Store.GetUser(ctx, &store.FindUser{Username: &identifier})
}

// =============================================================================
// Helper Functions
// =============================================================================

// sanitizeContentType converts potentially dangerous MIME types to safe alternatives.
func (*FileServerService) sanitizeContentType(mimeType string) string {
	// Older rows can include parameters or mixed-case MIME types.
	contentType, _, err := mime.ParseMediaType(mimeType)
	if err != nil || xssUnsafeTypes[contentType] {
		return "application/octet-stream"
	}
	if strings.HasPrefix(contentType, "text/") {
		contentType += "; charset=utf-8"
	}
	return contentType
}

// parseDataURI extracts MIME type and decoded data from a data URI.
func (*FileServerService) parseDataURI(dataURI string) (string, []byte, error) {
	matches := dataURIRegex.FindStringSubmatch(dataURI)
	if len(matches) != 3 {
		return "", nil, errors.New("invalid data URI format")
	}

	imageType := matches[1]
	imageData, err := base64.StdEncoding.DecodeString(matches[2])
	if err != nil {
		return "", nil, errors.Wrap(err, "failed to decode base64 data")
	}

	return imageType, imageData, nil
}

// isMediaType checks if the MIME type is video or audio.
func isMediaType(mimeType string) bool {
	return strings.HasPrefix(mimeType, "video/") || strings.HasPrefix(mimeType, "audio/")
}

// isNotModifiedSince returns true when the request carries an If-Modified-Since
// header that indicates the client's cached copy is still fresh.
func isNotModifiedSince(r *http.Request, modTime time.Time) bool {
	ims := r.Header.Get("If-Modified-Since")
	if ims == "" {
		return false
	}
	t, err := http.ParseTime(ims)
	if err != nil {
		return false
	}
	// Not modified when the resource has not changed since the client's copy.
	return !modTime.Truncate(time.Second).After(t)
}

// setSecurityHeaders sets common security headers for all responses.
func setSecurityHeaders(c *echo.Context) {
	h := c.Response().Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline';")
}

// setMediaHeaders sets headers for media file responses.
func setMediaHeaders(c *echo.Context, contentType, originalType string) {
	h := c.Response().Header()
	h.Set(echo.HeaderContentType, contentType)

	// Support HDR/wide color gamut for images and videos.
	if strings.HasPrefix(originalType, "image/") || strings.HasPrefix(originalType, "video/") {
		h.Set("Color-Gamut", "srgb, p3, rec2020")
	}
}

func attachmentReadError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return echo.NewHTTPError(http.StatusNotFound, "attachment file not found")
	}
	return echo.NewHTTPError(http.StatusInternalServerError, "failed to read attachment").Wrap(err)
}
