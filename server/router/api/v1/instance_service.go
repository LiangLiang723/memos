package v1

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/internal/version"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

const attachmentMigrationBatchSize = 10

// GetInstanceProfile returns the instance profile.
func (s *APIV1Service) GetInstanceProfile(ctx context.Context, _ *v1pb.GetInstanceProfileRequest) (*v1pb.InstanceProfile, error) {
	admin, err := s.GetInstanceAdmin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get instance admin: %v", err)
	}

	instanceProfile := &v1pb.InstanceProfile{
		Version:        s.Profile.Version,
		EditionVersion: version.Edition,
		Demo:           s.Profile.Demo,
		InstanceUrl:    s.Profile.InstanceURL,
		Admin:          admin, // nil when not initialized
	}
	return instanceProfile, nil
}

func (s *APIV1Service) GetInstanceSetting(ctx context.Context, request *v1pb.GetInstanceSettingRequest) (*v1pb.InstanceSetting, error) {
	instanceSettingKeyString, err := ExtractInstanceSettingKeyFromName(request.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid instance setting name: %v", err)
	}

	instanceSettingKey := storepb.InstanceSettingKey(storepb.InstanceSettingKey_value[instanceSettingKeyString])
	// Get instance setting from store with default value.
	switch instanceSettingKey {
	case storepb.InstanceSettingKey_BASIC:
		_, err = s.Store.GetInstanceBasicSetting(ctx)
	case storepb.InstanceSettingKey_GENERAL:
		_, err = s.Store.GetInstanceGeneralSetting(ctx)
	case storepb.InstanceSettingKey_MEMO_RELATED:
		_, err = s.Store.GetInstanceMemoRelatedSetting(ctx)
	case storepb.InstanceSettingKey_STORAGE:
		_, err = s.Store.GetInstanceStorageSetting(ctx)
	default:
		return nil, status.Errorf(codes.InvalidArgument, "unsupported instance setting key: %v", instanceSettingKey)
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get instance setting: %v", err)
	}

	instanceSetting, err := s.Store.GetInstanceSetting(ctx, &store.FindInstanceSetting{
		Name: instanceSettingKey.String(),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get instance setting: %v", err)
	}
	if instanceSetting == nil {
		return nil, status.Errorf(codes.NotFound, "instance setting not found")
	}

	// For storage setting, only admin can get it.
	if instanceSetting.Key == storepb.InstanceSettingKey_STORAGE {
		user, err := s.fetchCurrentUser(ctx)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
		}
		if user == nil {
			return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
		}
		if user.Role != store.RoleAdmin {
			return nil, status.Errorf(codes.PermissionDenied, "permission denied")
		}
	}

	return convertInstanceSettingFromStore(instanceSetting), nil
}

func (s *APIV1Service) UpdateInstanceSetting(ctx context.Context, request *v1pb.UpdateInstanceSettingRequest) (*v1pb.InstanceSetting, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	if user.Role != store.RoleAdmin {
		return nil, status.Errorf(codes.PermissionDenied, "permission denied")
	}

	// TODO: Apply update_mask if specified
	_ = request.UpdateMask

	if request.GetSetting() == nil {
		return nil, status.Errorf(codes.InvalidArgument, "setting is required")
	}
	updateSetting := convertInstanceSettingToStore(request.Setting)
	switch updateSetting.Key {
	case storepb.InstanceSettingKey_STORAGE:
		next := updateSetting.GetStorageSetting()
		if next == nil || next.UploadSizeLimitMb < 0 || next.UploadSizeLimitMb > (1<<42) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid storage setting")
		}
		previous, err := s.Store.GetInstanceStorageSetting(ctx)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to read storage configuration")
		}
		if next.S3Config == nil && previous.S3Config != nil {
			next.S3Config = previous.S3Config
		}
		if cfg := next.S3Config; cfg != nil && cfg.AccessKeySecret == "" && previous.S3Config != nil {
			old := previous.S3Config
			if cfg.Endpoint != old.Endpoint || cfg.AccessKeyId != old.AccessKeyId || cfg.Bucket != old.Bucket || cfg.Region != old.Region {
				return nil, status.Errorf(codes.InvalidArgument, "enter the S3 secret again when changing the storage connection")
			}
			cfg.AccessKeySecret = old.AccessKeySecret
		}
		if next.StorageType == storepb.InstanceStorageSetting_S3 && (next.S3Config.GetAccessKeySecret() == "" || next.S3Config.GetAccessKeyId() == "") {
			return nil, status.Errorf(codes.InvalidArgument, "S3 credentials are required")
		}
	case storepb.InstanceSettingKey_MEMO_RELATED:
		next := updateSetting.GetMemoRelatedSetting()
		if next == nil {
			return nil, status.Errorf(codes.InvalidArgument, "missing memo settings")
		}
		previous, err := s.Store.GetInstanceMemoRelatedSetting(ctx)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to read map configuration")
		}
		if next.MapSetting == nil {
			next.MapSetting = previous.MapSetting
		} else {
			if next.MapSetting.AmapApiKey == "" {
				next.MapSetting.AmapApiKey = previous.MapSetting.GetAmapApiKey()
			}
			if request.Setting.GetMemoRelatedSetting().GetMapSetting().GetClearAmapSecurityKey() {
				next.MapSetting.AmapSecurityKey = ""
			} else if next.MapSetting.AmapSecurityKey == "" {
				next.MapSetting.AmapSecurityKey = previous.MapSetting.GetAmapSecurityKey()
			}
			if next.MapSetting.Provider == storepb.MapProvider_AMAP && next.MapSetting.AmapApiKey == "" {
				return nil, status.Errorf(codes.InvalidArgument, "AMap API key is required")
			}
		}
	case storepb.InstanceSettingKey_GENERAL:
		if updateSetting.GetGeneralSetting() == nil {
			return nil, status.Errorf(codes.InvalidArgument, "missing general settings")
		}
	default:
		return nil, status.Errorf(codes.InvalidArgument, "unsupported setting")
	}
	instanceSetting, err := s.Store.UpsertInstanceSetting(ctx, updateSetting)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to upsert instance setting: %v", err)
	}

	return convertInstanceSettingFromStore(instanceSetting), nil
}

// MigrateDatabaseAttachmentsToLocal migrates database-backed image attachments to local storage.
func (s *APIV1Service) MigrateDatabaseAttachmentsToLocal(ctx context.Context, request *v1pb.MigrateDatabaseAttachmentsToLocalRequest) (*v1pb.MigrateDatabaseAttachmentsToLocalResponse, error) {
	s.migrationMu.Lock()
	defer s.migrationMu.Unlock()
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	if user.Role != store.RoleAdmin {
		return nil, status.Errorf(codes.PermissionDenied, "permission denied")
	}

	instanceStorageSetting, err := s.Store.GetInstanceStorageSetting(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get instance storage setting: %v", err)
	}
	if instanceStorageSetting.StorageType != storepb.InstanceStorageSetting_LOCAL {
		return nil, status.Errorf(codes.FailedPrecondition, "storage type must be local before migrating attachments")
	}
	if instanceStorageSetting.FilepathTemplate == "" {
		return nil, status.Errorf(codes.FailedPrecondition, "local filepath template is required")
	}

	databaseStorageType := storepb.AttachmentStorageType_ATTACHMENT_STORAGE_TYPE_UNSPECIFIED
	total, err := s.countAttachments(ctx, databaseStorageType)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count database attachments: %v", err)
	}

	response := &v1pb.MigrateDatabaseAttachmentsToLocalResponse{
		Total: total,
	}
	limit := normalizeAttachmentMigrationBatchSize(request.BatchSize)
	attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{
		GetBlob:     true,
		StorageType: &databaseStorageType,
		Limit:       &limit,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list database attachments: %v", err)
	}

	for _, attachment := range attachments {
		if len(attachment.Blob) == 0 {
			// Skip attachments with empty blobs rather than failing the whole batch.
			continue
		}
		if err := s.migrateDatabaseAttachmentToLocal(ctx, attachment, instanceStorageSetting.FilepathTemplate); err != nil {
			return nil, status.Errorf(codes.Internal, "failed to migrate attachment %s: %v", attachment.UID, err)
		}
		response.Migrated++
	}
	response.Message = fmt.Sprintf("Migrated %d of %d database attachments to local storage.", response.Migrated, response.Total)
	return response, nil
}

// MigrateLocalAttachmentsToDatabase migrates local image attachments back to database storage.
func (s *APIV1Service) MigrateLocalAttachmentsToDatabase(ctx context.Context, request *v1pb.MigrateLocalAttachmentsToDatabaseRequest) (*v1pb.MigrateLocalAttachmentsToDatabaseResponse, error) {
	s.migrationMu.Lock()
	defer s.migrationMu.Unlock()
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	if user.Role != store.RoleAdmin {
		return nil, status.Errorf(codes.PermissionDenied, "permission denied")
	}

	instanceStorageSetting, err := s.Store.GetInstanceStorageSetting(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get instance storage setting: %v", err)
	}
	if instanceStorageSetting.StorageType != storepb.InstanceStorageSetting_DATABASE {
		return nil, status.Errorf(codes.FailedPrecondition, "storage type must be database before migrating attachments")
	}

	localStorageType := storepb.AttachmentStorageType_LOCAL
	total, err := s.countAttachments(ctx, localStorageType)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count local attachments: %v", err)
	}

	response := &v1pb.MigrateLocalAttachmentsToDatabaseResponse{
		Total: total,
	}
	limit := normalizeAttachmentMigrationBatchSize(request.BatchSize)
	attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{
		StorageType: &localStorageType,
		Limit:       &limit,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list local attachments: %v", err)
	}

	for _, attachment := range attachments {
		if attachment.Reference == "" {
			return nil, status.Errorf(codes.FailedPrecondition, "attachment %s has no local file reference to migrate", attachment.UID)
		}
		if err := s.migrateLocalAttachmentToDatabase(ctx, attachment); err != nil {
			return nil, status.Errorf(codes.Internal, "failed to migrate attachment %s: %v", attachment.UID, err)
		}
		response.Migrated++
	}
	response.Message = fmt.Sprintf("Migrated %d of %d local attachments to database storage.", response.Migrated, response.Total)
	return response, nil
}

// MigrateLocalAttachmentsToTemplate reorganizes all local attachments using the current filepath template.
func (s *APIV1Service) MigrateLocalAttachmentsToTemplate(ctx context.Context, request *v1pb.MigrateLocalAttachmentsToTemplateRequest) (*v1pb.MigrateLocalAttachmentsToTemplateResponse, error) {
	s.migrationMu.Lock()
	defer s.migrationMu.Unlock()
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	if user.Role != store.RoleAdmin {
		return nil, status.Errorf(codes.PermissionDenied, "permission denied")
	}

	instanceStorageSetting, err := s.Store.GetInstanceStorageSetting(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get instance storage setting: %v", err)
	}
	if instanceStorageSetting.StorageType != storepb.InstanceStorageSetting_LOCAL {
		return nil, status.Errorf(codes.FailedPrecondition, "storage type must be local before reorganizing attachments")
	}
	if instanceStorageSetting.FilepathTemplate == "" {
		return nil, status.Errorf(codes.FailedPrecondition, "local filepath template is required")
	}

	localStorageType := storepb.AttachmentStorageType_LOCAL
	total, err := s.countAttachments(ctx, localStorageType)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count local image attachments: %v", err)
	}

	offset := int(request.Offset)
	if offset < 0 {
		offset = 0
	}
	limit := normalizeAttachmentMigrationBatchSize(request.BatchSize)
	attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{
		StorageType: &localStorageType,
		Limit:       &limit,
		Offset:      &offset,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list local image attachments: %v", err)
	}

	response := &v1pb.MigrateLocalAttachmentsToTemplateResponse{
		Total:      total,
		NextOffset: -1,
	}
	for _, attachment := range attachments {
		if attachment.Reference == "" {
			return nil, status.Errorf(codes.FailedPrecondition, "attachment %s has no local file reference to reorganize", attachment.UID)
		}
		targetReference := attachmentPathForTemplate(instanceStorageSetting.FilepathTemplate, attachment)
		// A UID suffix marks a collision resolved by a previous pass.
		if sameAttachmentPath(s.Profile.Data, attachment.Reference, targetReference) ||
			sameAttachmentPath(s.Profile.Data, attachment.Reference, collisionReference(targetReference, attachment.UID)) {
			response.Skipped++
			continue
		}
		if err := s.reorganizeLocalAttachment(ctx, attachment, targetReference); err != nil {
			return nil, status.Errorf(codes.Internal, "failed to reorganize attachment %s: %v", attachment.UID, err)
		}
		response.Migrated++
	}
	if len(attachments) == limit {
		response.NextOffset = int32(offset + len(attachments))
	}
	response.Message = fmt.Sprintf("Reorganized %d of %d local attachments.", response.Migrated, response.Total)
	return response, nil
}

func normalizeAttachmentMigrationBatchSize(batchSize int32) int {
	if batchSize <= 0 {
		return attachmentMigrationBatchSize
	}
	if batchSize > 100 {
		return 100
	}
	return int(batchSize)
}

func (s *APIV1Service) countAttachments(ctx context.Context, storageType storepb.AttachmentStorageType) (int32, error) {
	total := int32(0)
	limit := 100
	offset := 0
	for {
		attachments, err := s.Store.ListAttachments(ctx, &store.FindAttachment{
			StorageType: &storageType,
			Limit:       &limit,
			Offset:      &offset,
		})
		if err != nil {
			return 0, err
		}
		if len(attachments) == 0 {
			return total, nil
		}
		total += int32(len(attachments))
		if len(attachments) < limit {
			return total, nil
		}
		offset += len(attachments)
	}
}

func (s *APIV1Service) migrateDatabaseAttachmentToLocal(ctx context.Context, attachment *store.Attachment, filepathTemplate string) error {
	internalPath := attachmentPathForTemplate(filepathTemplate, attachment)

	internalPath, err := writeLocalAttachment(s.Profile.Data, internalPath, attachment.UID, bytes.NewReader(attachment.Blob))
	if err != nil {
		return err
	}
	osPath := resolveAttachmentPath(s.Profile.Data, internalPath)

	emptyBlob := []byte{}
	localStorageType := storepb.AttachmentStorageType_LOCAL
	emptyPayload := &storepb.AttachmentPayload{}
	now := time.Now().Unix()
	if err := s.Store.UpdateAttachment(ctx, &store.UpdateAttachment{
		ID:          attachment.ID,
		UpdatedTs:   &now,
		Blob:        &emptyBlob,
		StorageType: &localStorageType,
		Reference:   &internalPath,
		Payload:     emptyPayload,
	}); err != nil {
		if removeErr := os.Remove(osPath); removeErr != nil && !os.IsNotExist(removeErr) {
			return errors.Wrapf(err, "failed to update attachment record and rollback local file: %v", removeErr)
		}
		return errors.Wrap(err, "failed to update attachment record")
	}
	return nil
}

func (s *APIV1Service) migrateLocalAttachmentToDatabase(ctx context.Context, attachment *store.Attachment) error {
	osPath := filepath.FromSlash(attachment.Reference)
	if !filepath.IsAbs(osPath) {
		osPath = filepath.Join(s.Profile.Data, osPath)
	}
	blob, err := os.ReadFile(osPath)
	if err != nil {
		return describeLocalStorageError(err, "read local attachment file")
	}
	if len(blob) == 0 {
		return errors.Errorf("local attachment file is empty: %s", osPath)
	}

	emptyReference := ""
	databaseStorageType := storepb.AttachmentStorageType_ATTACHMENT_STORAGE_TYPE_UNSPECIFIED
	emptyPayload := &storepb.AttachmentPayload{}
	now := time.Now().Unix()
	if err := s.Store.UpdateAttachment(ctx, &store.UpdateAttachment{
		ID:          attachment.ID,
		UpdatedTs:   &now,
		Blob:        &blob,
		StorageType: &databaseStorageType,
		Reference:   &emptyReference,
		Payload:     emptyPayload,
	}); err != nil {
		return errors.Wrap(err, "failed to update attachment record")
	}

	if err := s.Store.RemoveUnreferencedLocalFile(ctx, attachment.Reference); err != nil {
		if rollbackErr := s.rollbackLocalAttachmentMigration(ctx, attachment); rollbackErr != nil {
			return errors.Wrapf(err, "failed to delete local file after database migration and rollback failed: %v", rollbackErr)
		}
		return describeLocalStorageError(err, "delete migrated local attachment file")
	}
	return nil
}

func (s *APIV1Service) reorganizeLocalAttachment(ctx context.Context, attachment *store.Attachment, targetReference string) error {
	sourcePath := resolveAttachmentPath(s.Profile.Data, attachment.Reference)
	input, err := os.Open(sourcePath)
	if err != nil {
		return describeLocalStorageError(err, "open source attachment")
	}
	targetReference, err = writeLocalAttachment(s.Profile.Data, targetReference, attachment.UID, input)
	_ = input.Close()
	if err != nil {
		return err
	}
	targetPath := resolveAttachmentPath(s.Profile.Data, targetReference)
	if err := s.Store.UpdateAttachment(ctx, &store.UpdateAttachment{ID: attachment.ID, Reference: &targetReference}); err != nil {
		_ = os.Remove(targetPath)
		return errors.Wrap(err, "failed to update attachment reference")
	}
	if err := s.Store.RemoveUnreferencedLocalFile(ctx, attachment.Reference); err != nil {
		if rollbackErr := s.Store.UpdateAttachment(ctx, &store.UpdateAttachment{ID: attachment.ID, Reference: &attachment.Reference}); rollbackErr != nil {
			return errors.Wrapf(err, "failed to remove previous file and roll back reference: %v", rollbackErr)
		}
		_ = os.Remove(targetPath)
		return err
	}
	return nil
}

func collisionReference(ref, uid string) string {
	ext := filepath.Ext(ref)
	return strings.TrimSuffix(ref, ext) + "_" + uid + ext
}

// Reserve each target atomically, even on concurrent uploads with the same timestamp.
func writeLocalAttachment(dir, ref, uid string, src io.Reader) (string, error) {
	ref = filepath.ToSlash(filepath.Clean(ref))
	if !filepath.IsAbs(ref) && !filepath.IsLocal(ref) {
		return "", errors.New("invalid attachment path")
	}
	if err := os.MkdirAll(filepath.Dir(resolveAttachmentPath(dir, ref)), 0755); err != nil {
		return "", describeLocalStorageError(err, "create target directory")
	}
	for _, candidate := range []string{ref, collisionReference(ref, uid)} {
		path := resolveAttachmentPath(dir, candidate)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", describeLocalStorageError(err, "create attachment file")
		}
		_, err = io.Copy(file, src)
		if err == nil {
			err = file.Sync()
		}
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
			return "", describeLocalStorageError(err, "write attachment file")
		}
		return candidate, nil
	}
	return "", errors.New("attachment destinations already exist")
}

func resolveAttachmentPath(dataDir, reference string) string {
	path := filepath.FromSlash(reference)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dataDir, path)
	}
	if absolutePath, err := filepath.Abs(path); err == nil {
		path = absolutePath
	}
	return filepath.Clean(path)
}

func sameAttachmentPath(dataDir, leftReference, rightReference string) bool {
	leftPath := resolveAttachmentPath(dataDir, leftReference)
	rightPath := resolveAttachmentPath(dataDir, rightReference)
	if leftPath == rightPath {
		return true
	}
	return os.PathSeparator == '\\' && strings.EqualFold(leftPath, rightPath)
}

func (s *APIV1Service) rollbackLocalAttachmentMigration(ctx context.Context, attachment *store.Attachment) error {
	emptyBlob := []byte{}
	localStorageType := storepb.AttachmentStorageType_LOCAL
	emptyPayload := &storepb.AttachmentPayload{}
	now := time.Now().Unix()
	return s.Store.UpdateAttachment(ctx, &store.UpdateAttachment{
		ID:          attachment.ID,
		UpdatedTs:   &now,
		Blob:        &emptyBlob,
		StorageType: &localStorageType,
		Reference:   &attachment.Reference,
		Payload:     emptyPayload,
	})
}

func describeLocalStorageError(err error, operation string) error {
	if os.IsPermission(err) {
		return errors.Wrap(err, operation+" failed because the server does not have permission to write the local storage path")
	}
	if errors.Is(err, syscall.ENOSPC) {
		return errors.Wrap(err, operation+" failed because the disk is full")
	}
	return errors.Wrap(err, operation+" failed")
}

// VacuumDatabase reclaims unused SQLite disk space after attachment migration.
func (s *APIV1Service) VacuumDatabase(ctx context.Context, _ *v1pb.VacuumDatabaseRequest) (*v1pb.VacuumDatabaseResponse, error) {
	s.migrationMu.Lock()
	defer s.migrationMu.Unlock()
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	if user.Role != store.RoleAdmin {
		return nil, status.Errorf(codes.PermissionDenied, "permission denied")
	}
	if err := s.compactDatabaseAfterAttachmentMigration(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to vacuum database: %v", err)
	}
	return &v1pb.VacuumDatabaseResponse{
		Message: "Database vacuumed successfully.",
	}, nil
}

func (s *APIV1Service) compactDatabaseAfterAttachmentMigration(ctx context.Context) error {
	if s.Profile.Driver != "sqlite" {
		return nil
	}
	db := s.Store.GetDriver().GetDB()
	// Temporarily reduce the connection pool to a single connection so that
	// VACUUM can acquire exclusive access and the subsequent WAL checkpoint
	// can truncate the file. Restore the original limits afterwards.
	origMax := db.Stats().MaxOpenConnections
	db.SetMaxOpenConns(1)
	defer db.SetMaxOpenConns(origMax)
	if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
		return errors.Wrap(err, "failed to vacuum sqlite database")
	}
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return errors.Wrap(err, "failed to truncate sqlite WAL")
	}
	return nil
}

func convertInstanceSettingFromStore(setting *storepb.InstanceSetting) *v1pb.InstanceSetting {
	instanceSetting := &v1pb.InstanceSetting{
		Name: fmt.Sprintf("instance/settings/%s", setting.Key.String()),
	}
	switch setting.Value.(type) {
	case *storepb.InstanceSetting_GeneralSetting:
		instanceSetting.Value = &v1pb.InstanceSetting_GeneralSetting_{
			GeneralSetting: convertInstanceGeneralSettingFromStore(setting.GetGeneralSetting()),
		}
	case *storepb.InstanceSetting_StorageSetting:
		instanceSetting.Value = &v1pb.InstanceSetting_StorageSetting_{
			StorageSetting: convertInstanceStorageSettingFromStore(setting.GetStorageSetting()),
		}
	case *storepb.InstanceSetting_MemoRelatedSetting:
		instanceSetting.Value = &v1pb.InstanceSetting_MemoRelatedSetting_{
			MemoRelatedSetting: convertInstanceMemoRelatedSettingFromStore(setting.GetMemoRelatedSetting()),
		}
	default:
		// Leave Value unset for unsupported setting variants.
	}
	return instanceSetting
}

func convertInstanceSettingToStore(setting *v1pb.InstanceSetting) *storepb.InstanceSetting {
	settingKeyString, _ := ExtractInstanceSettingKeyFromName(setting.Name)
	instanceSetting := &storepb.InstanceSetting{
		Key: storepb.InstanceSettingKey(storepb.InstanceSettingKey_value[settingKeyString]),
		Value: &storepb.InstanceSetting_GeneralSetting{
			GeneralSetting: convertInstanceGeneralSettingToStore(setting.GetGeneralSetting()),
		},
	}
	switch instanceSetting.Key {
	case storepb.InstanceSettingKey_GENERAL:
		instanceSetting.Value = &storepb.InstanceSetting_GeneralSetting{
			GeneralSetting: convertInstanceGeneralSettingToStore(setting.GetGeneralSetting()),
		}
	case storepb.InstanceSettingKey_STORAGE:
		instanceSetting.Value = &storepb.InstanceSetting_StorageSetting{
			StorageSetting: convertInstanceStorageSettingToStore(setting.GetStorageSetting()),
		}
	case storepb.InstanceSettingKey_MEMO_RELATED:
		instanceSetting.Value = &storepb.InstanceSetting_MemoRelatedSetting{
			MemoRelatedSetting: convertInstanceMemoRelatedSettingToStore(setting.GetMemoRelatedSetting()),
		}
	default:
		// Keep the default GeneralSetting value
	}
	return instanceSetting
}

func convertInstanceGeneralSettingFromStore(setting *storepb.InstanceGeneralSetting) *v1pb.InstanceSetting_GeneralSetting {
	if setting == nil {
		return nil
	}

	generalSetting := &v1pb.InstanceSetting_GeneralSetting{
		DisallowUserRegistration: setting.DisallowUserRegistration,
		DisallowPasswordAuth:     setting.DisallowPasswordAuth,
		AdditionalScript:         setting.AdditionalScript,
		AdditionalStyle:          setting.AdditionalStyle,
		WeekStartDayOffset:       setting.WeekStartDayOffset,
		DisallowChangeUsername:   setting.DisallowChangeUsername,
		DisallowChangeNickname:   setting.DisallowChangeNickname,
	}
	if setting.CustomProfile != nil {
		generalSetting.CustomProfile = &v1pb.InstanceSetting_GeneralSetting_CustomProfile{
			Title:       setting.CustomProfile.Title,
			Description: setting.CustomProfile.Description,
			LogoUrl:     setting.CustomProfile.LogoUrl,
		}
	}
	return generalSetting
}

func convertInstanceGeneralSettingToStore(setting *v1pb.InstanceSetting_GeneralSetting) *storepb.InstanceGeneralSetting {
	if setting == nil {
		return nil
	}
	generalSetting := &storepb.InstanceGeneralSetting{
		DisallowUserRegistration: setting.DisallowUserRegistration,
		DisallowPasswordAuth:     setting.DisallowPasswordAuth,
		AdditionalScript:         setting.AdditionalScript,
		AdditionalStyle:          setting.AdditionalStyle,
		WeekStartDayOffset:       setting.WeekStartDayOffset,
		DisallowChangeUsername:   setting.DisallowChangeUsername,
		DisallowChangeNickname:   setting.DisallowChangeNickname,
	}
	if setting.CustomProfile != nil {
		generalSetting.CustomProfile = &storepb.InstanceCustomProfile{
			Title:       setting.CustomProfile.Title,
			Description: setting.CustomProfile.Description,
			LogoUrl:     setting.CustomProfile.LogoUrl,
		}
	}
	return generalSetting
}

func convertInstanceStorageSettingFromStore(settingpb *storepb.InstanceStorageSetting) *v1pb.InstanceSetting_StorageSetting {
	if settingpb == nil {
		return nil
	}
	setting := &v1pb.InstanceSetting_StorageSetting{
		StorageType:       v1pb.InstanceSetting_StorageSetting_StorageType(settingpb.StorageType),
		FilepathTemplate:  settingpb.FilepathTemplate,
		UploadSizeLimitMb: settingpb.UploadSizeLimitMb,
	}
	if settingpb.S3Config != nil {
		setting.S3Config = &v1pb.InstanceSetting_StorageSetting_S3Config{
			AccessKeyId:        settingpb.S3Config.AccessKeyId,
			HasAccessKeySecret: settingpb.S3Config.AccessKeySecret != "",
			Endpoint:           settingpb.S3Config.Endpoint,
			Region:             settingpb.S3Config.Region,
			Bucket:             settingpb.S3Config.Bucket,
			UsePathStyle:       settingpb.S3Config.UsePathStyle,
		}
	}
	return setting
}

func convertInstanceStorageSettingToStore(setting *v1pb.InstanceSetting_StorageSetting) *storepb.InstanceStorageSetting {
	if setting == nil {
		return nil
	}
	settingpb := &storepb.InstanceStorageSetting{
		StorageType:       storepb.InstanceStorageSetting_StorageType(setting.StorageType),
		FilepathTemplate:  setting.FilepathTemplate,
		UploadSizeLimitMb: setting.UploadSizeLimitMb,
	}
	if setting.S3Config != nil {
		settingpb.S3Config = &storepb.StorageS3Config{
			AccessKeyId:     setting.S3Config.AccessKeyId,
			AccessKeySecret: setting.S3Config.AccessKeySecret,
			Endpoint:        setting.S3Config.Endpoint,
			Region:          setting.S3Config.Region,
			Bucket:          setting.S3Config.Bucket,
			UsePathStyle:    setting.S3Config.UsePathStyle,
		}
	}
	return settingpb
}

func convertInstanceMemoRelatedSettingFromStore(setting *storepb.InstanceMemoRelatedSetting) *v1pb.InstanceSetting_MemoRelatedSetting {
	if setting == nil {
		return nil
	}
	memoRelatedSetting := &v1pb.InstanceSetting_MemoRelatedSetting{
		DisallowPublicVisibility: setting.DisallowPublicVisibility,
		DisplayWithUpdateTime:    setting.DisplayWithUpdateTime,
		ContentLengthLimit:       setting.ContentLengthLimit,
		EnableDoubleClickEdit:    setting.EnableDoubleClickEdit,
		Reactions:                setting.Reactions,
	}
	if setting.MapSetting != nil {
		memoRelatedSetting.MapSetting = &v1pb.InstanceSetting_MemoRelatedSetting_MapSetting{
			Provider:           v1pb.InstanceSetting_MemoRelatedSetting_MapSetting_MapProvider(setting.MapSetting.Provider),
			HasAmapApiKey:      setting.MapSetting.AmapApiKey != "",
			HasAmapSecurityKey: setting.MapSetting.AmapSecurityKey != "",
		}
	}
	return memoRelatedSetting
}

func convertInstanceMemoRelatedSettingToStore(setting *v1pb.InstanceSetting_MemoRelatedSetting) *storepb.InstanceMemoRelatedSetting {
	if setting == nil {
		return nil
	}
	memoRelatedSetting := &storepb.InstanceMemoRelatedSetting{
		DisallowPublicVisibility: setting.DisallowPublicVisibility,
		DisplayWithUpdateTime:    setting.DisplayWithUpdateTime,
		ContentLengthLimit:       setting.ContentLengthLimit,
		EnableDoubleClickEdit:    setting.EnableDoubleClickEdit,
		Reactions:                setting.Reactions,
	}
	if setting.MapSetting != nil {
		memoRelatedSetting.MapSetting = &storepb.InstanceMapSetting{
			Provider:        storepb.MapProvider(setting.MapSetting.Provider),
			AmapApiKey:      setting.MapSetting.AmapApiKey,
			AmapSecurityKey: setting.MapSetting.AmapSecurityKey,
		}
	}
	return memoRelatedSetting
}

func (s *APIV1Service) GetInstanceAdmin(ctx context.Context) (*v1pb.User, error) {
	adminUserType := store.RoleAdmin
	user, err := s.Store.GetUser(ctx, &store.FindUser{
		Role: &adminUserType,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to find admin")
	}
	if user == nil {
		return nil, nil
	}

	admin := convertUserFromStore(user)
	admin.Email = ""
	return admin, nil
}
