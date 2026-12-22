package docprep

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yasyf/cc-present/internal/assets"
	"github.com/yasyf/cc-present/internal/doc"
)

// Uploader stores a local media file of kind and returns its rewritten asset reference.
type Uploader func(path string, kind doc.AssetKind) (string, error)

// ResolvePath returns path cleaned, joining it onto cwd when path is relative.
func ResolvePath(cwd, path string) string {
	if path == "" {
		return filepath.Clean(cwd)
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if cwd == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(cwd, path)
}

func isLocalSrc(src string) bool {
	return !strings.HasPrefix(src, "https://") &&
		!strings.HasPrefix(src, "http://") &&
		!strings.HasPrefix(src, "asset:") &&
		!strings.HasPrefix(src, "data:")
}

func assetSpec(kind doc.AssetKind) (label, prefix string, limit int64) {
	if kind == doc.AssetVideo {
		return "video", "video/", assets.MaxVideoBytes
	}
	return "image", "image/", assets.MaxBytes
}

func openMediaFile(path string, kind doc.AssetKind) (*os.File, int64, error) {
	label, prefix, limit := assetSpec(kind)
	//nolint:gosec // G304: reading the local media the document references is the inliner's purpose.
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, fmt.Errorf("%s %q not found", label, path)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read %s %q: %w", label, path, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("stat %s %q: %w", label, path, err)
	}
	if info.Size() > limit {
		_ = f.Close()
		return nil, 0, fmt.Errorf("%s %q is %d bytes, exceeds %d", label, path, info.Size(), limit)
	}
	var head [512]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		_ = f.Close()
		return nil, 0, fmt.Errorf("read %s %q: %w", label, path, err)
	}
	if ct := assets.Sniff(head[:n]); !strings.HasPrefix(ct, prefix) {
		_ = f.Close()
		article := "an image"
		if kind == doc.AssetVideo {
			article = "a video"
		}
		return nil, 0, fmt.Errorf("%s %q sniffs as %s, not %s", label, path, ct, article)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("seek %s %q: %w", label, path, err)
	}
	return f, limit, nil
}

// HTTPUploader returns an Uploader that posts local media files to the daemon's
// HTTP asset endpoint on port.
func HTTPUploader(port int) Uploader {
	return HTTPUploaderIn(port, "")
}

// HTTPUploaderIn returns an Uploader that resolves relative paths against cwd
// and posts them to the daemon's HTTP asset endpoint on port.
func HTTPUploaderIn(port int, cwd string) Uploader {
	return func(path string, kind doc.AssetKind) (string, error) {
		f, _, err := openMediaFile(ResolvePath(cwd, path), kind)
		if err != nil {
			return "", err
		}
		defer func() { _ = f.Close() }()
		sha, err := postAssetReader(port, f, "application/octet-stream")
		if err != nil {
			return "", fmt.Errorf("upload %q: %w", path, err)
		}
		return "asset:" + sha, nil
	}
}

// StoreUploaderIn returns an Uploader that resolves relative paths against cwd
// and writes them directly into ast.
func StoreUploaderIn(ast *assets.Store, cwd string) Uploader {
	return func(path string, kind doc.AssetKind) (string, error) {
		f, _, err := openMediaFile(ResolvePath(cwd, path), kind)
		if err != nil {
			return "", err
		}
		defer func() { _ = f.Close() }()
		sha, err := ast.PutReader(f)
		if err != nil {
			return "", fmt.Errorf("store %q: %w", path, err)
		}
		return "asset:" + sha, nil
	}
}

func postAsset(port int, b []byte, contentType string) (string, error) {
	return postAssetReader(port, bytes.NewReader(b), contentType)
}

func postAssetReader(port int, body io.Reader, contentType string) (string, error) {
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/assets", port), contentType, body)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Sha string `json:"sha"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Sha, nil
}

// LocalUploader validates a local media file and returns its content-addressed
// asset reference without uploading it.
func LocalUploader(path string, kind doc.AssetKind) (string, error) {
	f, limit, err := openMediaFile(path, kind)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, limit+1))
	if err != nil {
		return "", fmt.Errorf("read %q: %w", path, err)
	}
	if n > limit {
		label, _, _ := assetSpec(kind)
		return "", fmt.Errorf("%s %q exceeds %d bytes", label, path, limit)
	}
	return "asset:" + hex.EncodeToString(h.Sum(nil)), nil
}

// InlineImages rewrites every local media src in blocks through up.
func InlineImages(blocks []doc.Block, up Uploader) error {
	for _, b := range blocks {
		if err := doc.RewriteAssetSrcs(b, func(src string, kind doc.AssetKind) (string, error) {
			if !isLocalSrc(src) {
				return src, nil
			}
			return up(src, kind)
		}); err != nil {
			return err
		}
	}
	return nil
}

// ValidateLocalMedia checks every local media src in blocks with LocalUploader
// without modifying the blocks.
func ValidateLocalMedia(blocks []doc.Block) error {
	var errs []error
	for _, b := range blocks {
		_ = doc.RewriteAssetSrcs(b, func(src string, kind doc.AssetKind) (string, error) {
			if !isLocalSrc(src) {
				return src, nil
			}
			if _, err := LocalUploader(src, kind); err != nil {
				errs = append(errs, err)
			}
			return src, nil
		})
	}
	return errors.Join(errs...)
}
