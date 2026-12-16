// Package assets is cc-present's content-addressed store for images, videos,
// and reference snippets. A pushed image or video whose src is a local file is
// uploaded here and referenced as asset:<sha256>; a resolved code, record, or
// commit reference stores its hover snippet here and links it by sha — so the
// event log and its SSE replay stay small while the browser fetches the bytes
// by hash.
package assets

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
	"regexp"
	"strings"
	"time"
)

// MaxBytes caps a single stored image or snippet asset.
const MaxBytes = 5 << 20

// MaxVideoBytes caps a single stored video asset.
const MaxVideoBytes = 50 << 20

var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrNotFound reports a missing or malformed asset.
var ErrNotFound = errors.New("asset not found")

// ErrTooLarge reports an asset that exceeds its size cap.
var ErrTooLarge = errors.New("asset exceeds size limit")

// ErrUnsupported reports bytes that are not an image, video, or Snippet.
var ErrUnsupported = errors.New("asset is not an image, video, or snippet")

// Sniff returns the detected MIME type for header, recognizing ISO BMFF MP4
// and QuickTime video containers beyond http.DetectContentType.
func Sniff(header []byte) string {
	ct := http.DetectContentType(header)
	if strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "video/") {
		return ct
	}
	if vct := sniffISOBMFFVideo(header); vct != "" {
		return vct
	}
	return ct
}

func sniffISOBMFFVideo(b []byte) string {
	if len(b) < 12 || !bytes.Equal(b[4:8], []byte("ftyp")) || b[0] != 0 || b[1] != 0 {
		return ""
	}
	size := int(b[2])<<8 | int(b[3])
	if size < 12 || size%4 != 0 || size > len(b) {
		return ""
	}
	switch string(b[8:12]) {
	case "mif1", "msf1", "heic", "heix", "hevc", "hevx", "avif", "avis":
		return ""
	case "qt  ":
		return "video/quicktime"
	}
	for off := 8; off < size; off += 4 {
		if off == 12 {
			continue
		}
		switch string(b[off : off+4]) {
		case "qt  ":
			return "video/quicktime"
		case "isom", "iso2", "iso5", "iso6", "avc1", "mp41", "mp42", "M4V ", "M4VH", "M4VP", "f4v ", "dash":
			return "video/mp4"
		}
	}
	return ""
}

// SnippetType is the content type a stored Snippet is served under.
const SnippetType = "application/json"

// Snippet is a resolved reference's hover payload: a code excerpt (kind code),
// a cc-notes record (kind record), or a commit (kind commit).
type Snippet struct {
	Kind      string   `json:"kind"`
	Label     string   `json:"label"`
	Title     string   `json:"title,omitempty"`
	URL       string   `json:"url,omitempty"`
	Path      string   `json:"path,omitempty"`
	Sha       string   `json:"sha,omitempty"`
	Lang      string   `json:"lang,omitempty"`
	Highlight string   `json:"highlight,omitempty"`
	Chunks    []Chunk  `json:"chunks,omitempty"`
	Body      string   `json:"body,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Author    string   `json:"author,omitempty"`
	Date      string   `json:"date,omitempty"`
}

// Chunk is a contiguous run of source lines starting at line Start.
type Chunk struct {
	Start int    `json:"start"`
	Code  string `json:"code"`
}

var snippetKinds = map[string]bool{"code": true, "record": true, "commit": true}

func isSnippet(b []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var s Snippet
	if dec.Decode(&s) != nil || !errors.Is(dec.Decode(new(json.RawMessage)), io.EOF) {
		return false
	}
	return snippetKinds[s.Kind] && s.Label != ""
}

// Store is a content-addressed blob store under a directory: each asset is a
// file named by the lowercase hex sha256 of its bytes.
type Store struct{ dir string }

// New returns a Store rooted at dir without touching the filesystem.
func New(dir string) *Store { return &Store{dir: dir} }

// Prepare creates the store directory before the daemon begins serving.
func (s *Store) Prepare() error {
	dir := s.dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create asset dir: %w", err)
	}
	return nil
}

// SHA is the content address (lowercase hex sha256) of b.
func SHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Valid reports whether sha is a well-formed content address (64 lowercase hex).
func Valid(sha string) bool { return shaPattern.MatchString(sha) }

// Put stores b and returns its sha256, rejecting bytes that are not an image,
// video, or Snippet. Storing is idempotent and refreshes the file's mtime.
func (s *Store) Put(b []byte) (string, error) {
	return s.PutReader(bytes.NewReader(b))
}

// PutReader streams an asset from r into the store and returns its sha256,
// enforcing MaxVideoBytes for videos and MaxBytes for images and snippets.
func (s *Store) PutReader(r io.Reader) (string, error) {
	var head [512]byte
	n, err := io.ReadFull(r, head[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("read asset header: %w", err)
	}
	prefix := head[:n]
	ct := Sniff(prefix)
	isVideo := strings.HasPrefix(ct, "video/")
	isImage := strings.HasPrefix(ct, "image/")
	if !isImage && !isVideo {
		rest, err := io.ReadAll(io.LimitReader(r, int64(MaxBytes-len(prefix))+1))
		if err != nil {
			return "", fmt.Errorf("read asset: %w", err)
		}
		b := make([]byte, len(prefix)+len(rest))
		copy(b, prefix)
		copy(b[len(prefix):], rest)
		if len(b) > MaxBytes {
			return "", fmt.Errorf("%w: %d bytes, exceeds %d", ErrTooLarge, len(b), MaxBytes)
		}
		if !isSnippet(b) {
			return "", fmt.Errorf("%w: detected %s", ErrUnsupported, ct)
		}
		return s.writeBytes(b)
	}
	limit := int64(MaxBytes)
	if isVideo {
		limit = MaxVideoBytes
	}
	return s.streamToStore(prefix, r, limit)
}

func (s *Store) writeBytes(b []byte) (string, error) {
	sha := SHA(b)
	path := filepath.Join(s.dir, sha)
	if _, err := os.Stat(path); err == nil {
		if err := touchAsset(path, sha); err != nil {
			return "", err
		}
		return sha, nil
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return "", fmt.Errorf("write asset %s: %w", sha, err)
	}
	return sha, nil
}

func (s *Store) streamToStore(prefix []byte, r io.Reader, limit int64) (string, error) {
	tmp, err := os.CreateTemp(s.dir, ".put-*")
	if err != nil {
		return "", fmt.Errorf("create temp asset: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	mw := io.MultiWriter(tmp, h)
	if _, err := mw.Write(prefix); err != nil {
		return "", fmt.Errorf("write temp asset: %w", err)
	}
	copied, err := io.Copy(mw, io.LimitReader(r, limit-int64(len(prefix))+1))
	if err != nil {
		return "", fmt.Errorf("stream asset: %w", err)
	}
	if int64(len(prefix))+copied > limit {
		return "", fmt.Errorf("%w: exceeds %d bytes", ErrTooLarge, limit)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp asset: %w", err)
	}

	sha := hex.EncodeToString(h.Sum(nil))
	dst := filepath.Join(s.dir, sha)
	if _, err := os.Stat(dst); err == nil {
		if err := touchAsset(dst, sha); err != nil {
			return "", err
		}
		return sha, nil
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return "", fmt.Errorf("commit asset %s: %w", sha, err)
	}
	committed = true
	return sha, nil
}

func touchAsset(path, sha string) error {
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		return fmt.Errorf("refresh asset %s mtime: %w", sha, err)
	}
	return nil
}

// Open returns a seekable handle to a stored asset and its detected content
// type: the detected image or video type, or SnippetType for a snippet.
func (s *Store) Open(sha string) (*os.File, string, error) {
	if !shaPattern.MatchString(sha) {
		return nil, "", ErrNotFound
	}
	//nolint:gosec // G304: sha is validated to 64 lowercase hex above, so no user-controlled path element reaches the join.
	f, err := os.Open(filepath.Join(s.dir, sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("open asset %s: %w", sha, err)
	}
	var head [512]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		_ = f.Close()
		return nil, "", fmt.Errorf("read asset %s: %w", sha, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, "", fmt.Errorf("seek asset %s: %w", sha, err)
	}
	ct := Sniff(head[:n])
	if !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") {
		ct = SnippetType
	}
	return f, ct, nil
}

// Get returns a stored asset's bytes and content type: the detected image or
// video type, or SnippetType for a snippet.
func (s *Store) Get(sha string) ([]byte, string, error) {
	f, ct, err := s.Open(sha)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, "", fmt.Errorf("read asset %s: %w", sha, err)
	}
	return b, ct, nil
}

// Sweep deletes every stored asset absent from keep whose mtime predates
// now-grace, returning the shas it deleted. The grace window guards a fresh
// upload that lands between a caller computing keep and this pass: a just-written
// file is younger than grace, so it survives even while still unreferenced.
// Names that are not content addresses are left untouched, and the sweep fails
// fast on the first deletion error rather than swallowing it.
func (s *Store) Sweep(keep map[string]bool, grace time.Duration) ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read asset dir: %w", err)
	}
	cutoff := time.Now().Add(-grace)
	var deleted []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !shaPattern.MatchString(name) || keep[name] {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return deleted, fmt.Errorf("stat asset %s: %w", name, err)
		}
		if info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
			return deleted, fmt.Errorf("delete asset %s: %w", name, err)
		}
		deleted = append(deleted, name)
	}
	return deleted, nil
}
