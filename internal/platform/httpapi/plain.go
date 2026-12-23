package httpapi

import (
	"bytes"
	"cmp"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

// PlainText serves the JSON of next fit to be shown: plaintext.JSON over the whole
// response. It holds the response back until next returns, so it is not for streams.
func PlainText(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		held := &heldResponse{ResponseWriter: w}
		next.ServeHTTP(held, r)

		body := plaintext.JSON(held.body.Bytes())

		w.Header().Del("Content-Length") // of the text before
		w.WriteHeader(cmp.Or(held.status, http.StatusOK))

		_, _ = w.Write(body)
	})
}

type heldResponse struct {
	http.ResponseWriter

	status int
	body   bytes.Buffer
}

// WriteHeader takes the first status, as net/http does.
func (h *heldResponse) WriteHeader(code int) { h.status = cmp.Or(h.status, code) }

func (h *heldResponse) Write(p []byte) (int, error) {
	h.WriteHeader(http.StatusOK)

	return h.body.Write(p)
}
