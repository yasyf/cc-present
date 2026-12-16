package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ccevent "github.com/yasyf/cc-interact/event"
	ccstore "github.com/yasyf/cc-interact/store"

	"github.com/yasyf/cc-present/internal/assets"
)

func TestGCAssets(t *testing.T) {
	shaCardKept := strings.Repeat("a", 64)
	shaTopKept := strings.Repeat("b", 64)
	shaClosed := strings.Repeat("c", 64)
	shaUnrefOld := strings.Repeat("d", 64)
	shaUnrefYoung := strings.Repeat("e", 64)
	shaPageVideoKept := strings.Repeat("1", 64)
	shaPagePosterKept := strings.Repeat("2", 64)
	shaPageImageKept := strings.Repeat("3", 64)
	shaPageBeforeKept := strings.Repeat("4", 64)
	shaPageAfterKept := strings.Repeat("5", 64)
	shaPageStepKept := strings.Repeat("7", 64)
	shaPageClosed := strings.Repeat("6", 64)

	cc, err := ccstore.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), ccstore.Schema{})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	assetsDir := filepath.Join(t.TempDir(), "assets")
	ast := assets.New(assetsDir)
	if err := ast.Prepare(); err != nil {
		t.Fatalf("prepare assets: %v", err)
	}

	// An open subject references shaCardKept via a card child and shaTopKept via a
	// top-level block; a closed subject references shaClosed.
	seedSubject(t, cc, "open-card", "/s1", statusOpen, cardImageDoc(shaCardKept))
	seedSubject(t, cc, "open-top", "/s2", statusOpen, topImageDoc(shaTopKept))
	seedSubject(t, cc, "open-page", "/s4", statusOpen, uiPageMediaDoc(shaPageVideoKept, shaPagePosterKept, shaPageImageKept, shaPageBeforeKept, shaPageAfterKept, shaPageStepKept))
	seedSubject(t, cc, "closed", "/s3", statusClosed, topImageDoc(shaClosed))
	seedSubject(t, cc, "closed-page", "/s5", statusClosed, uiPageMediaDoc(shaPageClosed, shaPageClosed, shaPageClosed, shaPageClosed, shaPageClosed, shaPageClosed))

	old := time.Now().Add(-30 * time.Minute)
	young := time.Now()
	writeAsset(t, assetsDir, shaCardKept, old)
	writeAsset(t, assetsDir, shaTopKept, old)
	writeAsset(t, assetsDir, shaClosed, old)
	writeAsset(t, assetsDir, shaUnrefOld, old)
	writeAsset(t, assetsDir, shaUnrefYoung, young)
	writeAsset(t, assetsDir, shaPageVideoKept, old)
	writeAsset(t, assetsDir, shaPagePosterKept, old)
	writeAsset(t, assetsDir, shaPageImageKept, old)
	writeAsset(t, assetsDir, shaPageBeforeKept, old)
	writeAsset(t, assetsDir, shaPageAfterKept, old)
	writeAsset(t, assetsDir, shaPageStepKept, old)
	writeAsset(t, assetsDir, shaPageClosed, old)

	if err := gcAssets(context.Background(), cc.DB(), ast); err != nil {
		t.Fatalf("gcAssets: %v", err)
	}

	cases := []struct {
		name       string
		sha        string
		wantExists bool
	}{
		{"referenced by an open card child is kept", shaCardKept, true},
		{"referenced by an open top-level block is kept", shaTopKept, true},
		{"referenced by an open ui.page video is kept", shaPageVideoKept, true},
		{"referenced by an open ui.page poster is kept", shaPagePosterKept, true},
		{"referenced by an open ui.page image is kept", shaPageImageKept, true},
		{"referenced by an open ui.page before image is kept", shaPageBeforeKept, true},
		{"referenced by an open ui.page after image is kept", shaPageAfterKept, true},
		{"referenced by an open ui.page path step image is kept", shaPageStepKept, true},
		{"referenced only by a closed subject is deleted", shaClosed, false},
		{"referenced only by a closed ui.page subject is deleted", shaPageClosed, false},
		{"unreferenced and older than grace is deleted", shaUnrefOld, false},
		{"unreferenced but within grace is kept", shaUnrefYoung, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, statErr := os.Stat(filepath.Join(assetsDir, tc.sha))
			if exists := statErr == nil; exists != tc.wantExists {
				t.Fatalf("asset %s exists=%v, want %v", tc.sha, exists, tc.wantExists)
			}
		})
	}
}

func topImageDoc(sha string) string {
	return fmt.Sprintf(`{"version":1,"title":"T","blocks":[{"id":"img","type":"image","src":"asset:%s","alt":"a"}]}`, sha)
}

func cardImageDoc(sha string) string {
	return fmt.Sprintf(
		`{"version":1,"title":"T","blocks":[{"id":"c","type":"card","children":[{"id":"img","type":"image","src":"asset:%s","alt":"a"}]}]}`,
		sha,
	)
}

func uiPageMediaDoc(video, poster, img, before, after, step string) string {
	return fmt.Sprintf(
		`{"version":1,"title":"T","blocks":[{"id":"p","type":"ui.page","title":"Demo","blocks":[`+
			`{"kind":"video","src":"asset:%s","poster":"asset:%s"},`+
			`{"kind":"image","src":"asset:%s","alt":"a"},`+
			`{"kind":"before_after","before":{"src":"asset:%s","alt":"b"},"after":{"src":"asset:%s","alt":"c"}},`+
			`{"kind":"path","steps":[{"label":"Step 1","image":{"src":"asset:%s","alt":"d"}}]}]}]}`,
		video, poster, img, before, after, step,
	)
}

// seedSubject creates a subject with the given status and appends one
// doc.replaced carrying docJSON, the same shape handlePush writes.
func seedSubject(t *testing.T, cc *ccstore.Store, id, scope, status, docJSON string) {
	t.Helper()
	ss := ccstore.NewSubjectStore(cc.DB())
	if _, err := ss.Create(context.Background(), id, id, "", scope, 0, status); err != nil {
		t.Fatalf("create subject %s: %v", id, err)
	}
	payload := fmt.Sprintf(`{"doc":%s,"revision":1}`, docJSON)
	if _, err := cc.AppendEvent(context.Background(), &ccevent.Event{
		SubjectID: id, Origin: ccevent.OriginAgent, Type: EventDocReplaced,
		Payload: injectIdentity(EventDocReplaced, json.RawMessage(payload)),
	}); err != nil {
		t.Fatalf("append doc.replaced for %s: %v", id, err)
	}
}

func writeAsset(t *testing.T, dir, sha string, mtime time.Time) {
	t.Helper()
	path := filepath.Join(dir, sha)
	if err := os.WriteFile(path, []byte("img"), 0o600); err != nil {
		t.Fatalf("write asset %s: %v", sha, err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("chtimes asset %s: %v", sha, err)
	}
}

func TestGCForgetsTheCachedStateOfBoardsThatAreNoLongerOpen(t *testing.T) {
	cc, err := ccstore.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), ccstore.Schema{})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	ast := assets.New(filepath.Join(t.TempDir(), "assets"))
	if err := ast.Prepare(); err != nil {
		t.Fatalf("prepare assets: %v", err)
	}
	seedSubject(t, cc, "open", "/s1", statusOpen, topImageDoc(strings.Repeat("a", 64)))
	seedSubject(t, cc, "replaced", "/s2", statusOpen, topImageDoc(strings.Repeat("b", 64)))
	if err := warmBoards(context.Background(), cc.DB()); err != nil {
		t.Fatal(err)
	}
	if err := ccstore.NewSubjectStore(cc.DB()).SetStatus(context.Background(), "replaced", statusClosed); err != nil {
		t.Fatal(err)
	}
	if err := gcAssets(context.Background(), cc.DB(), ast); err != nil {
		t.Fatalf("gcAssets: %v", err)
	}
	for id, want := range map[string]bool{"open": true, "replaced": false} {
		if _, cached := boards.Load(boardKey{db: cc.DB(), id: id}); cached != want {
			t.Errorf("board %s cached = %v, want %v", id, cached, want)
		}
	}
}
