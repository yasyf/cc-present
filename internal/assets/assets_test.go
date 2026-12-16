package assets

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestStore(t *testing.T, dir string) *Store {
	t.Helper()
	s := New(dir)
	if err := s.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	return s
}

func TestNewDefersFilesystemAcquisition(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "assets")
	s := New(dir)
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("New touched the filesystem: %v", err)
	}
	if err := s.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("prepared directory: info=%v err=%v", info, err)
	}
}

func TestPutGetRoundTrip(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	// A PNG magic header so DetectContentType returns image/png, not octet-stream.
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 32)...)
	sha, err := s.Put(png)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if sha != SHA(png) {
		t.Fatalf("Put sha = %q, want %q", sha, SHA(png))
	}
	got, ct, err := s.Get(sha)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, png) {
		t.Fatalf("Get bytes mismatch: got %d bytes", len(got))
	}
	if ct != "image/png" {
		t.Fatalf("content type = %q, want image/png", ct)
	}
}

func TestPutIdempotent(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	b := append([]byte("\x89PNG\r\n\x1a\n"), []byte("hello")...)
	first, err := s.Put(b)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	second, err := s.Put(b)
	if err != nil {
		t.Fatalf("Put again: %v", err)
	}
	if first != second {
		t.Fatalf("idempotent Put sha mismatch: %q vs %q", first, second)
	}
}

func TestPutRefreshesMtimeSoSweepSpares(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(t, dir)
	b := append([]byte("\x89PNG\r\n\x1a\n"), []byte("re-referenced")...)
	sha, err := s.Put(b)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	p := filepath.Join(dir, sha)
	stale := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, stale, stale); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if _, err := s.Put(b); err != nil {
		t.Fatalf("Put again: %v", err)
	}
	deleted, err := s.Sweep(map[string]bool{}, 15*time.Minute)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(deleted) != 0 {
		t.Fatalf("deleted = %v, want none: a re-Put asset must sit inside the grace window", deleted)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("asset gone after sweep: %v", err)
	}
}

func TestPutCap(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	if _, err := s.Put(bytes.Repeat([]byte{1}, MaxBytes+1)); err == nil {
		t.Fatal("Put over cap = nil error, want failure")
	} else if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Put over cap error = %q, want 'exceeds'", err.Error())
	}
}

func TestPutRejectsNonImage(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	tests := []struct {
		name string
		b    []byte
	}{
		{"html document", []byte("<!doctype html><script>alert(1)</script>")},
		{"plain text", []byte("hello")},
		{"svg", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`)},
		{"json that is not a snippet", []byte(`{"kind":"code","label":"a.go:1","script":"x"}`)},
		{"snippet of unknown kind", []byte(`{"kind":"html","label":"x"}`)},
		{"snippet without label", []byte(`{"kind":"code"}`)},
		{"snippet with trailing bytes", []byte(`{"kind":"record","label":"x"}]`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.Put(tt.b); !errors.Is(err, ErrUnsupported) {
				t.Fatalf("Put err = %v, want ErrUnsupported", err)
			}
		})
	}
}

func TestSnippetRoundTrip(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	b := []byte(`{"kind":"code","label":"pool.go:63","path":"go/pool.go","chunks":[{"start":60,"code":"a\nb"}]}`)
	sha, err := s.Put(b)
	if err != nil {
		t.Fatalf("Put snippet: %v", err)
	}
	got, ct, err := s.Get(sha)
	if err != nil {
		t.Fatalf("Get snippet: %v", err)
	}
	if ct != SnippetType || !bytes.Equal(got, b) {
		t.Fatalf("Get = %q %s, want the stored bytes as %s", got, ct, SnippetType)
	}
}

func TestGetErrors(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(t, dir)
	tests := []struct {
		name string
		sha  string
	}{
		{"malformed sha", "not-a-sha"},
		{"uppercase hex rejected", strings.Repeat("A", 64)},
		{"path traversal", "../../etc/passwd"},
		{"well-formed but absent", strings.Repeat("a", 64)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := s.Get(tt.sha); !errors.Is(err, ErrNotFound) {
				t.Fatalf("Get(%q) err = %v, want ErrNotFound", tt.sha, err)
			}
		})
	}
	// A traversal target must never be read even if it exists on disk.
	outside := filepath.Join(dir, "secret")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get("../secret"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get traversal err = %v, want ErrNotFound", err)
	}
}

func TestSweep(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(t, dir)
	old := time.Now().Add(-time.Hour)
	young := time.Now()
	keptRef := strings.Repeat("a", 64)
	oldUnref := strings.Repeat("b", 64)
	youngUnref := strings.Repeat("c", 64)
	const stray = "not-a-content-address"
	write := func(name string, mtime time.Time) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatalf("chtimes %s: %v", name, err)
		}
	}
	write(keptRef, old)
	write(oldUnref, old)
	write(youngUnref, young)
	write(stray, old)

	deleted, err := s.Sweep(map[string]bool{keptRef: true}, 15*time.Minute)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(deleted) != 1 || deleted[0] != oldUnref {
		t.Fatalf("deleted = %v, want [%s]", deleted, oldUnref)
	}

	cases := []struct {
		name       string
		wantExists bool
	}{
		{keptRef, true},    // in the keep set, so retained regardless of mtime
		{oldUnref, false},  // unreferenced and older than grace
		{youngUnref, true}, // unreferenced but within the grace window
		{stray, true},      // not a content address, so never a sweep target
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, statErr := os.Stat(filepath.Join(dir, tc.name))
			if exists := statErr == nil; exists != tc.wantExists {
				t.Fatalf("%s exists=%v, want %v", tc.name, exists, tc.wantExists)
			}
		})
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func makeFTYP(major string, compat ...string) []byte {
	buf := make([]byte, 0, 16+len(compat)*4)
	buf = append(buf, 0, 0, 0, 0, 'f', 't', 'y', 'p')
	buf = append(buf, major...)
	buf = append(buf, 0, 0, 0, 0)
	for _, b := range compat {
		buf = append(buf, b...)
	}
	var n byte
	for range buf {
		n++
	}
	buf[3] = n
	return buf
}

func TestVideoPutGetOpenAndSniff(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	tests := []struct {
		name   string
		bytes  []byte
		wantCT string
	}{
		{"mp4 mp42", append(makeFTYP("isom", "iso2", "mp41"), bytes.Repeat([]byte{0}, 32)...), "video/mp4"},
		{"mp4 isom only", append(makeFTYP("isom", "iso2", "avc1"), bytes.Repeat([]byte{0}, 32)...), "video/mp4"},
		{"m4v", append(makeFTYP("M4V ", "isom"), bytes.Repeat([]byte{0}, 32)...), "video/mp4"},
		{"quicktime", append(makeFTYP("qt  ", "qt  "), bytes.Repeat([]byte{0}, 32)...), "video/quicktime"},
		{"webm", append([]byte{0x1a, 0x45, 0xdf, 0xa3}, bytes.Repeat([]byte{0}, 32)...), "video/webm"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sha, err := s.Put(tt.bytes)
			if err != nil {
				t.Fatalf("Put: %v", err)
			}
			got, ct, err := s.Get(sha)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if ct != tt.wantCT || !bytes.Equal(got, tt.bytes) {
				t.Fatalf("Get = (%d bytes, %q), want (%d bytes, %q)", len(got), ct, len(tt.bytes), tt.wantCT)
			}
			f, openCT, err := s.Open(sha)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			defer func() { _ = f.Close() }()
			openBytes, err := io.ReadAll(f)
			if err != nil {
				t.Fatalf("ReadAll: %v", err)
			}
			if openCT != tt.wantCT || !bytes.Equal(openBytes, tt.bytes) {
				t.Fatalf("Open = (%d bytes, %q), want (%d bytes, %q)", len(openBytes), openCT, len(tt.bytes), tt.wantCT)
			}
		})
	}
}

func TestSniffDoesNotTreatHEIFAsVideo(t *testing.T) {
	for _, major := range []string{"mif1", "heic", "avif"} {
		b := makeFTYP(major, "isom")
		if ct := Sniff(b); strings.HasPrefix(ct, "video/") {
			t.Fatalf("Sniff(%s) = %q, must not be video/*", major, ct)
		}
	}
}

func TestVideoSizeCap(t *testing.T) {
	s := newTestStore(t, t.TempDir())
	head := makeFTYP("isom", "mp41")

	overImageCap := io.MultiReader(bytes.NewReader(head), io.LimitReader(zeroReader{}, MaxBytes+1024))
	sha, err := s.PutReader(overImageCap)
	if err != nil {
		t.Fatalf("PutReader 5 MiB+ video: %v", err)
	}
	f, ct, err := s.Open(sha)
	if err != nil {
		t.Fatalf("Open video: %v", err)
	}
	_ = f.Close()
	if ct != "video/mp4" {
		t.Fatalf("content type = %q, want video/mp4", ct)
	}

	overVideoCap := io.MultiReader(bytes.NewReader(head), io.LimitReader(zeroReader{}, MaxVideoBytes))
	if _, err := s.PutReader(overVideoCap); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("PutReader over video cap err = %v, want ErrTooLarge", err)
	}
}
