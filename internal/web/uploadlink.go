package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"cahut.cloud/internal/library"
	"cahut.cloud/internal/operation"
	"cahut.cloud/internal/settings"
)

// An AI with a shell sends a file through its upload link in one request,
// PUT /-/upload/<link>/<name>, as curl -T does. It reads the answer: a
// sentence, in plain text. The link is in the address: no log, no redirect
// and no page holds it, and the route grants no CORS access, so that no page
// of a Window sends a file with a link that it was given. The page of the
// link sends its files in parts, as the console does. See
// docs/adr/0067-a-library-of-files-in-each-room.md.

// What stopped a file that came in one request, which starts again from its
// beginning: nothing stays of it.
var (
	errFileCut      = errors.New("the file stopped before its end, and nothing was kept of it: send it again")
	errFileStopping = errors.New("the server is stopping, and nothing was kept of this file: send it again in a moment")
)

// receiveFile answers every request under library.LinkPrefix. The mux of the
// Windows does not see them: it would redirect a name such as "..", and
// answer a link that it does not know with the page of a Window.
func (s *Server) receiveFile(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	say := func(status int, text string) {
		w.WriteHeader(status)
		fmt.Fprintln(w, text) //nolint:gosec // plain text, which nosniff keeps so, in a sandbox
	}
	link, name, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, library.LinkPrefix), "/")
	switch {
	case r.Method != http.MethodPut:
		// The preflight of a page too, which reads here that it may not.
		w.Header().Set("Allow", http.MethodPut)
		say(http.StatusMethodNotAllowed, "this address takes a file with PUT, as curl -T sends it")
		return
	case !s.uploads.allow(clientKey(r)):
		say(http.StatusTooManyRequests, errAddressLimit.Error())
		return
	case link != "" && name == "":
		say(http.StatusBadRequest, "the address ends with the name of the file: keep the final slash of send_to, and curl -T adds the name")
		return
	case r.ContentLength < 0:
		say(http.StatusLengthRequired, "give the size of the file, in Content-Length: curl -T gives that of a file, and not that of its standard input")
		return
	case r.Header.Get("Content-Range") != "":
		say(http.StatusBadRequest, "send the whole file: this address does not go on from a part of it")
		return
	}
	c := siteOf(r).cahut
	added, err := s.sendThrough(w, r, library.StartLinkInput{Link: link, Name: name, Size: r.ContentLength})
	switch {
	case err == nil:
		say(http.StatusCreated, receivedText(added))
	case errors.Is(err, errFileCut):
		say(http.StatusBadRequest, err.Error())
	case errors.Is(err, errFileStopping):
		say(http.StatusServiceUnavailable, err.Error())
	case operation.Public(err):
		say(apiStatus(err), err.Error())
	default:
		s.log.Error("receive a file through an upload link", "cahut", c.Domain, "error", err)
		say(http.StatusInternalServerError, "Internal error. An administrator can find it in the Logbook.")
	}
}

// receivedText says that a file arrived, and how to place it. An AI copies the
// reference from it, so that it stands there as it is: written as a string of
// Go or of JSON, an emoji that joins several others would open no file. A name
// holds no end of line, nor anything that does not show but what joins
// letters: see library.cleanName. It may hold quotes, and say something: the
// quotes around it say where it ends, or the line when it has some itself.
func receivedText(added library.Added) string {
	text := "received, " + settings.Bytes(added.Size) + "."
	if added.Located {
		text += " It may still say where it was taken."
	}
	ref := added.File.File
	if strings.Contains(ref, `"`) {
		return "The file is " + text + " Place it with from_file, which takes the whole next line:\n" + ref
	}
	return `"` + path.Base(ref) + `" ` + text + ` Place it with from_file "` + ref + `".`
}

// sendThrough puts the body of the request in the library of the Room of an
// upload link: it starts an upload, sends it and ends it, as the page of the
// link does, or cancels it, so that a file that stops holds no place.
//
// The context of the request ends while the file is cleaned, when its sender
// closes their side of the connection after the last byte, or when a minute
// passes without a byte more to read. The work goes on without it.
func (s *Server) sendThrough(w http.ResponseWriter, r *http.Request, in library.StartLinkInput) (library.Added, error) {
	ctx, c := context.WithoutCancel(r.Context()), siteOf(r).cahut
	actor := operation.Actor{Kind: operation.Visitor, Via: "web", Domain: c.Domain, Address: clientKey(r)}
	out, err := c.Registry.Invoke(ctx, "start_link_upload", actor, mustJSON(in))
	if err != nil {
		return library.Added{}, err
	}
	upload := out.(library.Started).Upload
	body := s.patientBody(w, r)
	defer body.close()
	_, err = c.Library.Receive(ctx, c.DB, upload, 0, body)
	switch err = body.explain(err); {
	case errors.Is(err, errBodyCut):
		err = errFileCut
	case errors.Is(err, errStopping):
		err = errFileStopping
	}
	var left error
	if err != nil {
		left = c.Library.GiveUp(ctx, c.Registry, actor, upload, err)
	} else {
		if out, err = c.Registry.Invoke(ctx, "finish_upload", actor, mustJSON(library.FinishInput{Upload: upload})); err == nil {
			return out.(library.Added), nil
		}
		_, left = c.Registry.Invoke(ctx, "cancel_upload", actor, mustJSON(library.CancelInput{Upload: upload}))
	}
	if left != nil && !operation.Public(left) {
		s.log.Error("cancel a file that stopped", "cahut", c.Domain, "error", left)
	}
	return library.Added{}, err
}
