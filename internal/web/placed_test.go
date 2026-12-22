package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/operation"
)

// asPerson calls an operation of the console's API with the session of its
// person.
func asPerson(t *testing.T, f *fixture, session, op, input string) apiResponse {
	t.Helper()
	r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/"+op, session, input)
	if r.status != http.StatusOK {
		t.Fatalf("%s = %d %s", op, r.status, r.raw)
	}
	return r
}

// TestPlaceAFile has the AI of a person place a photo and a video of a
// library in a Window: they open to whoever opens the Window, as files of it,
// and the disk holds them once.
func TestPlaceAFile(t *testing.T) {
	f := setup(t)
	session := activate(t, f, f.ts, "camille", false)
	photo, clip := aPhoto(100_000), aPhoto(50_000)
	addFile(t, f, session, "", "équipe.jpg", photo)
	addFile(t, f, session, "", "clip.mp4", clip)
	camille := f.person(t, "localhost", "camille")
	ai := operation.Actor{Kind: operation.AI, Via: "mcp", UserID: camille.UserID, Handle: "camille", TokenID: 1, Client: "Claude"}
	f.call(t, "localhost", ai, "publish_window", `{"title": "Site", "kind": "site", "declaration": {"scripts": false}, "files": [
		{"path": "index.html", "content": "<img src=\"img/team.jpg\"><video src=\"clip.mp4\"></video>"},
		{"path": "img/team.jpg", "from_file": "camille/équipe.jpg"}, {"path": "clip.mp4", "from_file": "camille/clip.mp4"}]}`)

	// Only those who open the Window open its photo.
	if resp, _ := fetch(t, f, http.MethodGet, "/camille/site/img/team.jpg", nil); resp.StatusCode == http.StatusOK {
		t.Error("the photo of a Window for its Room opens to anyone")
	}
	asPerson(t, f, session, "set_window_access", `{"window": "camille/site", "access": "public"}`)
	resp, page := fetch(t, f, http.MethodGet, "/camille/site/", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "img/team.jpg") {
		t.Errorf("the page = %d %q", resp.StatusCode, page)
	}
	policy := resp.Header.Get("Content-Security-Policy")
	resp, body := fetch(t, f, http.MethodGet, "/camille/site/img/team.jpg", nil)
	if resp.StatusCode != http.StatusOK || body != photo || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("the photo = %d, %d bytes, a %s", resp.StatusCode, len(body), resp.Header.Get("Content-Type"))
	}
	if got := resp.Header.Get("Content-Security-Policy"); got != policy || !strings.HasPrefix(got, "sandbox ") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the photo has the policy %q, want that of its page, %q", got, policy)
	}
	// Safari plays a video only when it gets the ranges that it asks for.
	resp, body = fetch(t, f, http.MethodGet, "/camille/site/clip.mp4", map[string]string{"Range": "bytes=1000-1999"})
	if resp.StatusCode != http.StatusPartialContent || body != clip[1000:2000] || resp.Header.Get("Content-Range") != "bytes 1000-1999/50000" ||
		resp.Header.Get("Content-Type") != "video/mp4" {
		t.Errorf("a range of the video = %d, %d bytes, %v", resp.StatusCode, len(body), resp.Header)
	}

	c := f.open(t, "localhost")
	content, err := os.Stat(filepath.Join(c.Library.Dir(), uidOf(t, f, "camille/équipe.jpg")))
	if err != nil {
		t.Fatal(err)
	}
	shown, err := os.Stat(filepath.Join(c.Windows.Dir(1, 1), "img/team.jpg"))
	if err != nil || !os.SameFile(content, shown) {
		t.Errorf("the Window has a copy of the photo, %v", err)
	}
}

// TestReturningReaderSeesAnOlderPhoto puts at a path a photo older than the
// one that was there: a browser that holds the one before gets it, whatever
// date it gives.
func TestReturningReaderSeesAnOlderPhoto(t *testing.T) {
	f := setup(t)
	session := activate(t, f, f.ts, "camille", false)
	for name, age := range map[string]time.Duration{"older.jpg": 48 * time.Hour, "newer.jpg": 0} {
		file, at := addFile(t, f, session, "", name, "the "+name), time.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(f.open(t, "localhost").Library.Dir(), uidOf(t, f, file)), at, at); err != nil {
			t.Fatal(err)
		}
	}
	asPerson(t, f, session, "publish_window", `{"title": "Site", "kind": "site", "declaration": {"scripts": false}, "files": [
		{"path": "index.html", "content": "<img src=\"team.jpg\">"}, {"path": "team.jpg", "from_file": "camille/newer.jpg"}]}`)
	asPerson(t, f, session, "set_window_access", `{"window": "camille/site", "access": "public"}`)
	const photo = "/camille/site/team.jpg"
	first, body := fetch(t, f, http.MethodGet, photo, nil)
	if first.StatusCode != http.StatusOK || body != "the newer.jpg" {
		t.Fatalf("GET %s = %d %q", photo, first.StatusCode, body)
	}
	held := map[string]string{"If-None-Match": first.Header.Get("ETag"), "If-Modified-Since": time.Now().UTC().Format(http.TimeFormat)}
	if resp, _ := fetch(t, f, http.MethodGet, photo, held); resp.StatusCode != http.StatusNotModified {
		t.Errorf("a photo that did not change = %d, want 304", resp.StatusCode)
	}
	asPerson(t, f, session, "update_window", `{"window": "camille/site", "files": [{"path": "team.jpg", "from_file": "camille/older.jpg"}]}`)
	if resp, body := fetch(t, f, http.MethodGet, photo, held); resp.StatusCode != http.StatusOK || body != "the older.jpg" {
		t.Errorf("after an update, a returning reader gets %d %q, want the older photo", resp.StatusCode, body)
	}
}
