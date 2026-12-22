package web

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/window"
)

// updateDeck publishes a second version of the Window of publishDeck, whose
// pages run scripts, unlike those of the first.
func updateDeck(t *testing.T, f *fixture) window.Window {
	t.Helper()
	return f.call(t, "localhost", f.person(t, "localhost", "olivier"), "update_window", `{"window": "olivier/q3-review", "declaration": {"scripts": true}, "files": [
		{"path": "index.html", "content": "<h1>Q4</h1>"}, {"path": "css/deck.css", "content": "h1 { color: navy }"}]}`).(window.Window)
}

// revalidation returns the headers with which a browser that cached resp
// asks whether it still holds.
func revalidation(resp response) http.Header {
	h := http.Header{}
	if tag := resp.Header.Get("ETag"); tag != "" {
		h.Set("If-None-Match", tag)
	}
	if date := resp.Header.Get("Last-Modified"); date != "" {
		h.Set("If-Modified-Since", date)
	}
	return h
}

// deckAddresses gives the ways to the files of the Window of publishDeck:
// its own address once it is public, and its frame while it is protected.
var deckAddresses = map[string]func(t *testing.T, f *fixture) string{
	"public": func(t *testing.T, f *fixture) string {
		f.setAccess(t, "localhost", "q3-review", window.AccessPublic)
		return "/olivier/q3-review/"
	},
	"protected": func(t *testing.T, f *fixture) string {
		return f.frame(t, "/olivier/q3-review/", f.signIn(t, "localhost", "olivier"))
	},
}

// A reader who cached a version gets the one that a rollback put back,
// though its files are older, with its own policy.
func TestRollbackReachesCaches(t *testing.T) {
	for name, address := range deckAddresses {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			olivier := f.person(t, "localhost", "olivier")
			publishDeck(t, f, olivier)
			updateDeck(t, f)
			root := address(t, f)

			files := []struct{ path, updated, rolledBack string }{
				{root, "<h1>Q4</h1>", "<h1>Q3</h1>"},
				{root + "css/deck.css", "h1 { color: navy }", "h1 { color: teal }"},
			}
			cached := map[string]response{}
			for _, tt := range files {
				resp, body := f.fetch(t, "localhost", tt.path, "", nil, nil)
				if resp.StatusCode != http.StatusOK || string(body) != tt.updated {
					t.Fatalf("GET %s = %d %q, want %q", tt.path, resp.StatusCode, body, tt.updated)
				}
				cached[tt.path] = resp
			}

			f.call(t, "localhost", olivier, "rollback_window", `{"window": "olivier/q3-review"}`)
			for _, tt := range files {
				resp, body := f.fetch(t, "localhost", tt.path, "", nil, revalidation(cached[tt.path]))
				if resp.StatusCode != http.StatusOK || string(body) != tt.rolledBack {
					t.Errorf("GET %s after a rollback = %d %q, want %q", tt.path, resp.StatusCode, body, tt.rolledBack)
				}
				if csp := resp.Header.Get("Content-Security-Policy"); strings.Contains(csp, "allow-scripts") {
					t.Errorf("GET %s after a rollback has the policy of the version rolled back: %q", tt.path, csp)
				}
			}
		})
	}
}

// Browsers that cached a file when Cahut sent its date alone have only this
// date to send: it says nothing of the version, and gets the whole file.
func TestDateAloneNeverValidates(t *testing.T) {
	f := setup(t)
	publishDeck(t, f, f.person(t, "localhost", "olivier"))
	f.setAccess(t, "localhost", "q3-review", window.AccessPublic)

	now := time.Now().UTC().Format(http.TimeFormat)
	resp, body := f.fetch(t, "localhost", "/olivier/q3-review/", "", nil, http.Header{"If-Modified-Since": {now}})
	if resp.StatusCode != http.StatusOK || string(body) != "<h1>Q3</h1>" {
		t.Errorf("GET with If-Modified-Since alone = %d %q, want the page", resp.StatusCode, body)
	}
	if date := resp.Header.Get("Last-Modified"); date != "" {
		t.Errorf("Last-Modified = %q, want none: a cache between Cahut and its readers would answer from it", date)
	}
}

// A Window that has not changed costs its readers no download.
func TestUnchangedWindowIsNotSentAgain(t *testing.T) {
	for name, address := range deckAddresses {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			publishDeck(t, f, f.person(t, "localhost", "olivier"))
			root := address(t, f)
			for _, path := range []string{root, root + "css/deck.css"} {
				first, _ := f.fetch(t, "localhost", path, "", nil, nil)
				resp, body := f.fetch(t, "localhost", path, "", nil, revalidation(first))
				if resp.StatusCode != http.StatusNotModified || len(body) != 0 {
					t.Errorf("GET %s again = %d %q, want 304", path, resp.StatusCode, body)
				}
				// Browsers keep the headers of a 304 with the file they hold.
				if got, want := resp.Header.Get("Content-Security-Policy"), first.Header.Get("Content-Security-Policy"); got != want {
					t.Errorf("GET %s again has the policy %q, want %q", path, got, want)
				}
			}
		})
	}
}

// The number of a version is not enough to tell that a file is the one that
// a reader holds: a server restored from a backup gives it again to another
// version, and a release of Cahut may write another policy.
func TestSameVersionServedOtherwise(t *testing.T) {
	const path = "/olivier/q3-review/"
	tests := map[string]struct {
		change       func(t *testing.T, f *fixture)
		body, policy string
	}{
		"another file": {func(t *testing.T, f *fixture) {
			page := filepath.Join(f.open(t, "localhost").Windows.Dir(1, 1), "index.html")
			if err := os.WriteFile(page, []byte("<h1>Q5</h1>"), 0o600); err != nil {
				t.Fatal(err)
			}
			restored := time.Now().Add(-time.Hour)
			if err := os.Chtimes(page, restored, restored); err != nil {
				t.Fatal(err)
			}
		}, "<h1>Q5</h1>", "default-src 'none'"},
		"another policy": {func(t *testing.T, f *fixture) {
			if _, err := f.open(t, "localhost").DB.Write.Exec(`UPDATE window_versions SET declaration = '{"scripts": true}'`); err != nil {
				t.Fatal(err)
			}
		}, "<h1>Q3</h1>", "allow-scripts"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			publishDeck(t, f, f.person(t, "localhost", "olivier"))
			f.setAccess(t, "localhost", "q3-review", window.AccessPublic)
			first, _ := f.fetch(t, "localhost", path, "", nil, nil)
			tt.change(t, f)
			resp, body := f.fetch(t, "localhost", path, "", nil, revalidation(first))
			if csp := resp.Header.Get("Content-Security-Policy"); resp.StatusCode != http.StatusOK || string(body) != tt.body || !strings.Contains(csp, tt.policy) {
				t.Errorf("GET %s = %d %q with the policy %q, want %q with %q", path, resp.StatusCode, body, csp, tt.body, tt.policy)
			}
		})
	}
}

// A release of Cahut, or the files of the server, may give another type to
// a file that has not changed: a 304 would leave the reader with the type
// that it had.
func TestSameFileOfAnotherType(t *testing.T) {
	f := setup(t)
	// The types that Go learns stay until the process ends: each run of the
	// test needs an extension that no other gave.
	ext := fmt.Sprintf(".cahut-test-%d", time.Now().UnixNano())
	f.call(t, "localhost", f.person(t, "localhost", "olivier"), "publish_window", `{"title": "Q3", "kind": "site", "declaration": {"scripts": false},
		"files": [{"path": "index.html", "content": "<h1>Q3</h1>"}, {"path": "notes`+ext+`", "content": "<h1>Notes</h1>"}]}`)
	f.setAccess(t, "localhost", "q3", window.AccessPublic)
	path := "/olivier/q3/notes" + ext
	first, _ := f.fetch(t, "localhost", path, "", nil, nil)
	if err := mime.AddExtensionType(ext, "text/x-cahut-test"); err != nil {
		t.Fatal(err)
	}
	resp, _ := f.fetch(t, "localhost", path, "", nil, revalidation(first))
	if typ := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || typ != "text/x-cahut-test; charset=utf-8" {
		t.Errorf("GET %s, of another type = %d, a %q", path, resp.StatusCode, typ)
	}
}

// Audio and video players ask for parts of a file, and resume a part of the
// version they hold only.
func TestRanges(t *testing.T) {
	for name, address := range deckAddresses {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			olivier := f.person(t, "localhost", "olivier")
			publishDeck(t, f, olivier)
			updateDeck(t, f)
			path := address(t, f) + "css/deck.css"

			whole, _ := f.fetch(t, "localhost", path, "", nil, nil)
			tag := whole.Header.Get("ETag")
			// The date is the one that Cahut gave the file before it had tags.
			date := time.Now().UTC().Format(http.TimeFormat)
			get := func(ifRange string) (response, string) {
				h := http.Header{"Range": {"bytes=5-9"}}
				if ifRange != "" {
					h.Set("If-Range", ifRange)
				}
				resp, body := f.fetch(t, "localhost", path, "", nil, h)
				return resp, string(body)
			}
			for _, tt := range []struct{ name, ifRange string }{{"no If-Range", ""}, {"the current tag", tag}} {
				resp, body := get(tt.ifRange)
				if resp.StatusCode != http.StatusPartialContent || body != "color" || resp.Header.Get("Content-Range") != "bytes 5-9/18" {
					t.Errorf("a part with %s = %d %q %q", tt.name, resp.StatusCode, body, resp.Header.Get("Content-Range"))
				}
			}

			f.call(t, "localhost", olivier, "rollback_window", `{"window": "olivier/q3-review"}`)
			for _, tt := range []struct{ name, ifRange string }{{"the tag of another version", tag}, {"a date", date}} {
				if resp, body := get(tt.ifRange); resp.StatusCode != http.StatusOK || body != "h1 { color: teal }" {
					t.Errorf("a part with %s = %d %q, want the whole file", tt.name, resp.StatusCode, body)
				}
			}
		})
	}
}
