package fileserver

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// Remote objects and database blobs need a seekable file. Local originals never need a copy.
const maxStagedVideoSize = 128 << 20

func (s *FileServerService) videoPoster(ctx context.Context, a *store.Attachment) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if a.StorageType != storepb.AttachmentStorageType_LOCAL && a.Size > maxStagedVideoSize {
		return nil, errors.New("video exceeds staging limit")
	}
	reader, err := s.getAttachmentReader(ctx, a)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	file, ok := reader.(*os.File)
	if !ok {
		file, err = os.CreateTemp("", "memos-poster-*")
		if err != nil {
			return nil, errors.Wrap(err, "stage video")
		}
		defer os.Remove(file.Name())
		defer file.Close()
		n, err := io.Copy(file, io.LimitReader(reader, maxStagedVideoSize+1))
		if err != nil || n > maxStagedVideoSize {
			return nil, errors.New("cannot stage video within size limit")
		}
	}
	return extractPoster(ctx, file)
}

func extractPoster(ctx context.Context, file *os.File) ([]byte, error) {
	// Use an already authorized, seekable descriptor. Do not let a demuxer
	// fetch URLs or open other files referenced by an uploaded video.
	for _, offset := range []string{"0.6", "0"} {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, errors.Wrap(err, "seek video")
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error",
			"-protocol_whitelist", "fd", "-max_pixels", "36000000", "-threads", "1", "-filter_threads", "1",
			"-ss", offset, "-i", "fd:", "-map", "0:V:0", "-an", "-sn", "-dn",
			"-vf", "scale=w='min(600,iw)':h='min(600,ih)':force_original_aspect_ratio=decrease,thumbnail=12",
			"-frames:v", "1", "-threads", "1", "-q:v", "4", "-pix_fmt", "yuvj420p", "-c:v", "mjpeg", "-f", "image2pipe", "pipe:1")
		cmd.Stdin = file
		data, err := cmd.Output()
		if len(data) == 0 && offset != "0" && ctx.Err() == nil {
			// Seeking beyond a short clip may produce no output or an encoder error.
			continue
		}
		if err != nil {
			return nil, errors.Wrap(err, "extract video poster")
		}
		if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
			return nil, errors.Wrap(err, "invalid video poster")
		}
		return data, nil
	}
	return nil, errors.New("no video frame available")
}
