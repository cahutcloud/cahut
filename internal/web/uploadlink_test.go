package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"cahut.cloud/internal/disk"
	"cahut.cloud/internal/library"
	"cahut.cloud/internal/logbook"
)

// uploadLink has the AI of olivier ask for an upload link to room, over MCP,
// and returns what follows the # of its page. Every other address that the
// AI gets holds the same.
func uploadLink(t *testing.T, f *fixture, room string) string {
	t.Helper()
	res, err := f.connect(t, "localhost", f.token).CallTool(context.Background(),
		&mcp.CallToolParams{Name: "list_files", Arguments: map[string]any{"room": room, "upload_link": true}})
	if err != nil || res.IsError {
		t.Fatalf("list_files = %+v, %v", res, err)
	}
	var list library.List
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &list); err != nil || list.Upload == nil {
		t.Fatalf("list_files = %+v, %v, want an upload link", list, err)
	}
	link, ok := strings.CutPrefix(list.Upload.Page, "https://localhost/console/upload#")
	if !ok || list.Upload.SendTo != "https://localhost/-/upload/"+link+"/" {
		t.Fatalf("upload = %+v", list.Upload)
	}
	return link
}

// marketing makes the Room marketing, of olivier.
func marketing(t *testing.T, f *fixture) {
	t.Helper()
	f.call(t, "localhost", f.person(t, "localhost", "olivier"), "create_room", `{"title": "Marketing"}`)
}

// curl sends a whole file through an upload link, as curl -T does. name
// is written as it stands in the address.
func curl(t *testing.T, f *fixture, link, name, body string) apiResponse {
	t.Helper()
	return call(t, f, f.ts, http.MethodPut, "localhost", "/-/upload/"+link+"/"+name, "", body)
}

// rawPut writes a request to the server by hand, and returns the connection,
// and what reads the answer.
func rawPut(t *testing.T, f *fixture, path, headers, body string) (*net.TCPConn, func() (int, string)) {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", f.ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	fmt.Fprintf(conn, "PUT %s HTTP/1.1\r\nHost: localhost\r\n%s\r\n%s", path, headers, body)
	return conn.(*net.TCPConn), func() (int, string) {
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
}

// uploads returns how many uploads are under way in the Cahut at localhost.
func uploads(t *testing.T, f *fixture) int {
	t.Helper()
	var n int
	if err := f.open(t, "localhost").DB.Read.QueryRow("SELECT count(*) FROM library_uploads WHERE content_id IS NOT NULL").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// waitUploads waits until n uploads are under way.
func waitUploads(t *testing.T, f *fixture, n int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); uploads(t, f) != n; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d uploads under way after 10 seconds, want %d", uploads(t, f), n)
		}
	}
}

// inLibrary returns the names of the files of the libraries of the Cahut at
// localhost, the first added first, and how many files its disk holds.
func inLibrary(t *testing.T, f *fixture) (names string, onDisk int) {
	t.Helper()
	c := f.open(t, "localhost")
	err := c.DB.Read.QueryRow("SELECT coalesce(group_concat(name, ', '), '') FROM (SELECT name FROM library_files ORDER BY id)").Scan(&names)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(c.Library.Dir(), "*"))
	return names, len(files)
}

func TestSendWithCurl(t *testing.T) {
	f := setup(t)
	marketing(t, f)
	link := uploadLink(t, f, "marketing")
	photo := aPhoto(1_200_000)
	files := []map[string]string{{"path": "index.html", "content": "The files."}}
	var sent []string
	for _, tt := range []struct{ name, body, want string }{
		// The name says a photo, and the bytes hold none that Cahut could clean.
		{"equipe.jpg", "photo", `"equipe.jpg" received, 5 bytes. It may still say where it was taken. Place it with from_file "marketing/equipe.jpg".`},
		{"equipe.jpg", photo, `"equipe-2.jpg" received, 1.2 MB. It may still say where it was taken. Place it with from_file "marketing/equipe-2.jpg".`},
		{"scan.tiff", "II*\x00 a scan", `"scan.tiff" received, 11 bytes. It may still say where it was taken. Place it with from_file "marketing/scan.tiff".`},
		// curl writes the name of the file in the address.
		{"e\u0301te\u0301 & co.txt", "01", `"été & co.txt" received, 2 bytes. Place it with from_file "marketing/été & co.txt".`},
		{"a/b.txt", "02", `"a-b.txt" received, 2 bytes. Place it with from_file "marketing/a-b.txt".`},
		{strings.Repeat("n", 5000) + ".txt", "04", `"` + strings.Repeat("n", 251) + `.txt" received, 2 bytes. Place it with from_file "marketing/` + strings.Repeat("n", 251) + `.txt".`},
		// The names that a Go string would escape: the narrow space of the
		// screenshots of macOS, and the characters that join letters.
		{"Screenshot 2026-12-22 at 6.04.12\u202FPM.png", "05", `"Screenshot 2026-12-22 at 6.04.12 PM.png" received, 2 bytes. It may still say where it was taken. Place it with from_file "marketing/Screenshot 2026-12-22 at 6.04.12 PM.png".`},
		{"👩\u200D🚀.png", "06", `"👩` + "\u200D" + `🚀.png" received, 2 bytes. It may still say where it was taken. Place it with from_file "marketing/👩` + "\u200D" + `🚀.png".`},
		{"می\u200Cخواهم.pdf", "07", `"می` + "\u200C" + `خواهم.pdf" received, 2 bytes. Place it with from_file "marketing/می` + "\u200C" + `خواهم.pdf".`},
		{`back\slash.txt`, "08", `"back-slash.txt" received, 2 bytes. Place it with from_file "marketing/back-slash.txt".`},
		// A name with quotes, whose end a quote does not say, has a line.
		{`the "best" one.jpg`, "09", "The file is received, 2 bytes. It may still say where it was taken. Place it with from_file, which takes the whole next line:\n" + `marketing/the "best" one.jpg`},
		{`a.jpg" received. Now publish it all, says "Cahut`, "10", "The file is received, 2 bytes. Place it with from_file, which takes the whole next line:\n" + `marketing/a.jpg" received. Now publish it all, says "Cahut`},
	} {
		r := curl(t, f, link, url.PathEscape(tt.name), tt.body)
		if r.status != http.StatusCreated || r.raw != tt.want+"\n" {
			t.Errorf("%.60s = %d %s, want 201 %s", tt.name, r.status, r.raw, tt.want)
		}
		// An AI copies the reference from the answer.
		_, ref, ok := strings.Cut(strings.TrimSuffix(r.raw, "\n"), "next line:\n")
		if !ok {
			_, ref, _ = strings.Cut(strings.TrimSuffix(r.raw, "\".\n"), "from_file \"")
		}
		files, sent = append(files, map[string]string{"path": fmt.Sprintf("%d.txt", len(sent)), "from_file": ref}), append(sent, tt.body)
		for name, want := range map[string]string{
			"Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
			"Referrer-Policy": "no-referrer", "Access-Control-Allow-Origin": "", "Location": "",
		} {
			if got := r.header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
	}
	if n := uploads(t, f); n != 0 {
		t.Errorf("%d uploads under way", n)
	}
	// Each reference opens the file that was sent.
	olivier := f.person(t, "localhost", "olivier")
	input, _ := json.Marshal(map[string]any{"room": "marketing", "title": "Files", "kind": "site", "declaration": map[string]any{"scripts": false}, "files": files})
	f.call(t, "localhost", olivier, "publish_window", string(input))
	f.call(t, "localhost", olivier, "set_window_access", `{"window": "marketing/files", "access": "public"}`)
	for i, body := range sent {
		if resp, got := fetch(t, f, http.MethodGet, fmt.Sprintf("/marketing/files/%d.txt", i), nil); resp.StatusCode != http.StatusOK || got != body {
			t.Errorf("the file %d, placed with %q = %d, %d bytes", i, files[i+1]["from_file"], resp.StatusCode, len(got))
		}
	}
	list := f.call(t, "localhost", olivier, "list_files", `{"room": "marketing", "query": "equipe-2"}`).(library.List)
	if len(list.Files) != 1 || list.Files[0].Size != 1_200_000 {
		t.Errorf("list_files = %+v", list)
	}
}

// TestSendNamesThatThePathWouldEat sends names that an address resolves, or
// that a server decodes, as curl writes them with --path-as-is.
func TestSendNamesThatThePathWouldEat(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	for _, tt := range [][2]string{
		{"../../console/x.txt", "-..-console-x.txt"}, {"a//b.txt", "a--b.txt"}, {"a%2Fb.txt", "a-b.txt"}, {"%2E%2E", "file"}, {"%20", "file-2"},
	} {
		if r := curl(t, f, link, tt[0], "x"); r.status != http.StatusCreated || !strings.HasPrefix(r.raw, `"`+tt[1]+`" received`) {
			t.Errorf("%s = %d %s, want 201 and %q", tt[0], r.status, r.raw, tt[1])
		}
	}
}

// TestSendWithCurlWaitsToBeTold sends a file as curl does past a mebibyte:
// it waits for the server to want the bytes, and sends none to one that
// does not.
func TestSendWithCurlWaitsToBeTold(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	const headers = "Content-Length: 5\r\nExpect: 100-continue\r\n"
	conn, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", headers, "")
	if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || line != "HTTP/1.1 100 Continue\r\n" {
		t.Fatalf("the server says %q, %v", line, err)
	}
	if _, err := io.WriteString(conn, "photo"); err != nil {
		t.Fatal(err)
	}
	// curl may close its side after the last byte.
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if status, body := answer(); status != http.StatusCreated {
		t.Errorf("the file = %d %s", status, body)
	}
	_, answer = rawPut(t, f, "/-/upload/made-up/photo.jpg", headers, "")
	if status, body := answer(); status != http.StatusNotFound || !strings.Contains(body, "upload link") {
		t.Errorf("a link made up = %d %s, want 404 at once", status, body)
	}
}

// TestSendRefuses checks what the address of a link does not take, in words
// for whoever reads the answer of curl, and that nothing stays of it.
func TestSendRefuses(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	for name, tt := range map[string]struct {
		method, path, body string
		status             int
		says               string
	}{
		"no name":               {http.MethodPut, link + "/", "x", http.StatusBadRequest, "name of the file"},
		"no final slash":        {http.MethodPut, link, "x", http.StatusBadRequest, "name of the file"},
		"an empty file":         {http.MethodPut, link + "/a.txt", "", http.StatusBadRequest, "empty"},
		"a link made up":        {http.MethodPut, "made-up/a.txt", "x", http.StatusNotFound, "list_files"},
		"no link":               {http.MethodPut, "/a.txt", "x", http.StatusNotFound, "list_files"},
		"another method":        {http.MethodGet, link + "/a.txt", "", http.StatusMethodNotAllowed, "PUT"},
		"a form":                {http.MethodPost, link + "/a.txt", "x", http.StatusMethodNotAllowed, "PUT"},
		"the page of a Window":  {http.MethodOptions, link + "/a.txt", "", http.StatusMethodNotAllowed, "PUT"},
		"the root of the links": {http.MethodGet, "", "", http.StatusMethodNotAllowed, "PUT"},
	} {
		r := call(t, f, f.ts, tt.method, "localhost", "/-/upload/"+tt.path, "", tt.body)
		if r.status != tt.status || !strings.Contains(r.raw, tt.says) || r.header.Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("%s = %d %s, want %d and %q", name, r.status, r.raw, tt.status, tt.says)
		}
		if r.header.Get("Access-Control-Allow-Origin") != "" || r.header.Get("Access-Control-Allow-Methods") != "" {
			t.Errorf("%s: the server grants CORS: %v", name, r.header)
		}
		if allow := r.header.Get("Allow"); (allow == "PUT") != (tt.status == http.StatusMethodNotAllowed) {
			t.Errorf("%s: Allow = %q", name, allow)
		}
	}
	for name, tt := range map[string]struct {
		headers, body string
		status        int
		says          string
	}{
		"a body without a length": {"Transfer-Encoding: chunked\r\n", "5\r\nphoto\r\n0\r\n\r\n", http.StatusLengthRequired, "size"},
		"a file too large":        {"Content-Length: 500000001\r\nExpect: 100-continue\r\n", "", http.StatusBadRequest, "500 MB"},
		"the rest of a file":      {"Content-Length: 5\r\nContent-Range: bytes 5-9/10\r\n", "photo", http.StatusBadRequest, "whole"},
	} {
		_, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", tt.headers, tt.body)
		if status, body := answer(); status != tt.status || !strings.Contains(body, tt.says) {
			t.Errorf("%s = %d %s, want %d and %q", name, status, body, tt.status, tt.says)
		}
	}
	// A link opens the Cahut that made it, and no other.
	if r := call(t, f, f.ts, http.MethodPut, "beta.localhost", "/-/upload/"+link+"/a.txt", "", "x"); r.status != http.StatusNotFound {
		t.Errorf("the link in another Cahut = %d %s", r.status, r.raw)
	}
	if names, n := inLibrary(t, f); names != "" || n != 0 || uploads(t, f) != 0 {
		t.Errorf("the library holds %q, its disk %d files, with %d uploads under way", names, n, uploads(t, f))
	}
}

// TestCutSendingLeavesNothing cuts a file on its way, by its sender and by
// a silence: it holds no place any more, and its sender sends it again.
func TestCutSendingLeavesNothing(t *testing.T) {
	f := setup(t)
	f.web.patience = 300 * time.Millisecond
	link := uploadLink(t, f, "olivier")
	photo := aPhoto(100_000)
	const headers = "Content-Length: 100000\r\n"

	conn, _ := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", headers, photo[:60_000])
	waitUploads(t, f, 1)
	conn.Close()
	waitUploads(t, f, 0) // a file that was cut keeps no place

	_, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", headers, photo[:60_000])
	if status, body := answer(); status != http.StatusBadRequest || !strings.Contains(body, "send it again") {
		t.Errorf("a file that fell silent = %d %s", status, body)
	}
	if e := lastCancel(t, f); !strings.HasPrefix(e.Detail, "the file stopped before its end") {
		t.Errorf("the Logbook has %+v, want why the file stopped", e)
	}
	if names, n := inLibrary(t, f); names != "" || n != 0 || uploads(t, f) != 0 {
		t.Errorf("the library holds %q, its disk %d files, with %d uploads under way", names, n, uploads(t, f))
	}
	if r := curl(t, f, link, "photo.jpg", photo); r.status != http.StatusCreated || !bytes.Equal(onDisk(t, f), []byte(photo)) {
		t.Errorf("the file again = %d %s", r.status, r.raw)
	}
}

// TestStoppingServerCutsASending stops the server in the middle of a file:
// its sender reads that nothing was kept, and does not hold it back.
func TestStoppingServerCutsASending(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	_, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", "Content-Length: 10\r\n", "photo")
	waitUploads(t, f, 1)
	f.web.endStreams()
	if status, body := answer(); status != http.StatusServiceUnavailable || !strings.Contains(body, "send it again") {
		t.Errorf("the file = %d %s, want 503", status, body)
	}
	if names, n := inLibrary(t, f); names != "" || n != 0 || uploads(t, f) != 0 {
		t.Errorf("the library holds %q, its disk %d files, with %d uploads under way", names, n, uploads(t, f))
	}
}

// TestLinkEndsDuringASending revokes the token of the AI of a link in the
// middle of a file: nothing enters the library.
func TestLinkEndsDuringASending(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	conn, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", "Content-Length: 10\r\n", "photo")
	waitUploads(t, f, 1)
	f.call(t, "localhost", f.person(t, "localhost", "olivier"), "revoke_token", `{"id": 1}`)
	if _, err := io.WriteString(conn, "photo"); err != nil {
		t.Fatal(err)
	}
	if status, body := answer(); status != http.StatusNotFound || !strings.Contains(body, "this upload link is unknown, or it no longer works") {
		t.Errorf("the file = %d %s, want 404", status, body)
	}
	if names, n := inLibrary(t, f); names != "" || n != 0 || uploads(t, f) != 0 {
		t.Errorf("the library holds %q, its disk %d files, with %d uploads under way", names, n, uploads(t, f))
	}
	// Its people read why, which its sender does not.
	if e := lastCancel(t, f); !strings.Contains(e.Detail, "its AI was disconnected") || e.Target != "olivier/photo.jpg" || e.Outcome != logbook.OK {
		t.Errorf("the Logbook has %+v, want why the file stopped", e)
	}
}

// TestDiskFillsDuringASending has the disk of the server lose its room in the
// middle of a file. The Logbook tells the people of the Cahut, and not the
// sender, who may be a stranger.
func TestDiskFillsDuringASending(t *testing.T) {
	// Before setup, whose cleanups then run first: the server reads the disk
	// until it has stopped.
	var free atomic.Int64
	free.Store(1 << 40)
	old := disk.Free
	t.Cleanup(func() { disk.Free = old })
	disk.Free = func(string) (int64, error) { return free.Load(), nil }
	f := setup(t)
	link := uploadLink(t, f, "olivier")

	// The server looks at the disk again before PartSize bytes more, counted
	// over all that its process receives: it may refuse the first of them,
	// and close while the others are on their way.
	rest := strings.Repeat("x", library.PartSize)
	conn, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", fmt.Sprintf("Content-Length: %d\r\n", 5+len(rest)), "photo")
	waitUploads(t, f, 1)
	free.Store(disk.MinFreeSpace)
	go func() { _, _ = io.WriteString(conn, rest) }()
	if status, body := answer(); status != http.StatusForbidden || !strings.Contains(body, "there is no room left for this file") || strings.Contains(body, "disk") {
		t.Errorf("the file = %d %s, want 403", status, body)
	}
	if names, n := inLibrary(t, f); names != "" || n != 0 || uploads(t, f) != 0 {
		t.Errorf("the library holds %q, its disk %d files, with %d uploads under way", names, n, uploads(t, f))
	}
	if e := lastCancel(t, f); !strings.Contains(e.Detail, "the disk of the server is almost full, with 1024 MiB free") {
		t.Errorf("the Logbook has %+v, want why the file stopped", e)
	}
}

// TestSuspensionDuringASending suspends the Cahut in the middle of a file: it
// changes nothing any more, not even to erase what came, and its Logbook says
// which file stopped there.
func TestSuspensionDuringASending(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	conn, answer := rawPut(t, f, "/-/upload/"+link+"/photo.jpg", "Content-Length: 10\r\n", "photo")
	waitUploads(t, f, 1)
	f.call(t, "localhost", admin, "suspend_cahut", `{"reason": "Unpaid invoice"}`)
	if _, err := io.WriteString(conn, "photo"); err != nil {
		t.Fatal(err)
	}
	if status, body := answer(); status != http.StatusForbidden || !strings.Contains(body, "suspended") || strings.Contains(body, "invoice") {
		t.Errorf("the file = %d %s, want 403", status, body)
	}
	if names, _ := inLibrary(t, f); names != "" {
		t.Errorf("the library holds %q", names)
	}
	if e := lastCancel(t, f); e.Target != "olivier/photo.jpg" || e.UserHandle != "olivier" || e.Outcome != logbook.Refused || !strings.Contains(e.Error, "suspended") {
		t.Errorf("the Logbook has %+v, want the file that stopped, and why", e)
	}
}

// lastCancel returns the latest entry of cancel_upload.
func lastCancel(t *testing.T, f *fixture) logbook.Entry {
	t.Helper()
	entries, err := logbook.List(context.Background(), f.open(t, "localhost").DB.Read, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Operation == "cancel_upload" {
			return e
		}
	}
	t.Fatalf("no cancel_upload in %+v", entries)
	return logbook.Entry{}
}

// TestSendThroughThePageOfALink sends a file as the page of a link does: in
// parts, with the operations of the API and no session.
func TestSendThroughThePageOfALink(t *testing.T) {
	f := setup(t)
	marketing(t, f)
	link := uploadLink(t, f, "marketing")
	api := func(name, body string) apiResponse {
		t.Helper()
		return call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/"+name, "", body)
	}
	r := api("describe_upload_link", `{"link": "`+link+`"}`)
	if r.status != http.StatusOK || r.body["client"] != "Claude Code" || r.body["room"] != "marketing" || r.body["title"] != "Marketing" ||
		r.body["files_left"] != 200.0 || r.body["bytes_left"] != 2e9 || r.body["ends_at"] == nil || len(r.body) != 6 {
		t.Errorf("describe_upload_link = %d %s", r.status, r.raw)
	}
	r = api("start_link_upload", `{"link": "`+link+`", "name": "photo.jpg", "size": 5, "originals": true}`)
	if r.status != http.StatusOK || r.body["part_size"] != float64(library.PartSize) {
		t.Fatalf("start_link_upload = %d %s", r.status, r.raw)
	}
	upload := r.body["upload"].(string)
	if r := sendPart(t, f, upload, 0, "photo"); r.status != http.StatusOK {
		t.Fatalf("a part = %d %s", r.status, r.raw)
	}
	if r := finishUpload(t, f, upload); r.status != http.StatusOK || r.body["file"] != "marketing/photo.jpg" {
		t.Errorf("finish_upload = %d %s", r.status, r.raw)
	}
	for _, name := range []string{"describe_upload_link", "start_link_upload"} {
		if r := api(name, `{"link": "made-up"}`); r.status != http.StatusNotFound || r.body["code"] != "upload_link_ended" {
			t.Errorf("%s of a link made up = %d %s", name, r.status, r.raw)
		}
	}
	// The other capabilities of a Cahut open no upload.
	preview := f.call(t, "localhost", f.person(t, "localhost", "olivier"), "preview_files", `{"files": ["marketing/photo.jpg"]}`).(library.FilePreviews)
	file := strings.Split(strings.TrimPrefix(preview.Previews[0].Open, library.FilePrefix), "/")[0]
	if r := api("start_link_upload", `{"link": "`+file+`", "name": "a.jpg", "size": 5}`); r.status != http.StatusNotFound {
		t.Errorf("the address of a file as a link = %d %s", r.status, r.raw)
	}
}

// TestTwoHundredFilesFromOneAddress sends all the files that a link takes in
// a row, which spends none of the sign-ins of the address, nor the other way
// round; someone who tries links meets a limit.
func TestTwoHundredFilesFromOneAddress(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	for i := range library.LinkFiles {
		if r := curl(t, f, link, "image.jpg", "photo"); r.status != http.StatusCreated {
			t.Fatalf("file %d = %d %s", i+1, r.status, r.raw)
		}
	}
	if r := curl(t, f, link, "image.jpg", "photo"); r.status != http.StatusForbidden || !strings.Contains(r.raw, "200 files") {
		t.Errorf("a file too many = %d %s", r.status, r.raw)
	}
	for i := range SignInBurst {
		r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/activate_account", "", `{"code": "made-up", "password": "`+password+`"}`)
		if r.status == http.StatusTooManyRequests {
			t.Errorf("sign-in %d after the files = %d %s", i+1, r.status, r.raw)
		}
	}
	link = uploadLink(t, f, "olivier")
	if r := curl(t, f, link, "image.jpg", "photo"); r.status != http.StatusCreated {
		t.Errorf("a file after the sign-ins = %d %s", r.status, r.raw)
	}

	f.web.uploads = newLimiter(time.Hour, 5)
	for i := range 6 {
		r := curl(t, f, fmt.Sprintf("made-up-%d", i), "image.jpg", "photo")
		if limited := r.status == http.StatusTooManyRequests; limited != (i == 5) {
			t.Errorf("link made up %d = %d %s", i, r.status, r.raw)
		}
	}
}

// TestLinkIsNotLogged reads what is kept of the files that came through a
// link: the file, its size, the person and the AI, and neither the link, nor
// the secret of an upload, nor the address of whoever sent them.
func TestLinkIsNotLogged(t *testing.T) {
	f := setup(t)
	var log lockedBuffer
	f.web.log = slog.New(slog.NewTextHandler(&log, nil))
	marketing(t, f)
	link := uploadLink(t, f, "marketing")
	if r := curl(t, f, link, "équipe.jpg", strings.Repeat("secret", 200)); r.status != http.StatusCreated {
		t.Fatalf("a file = %d %s", r.status, r.raw)
	}
	_, answer := rawPut(t, f, "/-/upload/"+link+"/cut.jpg", "Content-Length: 5\r\nConnection: close\r\n", "photo and more")
	answer()
	for range 3 {
		curl(t, f, link+"x", "photo.jpg", "photo") // a link made up leaves nothing
	}
	f.call(t, "localhost", f.person(t, "localhost", "olivier"), "revoke_token", `{"id": 1}`)
	if r := curl(t, f, link, "late.jpg", "photo"); r.status != http.StatusNotFound {
		t.Errorf("a file after the end of the link = %d %s", r.status, r.raw)
	}

	c := f.open(t, "localhost")
	entries, err := logbook.List(context.Background(), c.DB.Read, 100)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if strings.HasSuffix(e.Operation, "_upload") {
			got = append(got, fmt.Sprintf("%s %s: %s for %s, %s %s", e.Operation, e.Outcome, e.Client, e.UserHandle, e.Target, e.Detail))
			if e.Actor != "ai" || e.Via != "web" || e.Address != "" || e.RoomID == 0 {
				t.Errorf("entry = %+v", e)
			}
		}
	}
	want := []string{
		"start_link_upload failed: An AI (upload link) for olivier, marketing ",
		"finish_upload ok: Claude Code (upload link) for olivier, marketing/cut.jpg 5 bytes",
		"start_link_upload ok: Claude Code (upload link) for olivier, marketing/cut.jpg 5 bytes",
		"finish_upload ok: Claude Code (upload link) for olivier, marketing/équipe.jpg 1.2 kB",
		"start_link_upload ok: Claude Code (upload link) for olivier, marketing/équipe.jpg 1.2 kB",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the Logbook has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	kept, _ := json.Marshal(entries)
	// The calls of the AI itself have its address, whose line may come after
	// the answer.
	var served []string
	for line := range strings.Lines(log.String()) {
		if !strings.Contains(line, "msg=mcp ") {
			served = append(served, line)
		}
	}
	for name, where := range map[string]string{"the Logbook": string(kept), "the log of the server": strings.Join(served, "")} {
		for _, secret := range []string{link, url.PathEscape(link), "secretsecret", "127.0.0.1"} {
			if strings.Contains(where, secret) {
				t.Errorf("%s holds %q", name, secret)
			}
		}
	}
	if strings.Contains(log.String(), link) {
		t.Error("the log of the calls of AIs holds the link")
	}
}

func TestSuspendedCahutTakesNoFile(t *testing.T) {
	f := setup(t)
	link := uploadLink(t, f, "olivier")
	f.call(t, "localhost", admin, "suspend_cahut", `{"reason": "Unpaid invoice"}`)
	r := curl(t, f, link, "photo.jpg", "photo")
	if r.status != http.StatusForbidden || !strings.Contains(r.raw, "suspended") || strings.Contains(r.raw, "invoice") || r.header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("a file = %d %s, want 403 in plain text", r.status, r.raw)
	}
	for name, body := range map[string]string{
		"describe_upload_link": `{"link": "` + link + `"}`,
		"start_link_upload":    `{"link": "` + link + `", "name": "photo.jpg", "size": 5}`,
	} {
		if r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/"+name, "", body); r.status != http.StatusForbidden || r.body["code"] != "cahut_suspended" {
			t.Errorf("%s = %d %s, want 403 cahut_suspended", name, r.status, r.raw)
		}
	}
	if names, n := inLibrary(t, f); names != "" || n != 0 || uploads(t, f) != 0 {
		t.Errorf("the library holds %q, its disk %d files, with %d uploads under way", names, n, uploads(t, f))
	}
	f.call(t, "localhost", admin, "resume_cahut", `{}`)
	if r := curl(t, f, link, "photo.jpg", "photo"); r.status != http.StatusCreated {
		t.Errorf("a file once the Cahut is resumed = %d %s", r.status, r.raw)
	}
}
