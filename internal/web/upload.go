package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"cahut.cloud/internal/library"
	"cahut.cloud/internal/operation"
)

// The bytes of a file come in parts, outside the registry of operations:
// they change nothing that anyone sees, since the file enters the library
// when finish_upload ends its upload. A part carries the secret of the
// upload in its address, and no session. See
// docs/adr/0067-a-library-of-files-in-each-room.md.

// UploadPartPath is where the parts of an upload go, followed by its secret.
const UploadPartPath = "/-/upload-part/"

// The calls that send files are limited by address: a burst of UploadBurst,
// then one every UploadEvery. 200 photos make 600.
const (
	UploadBurst = 2000
	UploadEvery = 100 * time.Millisecond
)

// UploadPatience is how long the server waits for the next bytes of a part.
// A part that goes on may take longer than any other request.
const UploadPatience = time.Minute

// uploadState answers a call about the parts of an upload: how many bytes
// the Cahut holds, where the next part starts, and what went wrong if
// something did.
type uploadState struct {
	Received int64  `json:"received"`
	Error    string `json:"error,omitempty"`
	Code     string `json:"code,omitempty"`
	Values   any    `json:"values,omitempty"`
}

// registerUploads adds the routes of the parts to the mux of the Windows.
func (s *Server) registerUploads() {
	s.uploads = newLimiter(UploadEvery, UploadBurst)
	s.patience = UploadPatience
	s.mux.HandleFunc("GET "+UploadPartPath+"{upload}", s.serveReceived)
	s.mux.HandleFunc("PUT "+UploadPartPath+"{upload}", s.receivePart)
	s.mux.HandleFunc("PUT "+UploadPartPath+"{upload}/thumbnail", s.receiveThumbnail)
}

// serveReceived says where an upload stands, for its sender to go on.
func (s *Server) serveReceived(w http.ResponseWriter, r *http.Request) {
	if !s.admitUpload(w, r) {
		return
	}
	c := siteOf(r).cahut
	received, err := c.Library.Received(r.Context(), c.DB, r.PathValue("upload"))
	s.answerUpload(w, r, received, err)
}

// receivePart adds the body of the request to an upload, from the offset
// that it gives.
func (s *Server) receivePart(w http.ResponseWriter, r *http.Request) {
	if !s.admitUpload(w, r) {
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		apiError(w, http.StatusBadRequest, "offset: give the number of bytes that the Cahut received, from which this part goes on")
		return
	}
	c, body := siteOf(r).cahut, s.patientBody(w, r)
	defer body.close()
	received, err := c.Library.Receive(r.Context(), c.DB, r.PathValue("upload"), offset, body)
	s.answerUpload(w, r, received, body.explain(err))
}

// receiveThumbnail takes the first image of a video, which the server
// cannot draw.
func (s *Server) receiveThumbnail(w http.ResponseWriter, r *http.Request) {
	if !s.admitUpload(w, r) {
		return
	}
	c, body := siteOf(r).cahut, s.patientBody(w, r)
	defer body.close()
	err := body.explain(c.Library.ReceiveThumbnail(r.Context(), c.DB, r.PathValue("upload"), body))
	received, gone := c.Library.Received(r.Context(), c.DB, r.PathValue("upload"))
	if err == nil {
		err = gone
	}
	s.answerUpload(w, r, received, err)
}

// admitUpload sets the headers of the answer, those of the API, and counts
// the call. It answers itself, and returns false, an address that makes too
// many.
func (s *Server) admitUpload(w http.ResponseWriter, r *http.Request) bool {
	setAPIHeaders(w)
	if !s.uploads.allow(clientKey(r)) {
		apiRefusal(w, http.StatusTooManyRequests, errAddressLimit)
		return false
	}
	return true
}

// answerUpload says where an upload stands, and what err stopped, if
// anything.
func (s *Server) answerUpload(w http.ResponseWriter, r *http.Request, received int64, err error) {
	state, status := uploadState{Received: received}, http.StatusOK
	var refusal *operation.Refusal
	switch {
	case err == nil:
	case errors.Is(err, library.ErrOffset), errors.Is(err, library.ErrBusy):
		state.Error, status = err.Error(), http.StatusConflict
	case errors.Is(err, errBodyCut):
		state.Error, status = err.Error(), http.StatusBadRequest
	case errors.Is(err, errStopping):
		state.Error, status = err.Error(), http.StatusServiceUnavailable
	case operation.Public(err):
		state.Error, status = err.Error(), apiStatus(err)
		if errors.As(err, &refusal) {
			state.Code, state.Values = refusal.Code, refusal.Values
		}
	default:
		if !errors.Is(err, context.Canceled) { // the sender left
			s.log.Error("receive a file", "cahut", siteOf(r).cahut.Domain, "error", err)
		}
		state.Error, status = "Internal error.", http.StatusInternalServerError
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(state)
}

// What cuts a part: its sender, whose connection broke or fell silent and
// who may still hear it, or the server.
var (
	errBodyCut  = errors.New("the part stopped before its end: go on from received")
	errStopping = errors.New("the server is stopping: go on from received in a moment")
)

// patientBody is the body of a part. The server gives each request a time
// to arrive whole; a part has as long as it takes, provided that its bytes
// keep coming, and that the server does not stop: a slow part would hold it
// back.
type patientBody struct {
	body     io.Reader
	conn     *http.ResponseController
	patience time.Duration
	err      error       // what cut the body before its end
	forget   func() bool // stops waiting for the end of the server

	mu       sync.Mutex
	stopping bool // the server cut the body
	closed   bool // the request is over, and its connection may serve another
}

func (s *Server) patientBody(w http.ResponseWriter, r *http.Request) *patientBody {
	b := &patientBody{body: r.Body, conn: http.NewResponseController(w), patience: s.patience}
	b.wait()
	b.forget = context.AfterFunc(s.streams, b.stop)
	return b
}

// wait gives the next bytes their time to come. A connection that takes no
// deadline, as in some tests, keeps that of the server.
func (b *patientBody) wait() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.stopping {
		_ = b.conn.SetReadDeadline(time.Now().Add(b.patience))
	}
}

// stop cuts the body, even while it is read, for the server stops.
func (b *patientBody) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.stopping = true
		_ = b.conn.SetReadDeadline(time.Now().Add(-time.Second))
	}
}

// close is called before the handler of the request returns: its connection
// may not be touched after that.
func (b *patientBody) close() {
	b.forget()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
}

func (b *patientBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	switch {
	case err == nil && n > 0:
		b.wait()
	case err != nil && !errors.Is(err, io.EOF):
		b.err = err
	}
	return n, err
}

// explain returns err, the error of what read the body, or what cut the
// body when that is what failed: nothing is wrong with the library then.
func (b *patientBody) explain(err error) error {
	if err == nil || b.err == nil || !errors.Is(err, b.err) {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopping {
		return errStopping
	}
	return errBodyCut
}
