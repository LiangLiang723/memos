package memoexport

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/pkg/errors"
)

const (
	// maxEntries bounds the central directory a reader is willing to walk.
	maxEntries = 100_000
	// maxManifestBytes bounds manifest.json.
	maxManifestBytes = 1 << 20
	// maxRecordBytes bounds one memo record.
	maxRecordBytes = 4 << 20
	// maxContentBytes bounds one memo content file. Instances enforce their
	// own, smaller content length limit on import.
	maxContentBytes  = 8 << 20
	maxMetadataBytes = 64 << 20
	maxExpandedBytes = 16 << 30
	// maxExpansionRatio bounds the total declared uncompressed size relative
	// to the container, with maxExpansionSlack of headroom for tiny archives.
	// Memo text deflates around ten to one and media hardly at all, so a
	// container that claims to expand further is a decompression bomb.
	maxExpansionRatio = 64
	maxExpansionSlack = 64 << 20
)

// File is a validated, opened Memos export file. Memos are ordered so that a
// parent precedes its comments, then by createTime, then by UID.
type File struct {
	Manifest *Manifest
	Memos    []*Memo
	// Warnings lists every soft deviation the reader corrected.
	Warnings []Warning

	entries map[string]*zip.File
}

// Read validates the container and loads every memo record. It fails on the
// first hard violation without returning a partial archive.
func Read(r io.ReaderAt, size int64) (*File, error) {
	return parseContainer(r, size, "")
}

// ErrAccountMismatch indicates a missing or different archive owner.
var ErrAccountMismatch = errors.New("archive account mismatch")

// WorkspaceAccountPath returns the stored member ZIP path in a workspace export.
func WorkspaceAccountPath(username string) string {
	return "accounts/" + SafeFilename("member-"+username) + ".zip"
}

// ReadAccount accepts a single-user ZIP or selects one user from a workspace
// export. A member file cannot contain another workspace export.
func ReadAccount(r io.ReaderAt, size int64, username string) (*File, error) {
	if username == "" {
		return nil, errors.New("missing import account")
	}
	archive, err := parseContainer(r, size, username)
	if err != nil {
		return nil, err
	}
	scope := archive.Manifest.Scope
	if scope.Kind != ScopeKindUser || scope.User == nil || scope.User.Username != username {
		return nil, ErrAccountMismatch
	}
	return archive, nil
}

func parseContainer(r io.ReaderAt, size int64, username string) (*File, error) {
	reader, err := zip.NewReader(r, size)
	if err != nil {
		return nil, errors.Wrap(err, "not a ZIP file")
	}
	if len(reader.File) > maxEntries {
		return nil, errors.Errorf("archive has more than %d entries", maxEntries)
	}
	archive := &File{entries: make(map[string]*zip.File, len(reader.File))}
	var totalCompressed, totalUncompressed, metadata uint64
	for _, file := range reader.File {
		if strings.HasSuffix(file.Name, "/") && file.UncompressedSize64 == 0 {
			if err := ValidateEntryName(strings.TrimSuffix(file.Name, "/")); err != nil {
				return nil, err
			}
			continue
		}
		if !file.Mode().IsRegular() || file.UncompressedSize64 > maxExpandedBytes-totalUncompressed ||
			file.CompressedSize64 > uint64(size)-totalCompressed {
			return nil, errors.New("invalid ZIP entry or archive too large")
		}
		if strings.HasPrefix(file.Name, MemosDir) {
			metadata += file.UncompressedSize64
			if metadata > maxMetadataBytes {
				return nil, errors.New("memo metadata and text exceed 64 MiB")
			}
		}
		totalCompressed += file.CompressedSize64
		totalUncompressed += file.UncompressedSize64
		if totalUncompressed > maxExpansionRatio*totalCompressed+maxExpansionSlack {
			return nil, errors.Errorf("archive declares %d uncompressed bytes for %d compressed bytes", totalUncompressed, totalCompressed)
		}
		if err := ValidateEntryName(file.Name); err != nil {
			return nil, err
		}
		if file.Method != zip.Store && file.Method != zip.Deflate {
			return nil, errors.Errorf("entry %q uses unsupported compression method %d", file.Name, file.Method)
		}
		if file.Flags&0x1 != 0 {
			return nil, errors.Errorf("entry %q is encrypted", file.Name)
		}
		if _, dup := archive.entries[file.Name]; dup {
			return nil, errors.Errorf("duplicate entry %q", file.Name)
		}
		archive.entries[file.Name] = file
	}

	if username != "" && archive.entries[ManifestEntry] == nil {
		for path, entry := range archive.entries {
			if !strings.HasPrefix(path, "accounts/member-") || !strings.HasSuffix(path, ".zip") || strings.Count(path, "/") != 1 ||
				entry.Method != zip.Store || entry.CompressedSize64 != entry.UncompressedSize64 {
				return nil, errors.New("invalid workspace member archive")
			}
		}
		member := archive.entries[WorkspaceAccountPath(username)]
		if member == nil {
			return nil, ErrAccountMismatch
		}
		// The outer validation bounds sizes. Only the requested user's ZIP is
		// parsed, directly from the upload, with the usual inner archive limits.
		offset, err := member.DataOffset()
		length := int64(member.UncompressedSize64)
		if err != nil || offset < 0 || offset > size-length {
			return nil, errors.New("invalid workspace member offset")
		}
		return Read(io.NewSectionReader(r, offset, length), length)
	}
	manifest, err := archive.readManifest()
	if err != nil {
		return nil, err
	}
	archive.Manifest = manifest
	if err := archive.readMemos(); err != nil {
		return nil, err
	}
	return archive, nil
}

// Content returns the exact bytes of a memo's content file.
func (a *File) Content(memo *Memo) ([]byte, error) {
	return a.readEntry(memo.ContentPath, maxContentBytes)
}

// CopyAttachment streams verified attachment bytes into a private destination.
// Discard the destination on error, as digest verification consumes the input.
func (a *File) CopyAttachment(w io.Writer, attachment *Attachment) error {
	f, ok := a.entries[attachment.Path]
	if !ok || attachment.Size < 0 || f.UncompressedSize64 != uint64(attachment.Size) {
		return errors.New("attachment is missing or has the wrong size")
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	hash := sha256.New()
	count, err := io.Copy(io.MultiWriter(w, hash), io.LimitReader(r, attachment.Size+1))
	if err != nil {
		return err
	}
	if count != attachment.Size || hex.EncodeToString(hash.Sum(nil)) != attachment.SHA256 {
		return errors.New("attachment SHA-256 digest does not match the record")
	}
	return nil
}

func (a *File) readManifest() (*Manifest, error) {
	if _, ok := a.entries[ManifestEntry]; !ok {
		return nil, errors.Errorf("%s is missing", ManifestEntry)
	}
	content, err := a.readEntry(ManifestEntry, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	manifest := &Manifest{}
	if err := json.Unmarshal(content, manifest); err != nil {
		return nil, errors.Wrapf(err, "%s is not valid JSON", ManifestEntry)
	}
	if err := validateManifest(manifest); err != nil {
		return nil, errors.Wrap(err, "invalid manifest")
	}
	return manifest, nil
}

func (a *File) readMemos() error {
	records := make(map[string]*Memo)
	contents := make(map[string]struct{})
	names := slices.Sorted(maps.Keys(a.entries))
	for _, name := range names {
		rest, ok := strings.CutPrefix(name, MemosDir)
		if !ok || strings.Contains(rest, "/") {
			// Nested entries under memos/ are reserved for later versions.
			continue
		}
		if uid, isContent := strings.CutSuffix(rest, ".md"); isContent {
			contents[uid] = struct{}{}
			continue
		}
		uid, isRecord := strings.CutSuffix(rest, ".json")
		if !isRecord {
			continue
		}
		content, err := a.readEntry(name, maxRecordBytes)
		if err != nil {
			return err
		}
		memo := &Memo{}
		if err := json.Unmarshal(content, memo); err != nil {
			return errors.Wrapf(err, "%s is not valid JSON", name)
		}
		if memo.UID != uid {
			return errors.Errorf("%s: uid %q does not match the file name", name, memo.UID)
		}
		warnings, err := validateMemo(memo)
		if err != nil {
			return err
		}
		a.Warnings = append(a.Warnings, warnings...)
		if _, ok := a.entries[memo.ContentPath]; !ok {
			return errors.Errorf("memo %s: content entry %q is missing", memo.UID, memo.ContentPath)
		}
		for _, attachment := range memo.Attachments {
			if _, ok := a.entries[attachment.Path]; attachment.Path != "" && !ok {
				return errors.Errorf("memo %s: attachment entry %q is missing", memo.UID, attachment.Path)
			}
		}
		records[memo.UID] = memo
	}
	for uid := range contents {
		if _, ok := records[uid]; !ok {
			return errors.Errorf("%s has no memo record", ContentPath(uid))
		}
	}
	if a.Manifest.Counts != nil && a.Manifest.Counts.Memos != len(records) {
		a.Warnings = append(a.Warnings, Warning{Message: fmt.Sprintf("manifest counts %d memos but the archive holds %d", a.Manifest.Counts.Memos, len(records))})
	}
	a.Memos = orderMemos(records)
	return nil
}

// orderMemos returns records with every parent ahead of its comments, then by
// createTime, then by UID. A parent that is not in the archive, or a cycle,
// leaves the record where the time order put it.
func orderMemos(records map[string]*Memo) []*Memo {
	createTimes := make(map[string]int64, len(records))
	memos := make([]*Memo, 0, len(records))
	for _, memo := range records {
		// validateMemo already accepted the timestamp.
		createTimes[memo.UID], _ = ParseTime(memo.CreateTime)
		memos = append(memos, memo)
	}
	slices.SortFunc(memos, func(a, b *Memo) int {
		return cmp.Or(cmp.Compare(createTimes[a.UID], createTimes[b.UID]), strings.Compare(a.UID, b.UID))
	})

	ordered := make([]*Memo, 0, len(memos))
	placed := make(map[string]struct{}, len(memos))
	visiting := make(map[string]struct{})
	var place func(memo *Memo)
	place = func(memo *Memo) {
		if _, done := placed[memo.UID]; done {
			return
		}
		if _, cycle := visiting[memo.UID]; cycle {
			return
		}
		visiting[memo.UID] = struct{}{}
		if parent, ok := records[memo.Parent]; ok {
			place(parent)
		}
		delete(visiting, memo.UID)
		placed[memo.UID] = struct{}{}
		ordered = append(ordered, memo)
	}
	for _, memo := range memos {
		place(memo)
	}
	return ordered
}

func (a *File) readEntry(name string, limit int64) ([]byte, error) {
	file, ok := a.entries[name]
	if !ok {
		return nil, errors.Errorf("entry %q is missing", name)
	}
	if file.UncompressedSize64 > uint64(limit) {
		return nil, errors.Errorf("entry %q is larger than %d bytes", name, limit)
	}
	reader, err := file.Open()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to open entry %q", name)
	}
	defer reader.Close()
	var buffer bytes.Buffer
	buffer.Grow(int(file.UncompressedSize64))
	// The central directory size is untrusted; stop one byte past the limit.
	n, err := io.Copy(&buffer, io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read entry %q", name)
	}
	if n > limit {
		return nil, errors.Errorf("entry %q is larger than %d bytes", name, limit)
	}
	return buffer.Bytes(), nil
}
