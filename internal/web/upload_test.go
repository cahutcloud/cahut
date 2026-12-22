package web

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cahut.cloud/internal/address"
	"cahut.cloud/internal/library"
	"cahut.cloud/internal/logbook"
)

const mib = 1 << 20

// startUpload starts an upload of size bytes over the API, with the session
// of its person, and returns its secret.
func startUpload(t *testing.T, f *fixture, session, name string, size int) string {
	t.Helper()
	r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/start_upload", session, fmt.Sprintf(`{"name": %q, "size": %d}`, name, size))
	if r.status != http.StatusOK || r.body["part_size"] != float64(library.PartSize) {
		t.Fatalf("start_upload = %d %s", r.status, r.raw)
	}
	return r.body["upload"].(string)
}

// sendPart sends a part of an upload, as whoever holds its secret, with no
// session.
func sendPart(t *testing.T, f *fixture, upload string, offset int, part string) apiResponse {
	t.Helper()
	return call(t, f, f.ts, http.MethodPut, "localhost", fmt.Sprintf("/-/upload-part/%s?offset=%d", upload, offset), "", part)
}

// received asks where an upload stands.
func received(t *testing.T, f *fixture, upload string) int {
	t.Helper()
	r := call(t, f, f.ts, http.MethodGet, "localhost", "/-/upload-part/"+upload, "", "")
	n, ok := r.body["received"].(float64)
	if r.status != http.StatusOK || !ok {
		t.Fatalf("GET /-/upload-part/ = %d %s", r.status, r.raw)
	}
	return int(n)
}

// waitFor waits until an upload stands at n bytes, once a part was cut or
// while it arrives.
func waitFor(t *testing.T, f *fixture, upload string, n int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); received(t, f, upload) != n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("received = %d after 10 seconds, want %d", received(t, f, upload), n)
		}
	}
}

func finishUpload(t *testing.T, f *fixture, upload string) apiResponse {
	t.Helper()
	return call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/finish_upload", "", `{"upload": "`+upload+`"}`)
}

// onDisk returns the file that the library of the Cahut at localhost holds,
// alone.
func onDisk(t *testing.T, f *fixture) []byte {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(f.open(t, "localhost").Library.Dir(), "*"))
	if len(files) != 1 {
		t.Fatalf("%d files in the library, want one", len(files))
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// aPhoto returns n bytes, no two parts of which are the same.
func aPhoto(n int) string {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		sum := sha256.Sum256([]byte{byte(i), byte(i >> 8), byte(i >> 16)})
		b.Write(sum[:])
	}
	return string(b.Bytes()[:n])
}

// TestUploadOverHTTP cuts a part on its way, as a phone that loses its
// network does, asks where the upload stands, and goes on.
func TestUploadOverHTTP(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	photo := aPhoto(4 * mib)
	upload := startUpload(t, f, camille, "photo.jpg", len(photo))

	conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", f.ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "PUT /-/upload-part/%s?offset=0 HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n", upload, len(photo))
	if _, err := io.WriteString(conn, photo[:3*mib]); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	waitFor(t, f, upload, 3145728)

	// An upload goes on from where it stands, and nowhere else. The server
	// may still hold the part that was cut, for a moment.
	for _, offset := range []int{0, 4 * mib} {
		if r := sendPart(t, f, upload, offset, "photo"); r.status != http.StatusConflict || r.body["received"] != 3145728.0 || r.body["error"] == "" {
			t.Errorf("a part at %d = %d %s, want 409 and 3145728", offset, r.status, r.raw)
		}
	}
	for _, offset := range []string{"", "?offset=", "?offset=-1", "?offset=one"} {
		if r := call(t, f, f.ts, http.MethodPut, "localhost", "/-/upload-part/"+upload+offset, "", "photo"); r.status != http.StatusBadRequest {
			t.Errorf("a part at %q = %d %s, want 400", offset, r.status, r.raw)
		}
	}
	if r := finishUpload(t, f, upload); r.status != http.StatusBadRequest || r.body["code"] != "upload_incomplete" ||
		!strings.Contains(r.raw, "3145728 of 4194304 bytes received") || !strings.Contains(r.raw, `"values":{"received":3145728,"size":4194304}`) {
		t.Errorf("finish_upload too early = %d %s", r.status, r.raw)
	}
	r := sendPart(t, f, upload, 3*mib, photo[3*mib:])
	for ; r.status == http.StatusConflict; r = sendPart(t, f, upload, 3*mib, photo[3*mib:]) {
		time.Sleep(5 * time.Millisecond)
	}
	if r.status != http.StatusOK || r.body["received"] != float64(len(photo)) {
		t.Fatalf("the rest = %d %s", r.status, r.raw)
	}
	if r.header.Get("Content-Type") != "application/json" || r.header.Get("Cache-Control") != "no-store" || r.header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("the headers of a part: %v", r.header)
	}
	if r := finishUpload(t, f, upload); r.status != http.StatusOK || r.body["file"] != "camille/photo.jpg" || r.body["size"] != float64(len(photo)) {
		t.Fatalf("finish_upload = %d %s", r.status, r.raw)
	}
	if !bytes.Equal(onDisk(t, f), []byte(photo)) {
		t.Error("the file of the library is not the one that was sent")
	}

	// It ended: its secret sends nothing more.
	for _, r := range []apiResponse{
		call(t, f, f.ts, http.MethodGet, "localhost", "/-/upload-part/"+upload, "", ""),
		sendPart(t, f, upload, 0, "photo"),
		call(t, f, f.ts, http.MethodPut, "localhost", "/-/upload-part/"+upload+"/thumbnail", "", "jpeg"),
	} {
		if r.status != http.StatusNotFound || r.body["code"] != "upload_ended" {
			t.Errorf("after the end of the upload: %d %s, want 404 upload_ended", r.status, r.raw)
		}
	}
	// Nor does it open anything in another Cahut.
	if r := call(t, f, f.ts, http.MethodPost, "beta.localhost", "/console/api/finish_upload", "", `{"upload": "`+upload+`"}`); r.status != http.StatusNotFound {
		t.Errorf("finish_upload in another Cahut = %d %s", r.status, r.raw)
	}
}

func TestThumbnailOverHTTP(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	upload := startUpload(t, f, camille, "clip.mov", 5)
	send := func(body string) apiResponse {
		return call(t, f, f.ts, http.MethodPut, "localhost", "/-/upload-part/"+upload+"/thumbnail", "", body)
	}
	if r := send(strings.Repeat("x", 512<<10+1)); r.status != http.StatusBadRequest {
		t.Errorf("a thumbnail too large = %d %s", r.status, r.raw)
	}
	if r := send("jpeg"); r.status != http.StatusOK || r.body["received"] != 0.0 {
		t.Errorf("a thumbnail = %d %s, want where the upload stands", r.status, r.raw)
	}
}

// TestSenderClosesItsSide sends files whose client closes its side of the
// connection after the last byte, and reads the answer: over HTTP/1.1, the
// server then holds the request for canceled, though it arrived whole.
func TestSenderClosesItsSide(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	send := func(path, body string) apiResponse {
		conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", f.ts.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "PUT %s HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n%s", path, len(body), body)
		if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		r := apiResponse{status: resp.StatusCode, raw: string(raw)}
		_ = json.Unmarshal(raw, &r.body)
		return r
	}
	// The server sees the end of the client a moment sooner or later: one
	// file would not always tell.
	photo := aPhoto(50_000)
	for range 20 {
		upload := startUpload(t, f, camille, "clip.mov", len(photo))
		if r := send("/-/upload-part/"+upload+"/thumbnail", "jpeg"); r.status != http.StatusOK || r.body["received"] != 0.0 {
			t.Fatalf("a thumbnail = %d %s, want 200", r.status, r.raw)
		}
		if r := send("/-/upload-part/"+upload+"?offset=0", photo); r.status != http.StatusOK || r.body["received"] != 50000.0 {
			t.Fatalf("a part = %d %s, want 200 and 50000", r.status, r.raw)
		}
	}
}

// slowPart sends a part of an upload that the test writes as it goes. It
// returns where to write it, and the status and the body of the answer.
func slowPart(t *testing.T, f *fixture, c *http.Client, url, upload string, size int) (*io.PipeWriter, <-chan apiResponse) {
	t.Helper()
	body, phone := io.Pipe()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPut, fmt.Sprintf("%s/-/upload-part/%s?offset=%d", url, upload, received(t, f, upload)), body)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = int64(size)
	answer := make(chan apiResponse, 1)
	go func() {
		resp, err := c.Do(req)
		if err != nil {
			answer <- apiResponse{raw: err.Error()}
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		r := apiResponse{status: resp.StatusCode, proto: resp.Proto, raw: string(raw)}
		_ = json.Unmarshal(raw, &r.body)
		answer <- r
	}()
	return phone, answer
}

// TestUploadHoldsNoWriteConnection has the Cahut work while a part arrives,
// and refuses a second one.
func TestUploadHoldsNoWriteConnection(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	photo := aPhoto(256 << 10)
	upload := startUpload(t, f, camille, "photo.jpg", len(photo))
	phone, answer := slowPart(t, f, f.client("localhost", ""), f.ts.URL, upload, len(photo))
	if _, err := io.WriteString(phone, photo[:128<<10]); err != nil {
		t.Fatal(err)
	}
	for received(t, f, upload) == 0 {
		time.Sleep(time.Millisecond)
	}

	done := make(chan apiResponse, 1)
	go func() {
		done <- call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/create_room", camille, `{"title": "Marketing"}`)
	}()
	select {
	case r := <-done:
		if r.status != http.StatusOK {
			t.Errorf("create_room during a part = %d %s", r.status, r.raw)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("create_room waits for the part to arrive")
	}
	if r := sendPart(t, f, upload, 0, "photo"); r.status != http.StatusConflict || r.body["received"].(float64) == 0 {
		t.Errorf("a second part during the first = %d %s, want 409 and what arrived", r.status, r.raw)
	}

	if _, err := io.WriteString(phone, photo[128<<10:]); err != nil {
		t.Fatal(err)
	}
	phone.Close()
	if r := <-answer; r.status != http.StatusOK || r.body["received"] != float64(len(photo)) {
		t.Errorf("the first part = %d %s", r.status, r.raw)
	}
	if r := finishUpload(t, f, upload); r.status != http.StatusOK || !bytes.Equal(onDisk(t, f), []byte(photo)) {
		t.Errorf("finish_upload = %d %s", r.status, r.raw)
	}
}

// TestUploadOutlivesTheReadTimeout sends parts slower than the time that the
// server gives a request: one that goes on arrives whole, and one that falls
// silent is cut, so that the phone that lost its network sends it again.
func TestUploadOutlivesTheReadTimeout(t *testing.T) {
	f := setup(t)
	f.web.patience = 500 * time.Millisecond
	camille := activate(t, f, f.ts, "camille", false)
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(proto, func(t *testing.T) {
			ts := httptest.NewUnstartedServer(f.web)
			ts.Config.ReadTimeout = 200 * time.Millisecond
			ts.EnableHTTP2 = proto == "HTTP/2.0"
			ts.StartTLS()
			defer ts.Close()
			client := &http.Client{Transport: rewrite{host: "localhost", next: ts.Client().Transport}}
			if resp, err := client.Get(ts.URL + "/-/healthz"); err != nil || resp.Proto != proto { //nolint:noctx // a check of the test itself
				t.Fatalf("the server speaks %v (%v), want %s", resp, err, proto)
			} else {
				resp.Body.Close()
			}

			photo := aPhoto(40 * 8 << 10)
			upload := startUpload(t, f, camille, "photo.jpg", len(photo))
			phone, answer := slowPart(t, f, client, ts.URL, upload, len(photo))
			for at := 0; at < len(photo); at += 8 << 10 {
				if _, err := io.WriteString(phone, photo[at:at+8<<10]); err != nil {
					t.Fatalf("the server cut a part that goes on, at %d bytes: %v, %+v", at, err, <-answer)
				}
				time.Sleep(25 * time.Millisecond)
			}
			phone.Close()
			if r := <-answer; r.status != http.StatusOK || r.body["received"] != float64(len(photo)) {
				t.Errorf("a part of one second = %d %s", r.status, r.raw)
			}

			upload = startUpload(t, f, camille, "photo.jpg", len(photo))
			phone, answer = slowPart(t, f, client, ts.URL, upload, len(photo))
			if _, err := io.WriteString(phone, photo[:64<<10]); err != nil {
				t.Fatal(err)
			}
			select {
			case r := <-answer:
				if r.status != http.StatusBadRequest || r.body["received"] == nil {
					t.Errorf("a part that fell silent = %d %s, want 400 and what arrived", r.status, r.raw)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the server waits for a part that fell silent")
			}
			phone.Close()
			at := received(t, f, upload)
			if r := sendPart(t, f, upload, at, photo[at:]); r.status != http.StatusOK || r.body["received"] != float64(len(photo)) {
				t.Errorf("the rest of a part that fell silent = %d %s", r.status, r.raw)
			}
		})
	}
}

// listening returns the address of srv on ln, a client that reaches it, and
// what has it listen: in the clear over HTTP/1.1, or with TLS over HTTP/2.
func listening(t *testing.T, srv *http.Server, ln net.Listener, http2 bool) (url string, client http.RoundTripper, listen func() error) {
	t.Helper()
	if !http2 {
		return "http://" + ln.Addr().String(), &http.Transport{}, func() error { return srv.Serve(ln) }
	}
	// The certificate of another server for tests, and a client that trusts
	// it.
	ts := httptest.NewUnstartedServer(nil)
	ts.EnableHTTP2 = true
	ts.StartTLS()
	t.Cleanup(ts.Close)
	srv.TLSConfig = &tls.Config{Certificates: ts.TLS.Certificates, MinVersion: tls.VersionTLS12}
	return "https://" + ln.Addr().String(), ts.Client().Transport, func() error { return srv.ServeTLS(ln, "", "") }
}

// TestShutdownDuringAPart stops the server while a part arrives: it stops at
// once and cleanly, as an update asks, and the upload goes on afterwards.
func TestShutdownDuringAPart(t *testing.T) {
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(proto, func(t *testing.T) { testShutdownDuringAPart(t, proto == "HTTP/2.0") })
	}
}

func testShutdownDuringAPart(t *testing.T, http2 bool) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	photo := aPhoto(256 << 10)
	upload := startUpload(t, f, camille, "photo.jpg", len(photo))
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := f.web.httpServer(ln.Addr().String(), f.web)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	url, transport, listen := listening(t, srv, ln, http2)
	go func() { done <- f.web.serve(ctx, srv, listen) }()

	client := &http.Client{Transport: rewrite{host: "localhost", next: transport}}
	defer client.CloseIdleConnections()
	phone, answer := slowPart(t, f, client, url, upload, len(photo))
	if _, err := io.WriteString(phone, photo[:128<<10]); err != nil {
		t.Fatal(err)
	}
	for received(t, f, upload) == 0 {
		time.Sleep(time.Millisecond)
	}
	stop()
	begun := time.Now()
	select {
	case err := <-done:
		if err != nil || time.Since(begun) > 3*time.Second {
			t.Errorf("the server stopped after %v: %v", time.Since(begun), err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the server waits for the part")
	}
	if r := <-answer; r.status != http.StatusServiceUnavailable || r.body["received"] == nil || (r.proto == "HTTP/2.0") != http2 {
		t.Errorf("the part = %d %s, want 503 and what arrived", r.status, r.raw)
	}
	phone.Close()

	// The server that starts again reads the same disk and the same
	// database.
	again := New(f.srv, f.web.cfg, f.web.log)
	t.Cleanup(func() { again.Close() })
	f.web, f.ts = again, httptest.NewServer(again)
	t.Cleanup(f.ts.Close)
	at := received(t, f, upload)
	if r := sendPart(t, f, upload, at, photo[at:]); at == 0 || r.status != http.StatusOK {
		t.Fatalf("the rest, from %d = %d %s", at, r.status, r.raw)
	}
	if r := finishUpload(t, f, upload); r.status != http.StatusOK || !bytes.Equal(onDisk(t, f), []byte(photo)) {
		t.Errorf("finish_upload = %d %s", r.status, r.raw)
	}
}

// TestSuspendedCahutRefusesParts checks that whoever sends a file to a
// suspended Cahut reads why it stops, in JSON as ever, before anything else.
func TestSuspendedCahutRefusesParts(t *testing.T) {
	f := setup(t)
	camille := activate(t, f, f.ts, "camille", false)
	upload := startUpload(t, f, camille, "photo.jpg", 5)
	if r := sendPart(t, f, upload, 0, "phot"); r.status != http.StatusOK {
		t.Fatalf("a part = %d %s", r.status, r.raw)
	}
	if _, err := f.open(t, "localhost").Registry.Invoke(context.Background(), "suspend_cahut", admin, []byte(`{"reason": "Unpaid invoice"}`)); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]apiResponse{
		"a part":                sendPart(t, f, upload, 4, "o"),
		"where it stands":       call(t, f, f.ts, http.MethodGet, "localhost", "/-/upload-part/"+upload, "", ""),
		"a thumbnail":           call(t, f, f.ts, http.MethodPut, "localhost", "/-/upload-part/"+upload+"/thumbnail", "", "jpeg"),
		"a part of nobody":      sendPart(t, f, "made-up", 0, "photo"),
		"the end, too early":    finishUpload(t, f, upload),
		"the end of nobody's":   finishUpload(t, f, "made-up"),
		"the end that gives up": call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/cancel_upload", "", `{"upload": "`+upload+`"}`),
	} {
		if r.status != http.StatusForbidden || r.body["code"] != "cahut_suspended" || r.header.Get("Content-Type") != "application/json" {
			t.Errorf("%s = %d %s, want 403 cahut_suspended in JSON", name, r.status, r.raw)
		}
	}
	// Nothing else opens under that path.
	for _, path := range []string{"/-/upload-part/", "/-/upload-part/a/b/c"} {
		if resp, body := f.get(t, "localhost", http.MethodGet, path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d %s, want 404", path, resp.StatusCode, body)
		}
	}
	if _, err := f.open(t, "localhost").Registry.Invoke(context.Background(), "resume_cahut", admin, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if r := sendPart(t, f, upload, 4, "o"); r.status != http.StatusOK {
		t.Errorf("a part once the Cahut is resumed = %d %s", r.status, r.raw)
	}
	if r := finishUpload(t, f, upload); r.status != http.StatusOK {
		t.Errorf("finish_upload once the Cahut is resumed = %d %s", r.status, r.raw)
	}
}

// TestMadeUpUploadsAreNotLogged checks that the secrets that someone makes
// up are refused, and leave nothing in the Logbook, which they would fill.
func TestMadeUpUploadsAreNotLogged(t *testing.T) {
	f := setup(t)
	made := strings.Repeat("a", 52)
	for _, r := range []apiResponse{
		finishUpload(t, f, made),
		call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/cancel_upload", "", `{"upload": "`+made+`"}`),
		sendPart(t, f, made, 0, "photo"),
		call(t, f, f.ts, http.MethodGet, "localhost", "/-/upload-part/"+made, "", ""),
		call(t, f, f.ts, http.MethodPut, "localhost", "/-/upload-part/"+made+"/thumbnail", "", "jpeg"),
	} {
		if r.status != http.StatusNotFound || r.body["code"] != "upload_ended" {
			t.Errorf("a secret made up = %d %s, want 404 upload_ended", r.status, r.raw)
		}
	}
	// Nor does a call that holds no secret at all.
	if r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/finish_upload", "", `{"secret": 1}`); r.status != http.StatusBadRequest {
		t.Errorf("a call without an upload = %d %s", r.status, r.raw)
	}
	entries, err := logbook.List(context.Background(), f.open(t, "localhost").DB.Read, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Operation, "_upload") {
			t.Errorf("in the Logbook: %+v", e)
		}
	}
	// start_upload takes a session.
	if r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/start_upload", "", `{"name": "photo.jpg", "size": 5}`); r.status != http.StatusUnauthorized {
		t.Errorf("start_upload without a session = %d %s", r.status, r.raw)
	}
}

// TestUploadsHaveTheirOwnLimit checks that sending many files does not spend
// the sign-ins of an address, nor the other way round, and has a limit.
func TestUploadsHaveTheirOwnLimit(t *testing.T) {
	f := setup(t)
	f.web.uploads = newLimiter(time.Hour, 3*SignInBurst)
	for i := range SignInBurst {
		if r := finishUpload(t, f, "made-up"); r.status != http.StatusNotFound {
			t.Fatalf("finish_upload %d = %d %s", i, r.status, r.raw)
		}
		if r := sendPart(t, f, "made-up", 0, "photo"); r.status != http.StatusNotFound {
			t.Fatalf("part %d = %d %s", i, r.status, r.raw)
		}
	}
	for i := range SignInBurst + 1 {
		r := call(t, f, f.ts, http.MethodPost, "localhost", "/console/api/activate_account", "", `{"code": "made-up", "password": "`+password+`"}`)
		if limited := r.status == http.StatusTooManyRequests; limited != (i == SignInBurst) {
			t.Errorf("sign-in %d after the files = %d %s", i, r.status, r.raw)
		}
	}
	for i := range SignInBurst + 1 {
		r := call(t, f, f.ts, http.MethodGet, "localhost", "/-/upload-part/made-up", "", "")
		if limited := r.status == http.StatusTooManyRequests && r.body["code"] == "too_many_attempts_from_address"; limited != (i == SignInBurst) {
			t.Errorf("call %d for a file after the sign-ins = %d %s", i, r.status, r.raw)
		}
	}
}

// The service erases, in every Cahut, the files that a crash left in its
// library without a row, a day after they came.
func TestForgetUploadsOfEveryCahut(t *testing.T) {
	f := setup(t)
	now := time.Now()
	left := map[string]string{}
	for _, domain := range []string{"localhost", "beta.localhost"} {
		dir := f.open(t, domain).Library.Dir()
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		left[domain] = filepath.Join(dir, address.NewID())
		if err := os.WriteFile(left[domain], []byte("half a photo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.web.ForgetUploads(context.Background(), now.Add(library.UploadTTL-time.Hour))
	for domain, p := range left {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a file of 23 hours in %s: %v", domain, err)
		}
	}
	f.web.ForgetUploads(context.Background(), now.Add(library.UploadTTL+time.Hour))
	for domain, p := range left {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a file of 25 hours in %s is still there: %v", domain, err)
		}
	}
}

// The service erases, in every Cahut, the folders of Windows that a crash
// left without a row, a day after they were written.
func TestSweepWindowsOfEveryCahut(t *testing.T) {
	f := setup(t)
	now := time.Now()
	left := map[string]string{}
	for _, domain := range []string{"localhost", "beta.localhost"} {
		left[domain] = f.open(t, domain).Windows.Dir(1, 1)
		if err := os.MkdirAll(left[domain], 0o750); err != nil {
			t.Fatal(err)
		}
	}
	f.web.SweepWindows(context.Background(), now.Add(23*time.Hour))
	for domain, p := range left {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a folder of 23 hours in %s: %v", domain, err)
		}
	}
	f.web.SweepWindows(context.Background(), now.Add(25*time.Hour))
	for domain, p := range left {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a folder of 25 hours in %s is still there: %v", domain, err)
		}
	}
}
