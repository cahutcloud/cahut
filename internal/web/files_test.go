package web

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cahut.cloud/internal/library"
)

// addFile sends a file that holds body to the library of room over the API,
// with the session of its person, and returns it as room/name.
func addFile(t *testing.T, f *fixture, session, room, name, body string) string {
	t.Helper()
	return sendFile(t, f, session, fmt.Sprintf(`{"room": %q, "name": %q, "size": %d}`, room, name, len(body)), body)
}

// sendFile starts an upload with input, and sends body whole.
func sendFile(t *testing.T, f *fixture, session, input, body string) string {
	t.Helper()
	r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/start_upload", session, input)
	if r.status != http.StatusOK {
		t.Fatalf("start_upload = %d %s", r.status, r.raw)
	}
	upload := r.body["upload"].(string)
	if r := sendPart(t, f, upload, 0, body); r.status != http.StatusOK {
		t.Fatalf("a part = %d %s", r.status, r.raw)
	}
	if r = finishUpload(t, f, upload); r.status != http.StatusOK {
		t.Fatalf("finish_upload = %d %s", r.status, r.raw)
	}
	return r.body["file"].(string)
}

// preview returns the addresses of file in the console, that of the file
// and that of its thumbnail.
func preview(t *testing.T, f *fixture, session, file string) (open, thumbnail string) {
	t.Helper()
	r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/preview_files", session, fmt.Sprintf(`{"files": [%q]}`, file))
	previews, _ := r.body["previews"].([]any)
	if r.status != http.StatusOK || len(previews) != 1 {
		t.Fatalf("preview_files of %s = %d %s", file, r.status, r.raw)
	}
	p := previews[0].(map[string]any)
	thumbnail, _ = p["thumbnail"].(string)
	return p["open"].(string), thumbnail
}

// uidOf returns the uid of what file holds, under which it lies on the disk.
func uidOf(t *testing.T, f *fixture, file string) string {
	t.Helper()
	var uid string
	err := f.open(t, "localhost").DB.Read.QueryRow(`
		SELECT c.uid FROM library_contents c JOIN library_files f ON f.content_id = c.id JOIN rooms r ON r.id = f.room_id
		WHERE r.name || '/' || f.name = ?`, file).Scan(&uid)
	if err != nil {
		t.Fatal(err)
	}
	return uid
}

// withThumbnail gives file a thumbnail, as the server draws it.
func withThumbnail(t *testing.T, f *fixture, file, jpeg string) {
	t.Helper()
	c, uid := f.open(t, "localhost"), uidOf(t, f, file)
	if err := os.WriteFile(filepath.Join(c.Library.Dir(), uid+".thumb"), []byte(jpeg), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DB.Write.Exec("UPDATE library_contents SET thumbnail = 1 WHERE uid = ?", uid); err != nil {
		t.Fatal(err)
	}
}

// fetch gets path at localhost without a session, with the given headers.
func fetch(t *testing.T, f *fixture, method, path string, headers map[string]string) (response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, f.ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := f.client("localhost", "").Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{StatusCode: resp.StatusCode, Header: resp.Header}, string(body)
}

func TestFileOpensInTheConsole(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	photo := aPhoto(100_000)
	file := addFile(t, f, camille, "", "Équipe 2026.jpg", photo)
	withThumbnail(t, f, file, "a small photo")
	open, thumbnail := preview(t, f, camille, file)

	resp, body := fetch(t, f, http.MethodGet, open, nil)
	if resp.StatusCode != http.StatusOK || body != photo {
		t.Fatalf("GET %s = %d, %d bytes", open, resp.StatusCode, len(body))
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "sandbox; default-src 'none'; ") || strings.Contains(csp, "script") {
		t.Errorf("Content-Security-Policy = %q", csp)
	}
	for name, want := range map[string]string{
		"Content-Type":           "image/jpeg",
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, no-cache",
		"Referrer-Policy":        "no-referrer",
		"Content-Disposition":    "inline; filename*=utf-8''%C3%89quipe%202026.jpg",
		"Last-Modified":          "",
		"Set-Cookie":             "",
		// The video of a sandboxed page asks for itself from no origin.
		"Access-Control-Allow-Origin": "*",
	} {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	tag := resp.Header.Get("ETag")
	if tag == "" || strings.Contains(tag, uidOf(t, f, file)) {
		t.Errorf("ETag = %q", tag)
	}

	if resp, body := fetch(t, f, http.MethodHead, open, nil); resp.StatusCode != http.StatusOK || body != "" || resp.Header.Get("Content-Length") != "100000" {
		t.Errorf("HEAD = %d %v", resp.StatusCode, resp.Header)
	}
	// A video is read in ranges, and one that goes on has not changed.
	resp, body = fetch(t, f, http.MethodGet, open, map[string]string{"Range": "bytes=100-199", "If-Range": tag})
	if resp.StatusCode != http.StatusPartialContent || body != photo[100:200] || resp.Header.Get("Content-Range") != "bytes 100-199/100000" {
		t.Errorf("a range = %d %q, %d bytes", resp.StatusCode, resp.Header.Get("Content-Range"), len(body))
	}
	if resp, _ := fetch(t, f, http.MethodGet, open, map[string]string{"Range": "bytes=100000-"}); resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("a range after the end = %d", resp.StatusCode)
	}
	if resp, body := fetch(t, f, http.MethodGet, open, map[string]string{"If-None-Match": tag}); resp.StatusCode != http.StatusNotModified || body != "" {
		t.Errorf("a file that the browser holds = %d", resp.StatusCode)
	}

	resp, body = fetch(t, f, http.MethodGet, thumbnail, nil)
	if resp.StatusCode != http.StatusOK || body != "a small photo" || resp.Header.Get("Content-Type") != "image/jpeg" || resp.Header.Get("ETag") == tag {
		t.Errorf("the thumbnail = %d %q %v", resp.StatusCode, body, resp.Header)
	}

	// The address opens this file alone, whole.
	capability, _, _ := strings.Cut(strings.TrimPrefix(open, library.FilePrefix), "/")
	changed := "A"
	if capability[20] == 'A' {
		changed = "B"
	}
	for name, path := range map[string]string{
		"a byte changed":     library.FilePrefix + capability[:20] + changed + capability[21:] + "/%C3%89quipe%202026.jpg",
		"another name":       library.FilePrefix + capability + "/other.jpg",
		"no name":            library.FilePrefix + capability + "/",
		"something under it": open + "/index.html",
		"in a frame":         "/-/frame/" + capability + "/",
	} {
		if resp, _ := fetch(t, f, http.MethodGet, path, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", name, resp.StatusCode)
		}
	}
	if resp, _ := f.get(t, "beta.localhost", http.MethodGet, open); resp.StatusCode != http.StatusNotFound {
		t.Errorf("in another Cahut = %d, want 404", resp.StatusCode)
	}
	if resp, _ := fetch(t, f, http.MethodPost, open, nil); resp.StatusCode < 400 {
		t.Errorf("POST = %d", resp.StatusCode)
	}
}

// TestPhotoFromItsFirstByteToItsThumbnail sends a photo as the console does,
// in two parts, and reads what the console shows of it.
func TestPhotoFromItsFirstByteToItsThumbnail(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 1600, 1200)), nil); err != nil {
		t.Fatal(err)
	}
	// A phone writes where it was before the image, and hides a video after
	// it.
	const (
		place = `<x:xmpmeta exif:GPSLatitude="12,20.736N"/>`
		block = "http://ns.adobe.com/xap/1.0/\x00" + place
	)
	drawn := b.String()
	photo := drawn[:2] + string([]byte{0xff, 0xe1, 0, byte(len(block) + 2)}) + block + drawn[2:] + strings.Repeat(place, 5000)
	upload := startUpload(t, f, camille, "plage.png", len(photo))
	half := len(photo) / 2
	for i, part := range []string{photo[:half], photo[half:]} {
		if r := sendPart(t, f, upload, i*half, part); r.status != http.StatusOK {
			t.Fatalf("part %d = %d %s", i+1, r.status, r.raw)
		}
	}
	r := finishUpload(t, f, upload)
	if r.status != http.StatusOK || r.body["type"] != "image/jpeg" || r.body["width"] != 1600.0 || r.body["height"] != 1200.0 || r.body["located"] != nil {
		t.Fatalf("finish_upload = %d %s", r.status, r.raw)
	}

	open, thumbnail := preview(t, f, camille, r.body["file"].(string))
	resp, kept := fetch(t, f, http.MethodGet, open, nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/jpeg" || float64(len(kept)) != r.body["size"] {
		t.Errorf("GET %s = %d, %d bytes of a %s, want the %v of the library", open, resp.StatusCode, len(kept), resp.Header.Get("Content-Type"), r.body["size"])
	}
	if strings.Contains(kept, "GPS") || len(kept) != len(photo)-5000*len(place) {
		t.Errorf("the photo of %d bytes is served with %d, and tells where it was taken: %t", len(photo), len(kept), strings.Contains(kept, "GPS"))
	}
	resp, small := fetch(t, f, http.MethodGet, thumbnail, nil)
	config, err := jpeg.DecodeConfig(strings.NewReader(small))
	if resp.StatusCode != http.StatusOK || err != nil || config.Width != 640 || config.Height != 480 {
		t.Errorf("GET %s = %d, a thumbnail of %d × %d, %v", thumbnail, resp.StatusCode, config.Width, config.Height, err)
	}
	if files, _ := filepath.Glob(filepath.Join(f.open(t, "localhost").Library.Dir(), "*")); len(files) != 2 {
		t.Errorf("on the disk: %q, want the photo and its thumbnail", files)
	}
}

// TestPageOfALibraryRunsNothing checks what holds the files that browsers
// run: a page and a drawing get an opaque origin and no script, and what
// has no type is never guessed.
func TestPageOfALibraryRunsNothing(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	for name, typ := range map[string]string{
		"page.html":   "text/html; charset=utf-8",
		"drawing.svg": "image/svg+xml",
		"code.js":     "text/javascript; charset=utf-8",
		"tarifs.pdf":  "application/pdf",
		"page":        "application/octet-stream",
	} {
		open, _ := preview(t, f, camille, addFile(t, f, camille, "", name, "<script>alert(1)</script>"))
		resp, _ := fetch(t, f, http.MethodGet, open, nil)
		csp := resp.Header.Get("Content-Security-Policy")
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != typ || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s = %d %v", name, resp.StatusCode, resp.Header)
		}
		// Without a flag, the sandbox lets nothing run, nor send a form.
		if !strings.HasPrefix(csp, "sandbox;") || !strings.Contains(csp, "form-action 'none'") {
			t.Errorf("%s: Content-Security-Policy = %q", name, csp)
		}
	}
}

// TestFileAddressEnds checks that the address of a file opens nothing once
// its session ended, or its person left its Room.
func TestFileAddressEnds(t *testing.T) {
	f := setup(t)
	api := func(session, op, body string) apiResponse {
		t.Helper()
		r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/"+op, session, body)
		if r.status != http.StatusOK {
			t.Fatalf("%s = %d %s", op, r.status, r.raw)
		}
		return r
	}
	opens := func(path string) bool {
		t.Helper()
		resp, body := fetch(t, f, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK && (resp.StatusCode != http.StatusNotFound || strings.Contains(body, "a photo")) {
			t.Errorf("GET %s = %d %q, want 404", path, resp.StatusCode, body)
		}
		return resp.StatusCode == http.StatusOK
	}
	boss := activate(t, f, f.ts, "boss", true)
	api(boss, "create_room", `{"title": "Marketing"}`)
	file := addFile(t, f, boss, "marketing", "team.jpg", "a photo")

	for name, end := range map[string]func(handle, session string){
		"signed out": func(_, session string) { api(session, "sign_out", ``) },
		"a new password, from another browser": func(handle, _ string) {
			other := api("", "sign_in", `{"handle": "`+handle+`", "password": "`+password+`"}`).body["token"].(string)
			api(other, "change_password", `{"password": "`+password+`", "new_password": "another long password"}`)
		},
		"disabled":        func(handle, _ string) { api(boss, "disable_user", `{"user": "`+handle+`"}`) },
		"out of the Room": func(handle, _ string) { api(boss, "remove_room_member", `{"room": "marketing", "user": "`+handle+`"}`) },
	} {
		handle := fmt.Sprintf("person-%d", len(name))
		session := activate(t, f, f.ts, handle, false)
		api(boss, "add_room_member", `{"room": "marketing", "user": "`+handle+`"}`)
		open, _ := preview(t, f, session, file)
		if !opens(open) {
			t.Fatalf("%s: the address does not open the file before", name)
		}
		end(handle, session)
		if opens(open) {
			t.Errorf("%s: the address still opens the file", name)
		}
	}

	// A new name leaves the address as it is; another content does not, nor
	// the end of the file.
	open, _ := preview(t, f, boss, file)
	api(boss, "rename_file", `{"file": "marketing/team.jpg", "name": "us.jpg"}`)
	if !opens(open) {
		t.Error("the address no longer opens the file once it is renamed")
	}
	sendFile(t, f, boss, `{"replace": "marketing/us.jpg", "size": 11}`, "other photo")
	if opens(open) {
		t.Error("the address of a file that was replaced still opens it")
	}
	open, _ = preview(t, f, boss, "marketing/us.jpg")
	api(boss, "delete_file", `{"file": "marketing/us.jpg"}`)
	if opens(open) {
		t.Error("the address of a deleted file still opens it")
	}
}

// TestLostFileIsNotFound takes from the disk what the database says is
// there, as a power cut may.
func TestLostFileIsNotFound(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	file := addFile(t, f, camille, "", "photo.jpg", "a photo")
	withThumbnail(t, f, file, "small")
	open, thumbnail := preview(t, f, camille, file)
	for _, path := range []string{open, thumbnail} {
		if resp, _ := fetch(t, f, http.MethodGet, path, nil); resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d before the power cut", path, resp.StatusCode)
		}
	}
	for _, lost := range []string{uidOf(t, f, file), uidOf(t, f, file) + ".thumb"} {
		if err := os.Remove(filepath.Join(f.open(t, "localhost").Library.Dir(), lost)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{open, thumbnail} {
		if resp, body := fetch(t, f, http.MethodGet, path, nil); resp.StatusCode != http.StatusNotFound || body == "" {
			t.Errorf("GET %s = %d %q, want 404", path, resp.StatusCode, body)
		}
	}
}

// TestReadersReachNoLibraryFile checks that nothing serves a file of a
// library without its address, under its name, nor under the one that it has
// on the disk.
func TestReadersReachNoLibraryFile(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	photo := addFile(t, f, camille, "", "photo.jpg", "a photo")
	plain := addFile(t, f, camille, "", "team", "a photo")
	uid := uidOf(t, f, photo)
	for _, path := range []string{
		"/-/file/", "/-/file/photo.jpg", "/-/file/" + photo, "/-/file/" + uid, "/-/file/x/photo.jpg", "/-/file//photo.jpg",
		"/library/", "/library/" + uid, "/library/" + uid + "/", "/library/photo.jpg", "/library/" + photo,
		"/-/library/" + uid, "/camille/library/" + uid,
		"/" + photo, "/" + photo + "/", "/" + plain, "/" + plain + "/", "/camille/%2e%2e/library/" + uid,
	} {
		resp, body := f.get(t, "localhost", http.MethodGet, path)
		// The name of a Window goes on to its address, with a final slash.
		for hops := 0; resp.Header.Get("Location") != "" && hops < 3; hops++ {
			resp, body = f.get(t, "localhost", http.MethodGet, resp.Header.Get("Location"))
		}
		if resp.StatusCode != http.StatusNotFound || strings.Contains(body, "a photo") {
			t.Errorf("GET %s = %d %q, want 404", path, resp.StatusCode, body)
		}
	}
}
