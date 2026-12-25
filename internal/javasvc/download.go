package javasvc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"power-mine/internal/domain"
)

var (
	errDownloadIdle    = errors.New("Java download stalled")
	errRestartDownload = errors.New("Java archive must be downloaded from the beginning")
)

func (s *Service) ensureArchive(ctx context.Context, path string, asset temurinPackage, emit ProgressFunc) error {
	if ok, err := validArchive(path, asset); err != nil {
		return err
	} else if ok {
		emit(domain.JavaInstallProgress{Stage: "download", Message: "Using cached Java archive",
			Current: asset.Size, Total: asset.Size, Percent: 82})
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	// The package name includes the Temurin release. Never expose a partial
	// download to the extractor, even if the launcher exits mid-transfer.
	part := path + ".part"
	var offset int64
	if info, err := os.Lstat(part); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid Java partial archive %q", part)
		}
		offset = info.Size()
		if offset >= asset.Size {
			if offset == asset.Size {
				if valid, err := validArchive(part, asset); err != nil {
					return err
				} else if valid {
					return os.Rename(part, path)
				}
			}
			if err := os.Remove(part); err != nil {
				return err
			}
			offset = 0
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := s.downloadArchive(ctx, part, asset, offset, emit); err != nil {
		if errors.Is(err, errRestartDownload) {
			if removeErr := os.Remove(part); removeErr != nil && !os.IsNotExist(removeErr) {
				return removeErr
			}
		}
		return err
	}
	// Verify the entire file, including bytes inherited from an earlier process.
	if valid, err := validArchive(part, asset); err != nil {
		return err
	} else if !valid {
		if err := os.Remove(part); err != nil {
			return err
		}
		return fmt.Errorf("%w: size or SHA-256 mismatch", errRestartDownload)
	}
	return os.Rename(part, path)
}

func (s *Service) downloadArchive(parent context.Context, part string, asset temurinPackage, offset int64, emit ProgressFunc) (err error) {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.Link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Power-Mine-Launcher/0.1")
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	// Bound connection setup and idle reads, not the total transfer time.
	timer := time.AfterFunc(s.idleTimeout, func() { cancel(errDownloadIdle) })
	defer func() {
		timer.Stop()
		if errors.Is(context.Cause(ctx), errDownloadIdle) {
			err = fmt.Errorf("%w: no data for %s", errDownloadIdle, s.idleTimeout)
		}
	}()
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	timer.Reset(s.idleTimeout)

	switch resp.StatusCode {
	case http.StatusOK:
		// The server ignored Range. Replace the old prefix instead of appending.
		offset = 0
	case http.StatusPartialContent:
		want := fmt.Sprintf("bytes %d-%d/%d", offset, asset.Size-1, asset.Size)
		if offset == 0 || resp.Header.Get("Content-Range") != want {
			return fmt.Errorf("%w: unexpected Content-Range %q", errRestartDownload, resp.Header.Get("Content-Range"))
		}
	case http.StatusRequestedRangeNotSatisfiable:
		if offset > 0 {
			return fmt.Errorf("%w: server rejected byte range", errRestartDownload)
		}
		fallthrough
	default:
		return javaHTTPError{"Java package download", resp.StatusCode}
	}

	flags := os.O_WRONLY | os.O_CREATE
	message := "Downloading Java runtime"
	if offset == 0 {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_APPEND
		message = "Resuming Java runtime download"
	}
	file, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	lastPercent := -1
	reader := &progressReader{
		reader:  io.LimitReader(resp.Body, asset.Size-offset+1),
		total:   asset.Size,
		current: offset,
		onProgress: func(current, total int64) {
			timer.Reset(s.idleTimeout)
			percent := scaledPercent(current, total, 10, 72)
			if percent != lastPercent {
				lastPercent = percent
				emit(domain.JavaInstallProgress{Stage: "download", Message: message,
					Current: current, Total: total, Percent: percent})
			}
		},
	}
	reader.onProgress(offset, asset.Size)
	written, err := io.Copy(file, reader)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if written+offset < asset.Size {
		return io.ErrUnexpectedEOF
	}
	return nil
}
