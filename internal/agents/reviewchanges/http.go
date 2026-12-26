package reviewchanges

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// HandleList is GET /v1/missions/{id}/reviews.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	resp, err := h.List(r.PathValue("id"))
	answer(w, http.StatusOK, resp, err)
}

// HandleShow is GET /v1/reviews/{rid}.
func (h *Handler) HandleShow(w http.ResponseWriter, r *http.Request) {
	rev, err := h.Show(r.PathValue("rid"))
	answer(w, http.StatusOK, rev, err)
}

// HandlePutComment is PUT /v1/missions/{id}/review/comments/{cid}.
func (h *Handler) HandlePutComment(w http.ResponseWriter, r *http.Request) {
	var req api.PutReviewCommentRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.Put(r.Context(), PutComment{MissionID: r.PathValue("id"), CommentID: r.PathValue("cid"), PutReviewCommentRequest: req})
	answer(w, http.StatusOK, resp, err)
}

// HandleRemoveComment is DELETE /v1/missions/{id}/review/comments/{cid}?revision=N.
func (h *Handler) HandleRemoveComment(w http.ResponseWriter, r *http.Request) {
	revision, err := strconv.Atoi(r.URL.Query().Get("revision"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("%w: revision must be a number", review.ErrBadReview))

		return
	}

	resp, err := h.Remove(r.Context(), RemoveComment{MissionID: r.PathValue("id"), CommentID: r.PathValue("cid"), Revision: revision})
	answer(w, http.StatusOK, resp, err)
}

// HandleFinish is POST /v1/missions/{id}/review/finish.
func (h *Handler) HandleFinish(w http.ResponseWriter, r *http.Request) {
	var req api.FinishReviewRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.Finish(r.Context(), Finish{MissionID: r.PathValue("id"), FinishReviewRequest: req})
	answer(w, http.StatusOK, resp, err)
}

// HandleDeliver is POST /v1/reviews/{rid}/deliver.
func (h *Handler) HandleDeliver(w http.ResponseWriter, r *http.Request) {
	var req api.DeliverReviewRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}
	}

	rev, err := h.Deliver(r.PathValue("rid"), req)
	answer(w, http.StatusAccepted, rev, err)
}

func answer(w http.ResponseWriter, status int, body any, err error) {
	if err != nil {
		httpapi.WriteError(w, statusOf(err), err)

		return
	}

	httpapi.WriteJSON(w, status, body)
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, review.ErrBadReview):
		return http.StatusBadRequest
	case errors.Is(err, runtime.ErrMissionNotFound), errors.Is(err, review.ErrReviewNotFound), errors.Is(err, review.ErrCommentNotFound):
		return http.StatusNotFound
	case errors.Is(err, review.ErrReviewStale), errors.Is(err, review.ErrReviewDelivery), errors.Is(err, ErrDeliveryInFlight):
		return http.StatusConflict
	case errors.Is(err, ErrDeliveryBusy):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
