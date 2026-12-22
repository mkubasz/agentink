package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The file and the comments that the tests of a review are about.
const (
	reviewedFile = "a.go"
	onNewSide    = "comment-new"
	onOldSide    = "comment-old"
)

// comment puts one into the open review of a mission.
func (s *changesStage) comment(mission string, c agentsdomain.ReviewCommentPutData) {
	s.t.Helper()

	c.MissionID, c.Text = mission, "why?"

	raw, err := json.Marshal(c)
	if err != nil {
		s.t.Fatal(err)
	}

	if err := s.a.Bus().Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(s.at(500)), Type: agentsdomain.EventReviewCommentPut, At: s.at(500), Project: changesProject,
		Subject: "review/of-" + mission, Rev: 1, Data: raw,
	}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *changesStage) wantPlaces(when string, got api.FileContentResponse, want map[string]api.ReviewCommentPlace) {
	s.t.Helper()

	if !maps.Equal(got.Comments, want) {
		s.t.Errorf("%s: comments stand at %+v, want %+v", when, got.Comments, want)
	}
}

func hashOfText(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

func TestMissionFile_PlacesReviewComments(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, reviewedFile, "b.go")
	s.shell(s.id, "gen", 10, func(sec float64) { s.save(reviewedFile, "zero\none\ntwo\n", sec) })

	file := missionChanges(t, s.a, s.id).Files[0]
	read := s.read(file, http.StatusOK)

	if read.SHA256 != hashOfText("zero\none\ntwo\n") || read.OriginalSHA256 != hashOfText("one\n") {
		t.Errorf("sides are named %q and %q, want the hash of each", read.OriginalSHA256, read.SHA256)
	}

	s.comment(s.id, agentsdomain.ReviewCommentPutData{
		CommentID: onNewSide, Path: reviewedFile, Side: agentsdomain.ReviewSideNew, StartLine: 3, EndLine: 3, SHA256: read.SHA256, Quote: "two",
	})
	s.comment(s.id, agentsdomain.ReviewCommentPutData{
		CommentID: onOldSide, Path: reviewedFile, Side: agentsdomain.ReviewSideOld, StartLine: 1, EndLine: 1, SHA256: read.OriginalSHA256, Quote: "one",
	})
	s.comment(s.id, agentsdomain.ReviewCommentPutData{
		CommentID: "other", Path: "b.go", Side: agentsdomain.ReviewSideNew, StartLine: 1, EndLine: 1, SHA256: read.SHA256, Quote: "one",
	})
	s.comment("another-mission", agentsdomain.ReviewCommentPutData{
		CommentID: "foreign", Path: reviewedFile, Side: agentsdomain.ReviewSideNew, StartLine: 1, EndLine: 1, SHA256: read.SHA256, Quote: "zero",
	})

	oldSide := api.ReviewCommentPlace{StartLine: 1, EndLine: 1}
	s.wantPlaces("as written", s.read(file, http.StatusOK), map[string]api.ReviewCommentPlace{onNewSide: {StartLine: 3, EndLine: 3}, onOldSide: oldSide})

	s.shell(s.id, "gen", 20, func(sec float64) { s.save(reviewedFile, "top\nzero\none\ntwo\n", sec) })
	s.wantPlaces("with a line above", s.read(file, http.StatusOK), map[string]api.ReviewCommentPlace{onNewSide: {StartLine: 4, EndLine: 4}, onOldSide: oldSide})

	last := s.does(30, "top\nzero\none\nTWO\n", reviewedFile)
	s.finish(100)
	s.commits(200, "two\n", reviewedFile)

	file = missionChanges(t, s.a, s.id).Files[0]
	if file.At != last {
		t.Fatalf("a.go is shown at %q, want the mission's commit %q", file.At, last)
	}

	s.wantPlaces("in the mission's last version", s.read(file, http.StatusOK), map[string]api.ReviewCommentPlace{
		onNewSide: {StartLine: 3, EndLine: 3, Outdated: true}, onOldSide: oldSide,
	})
}

func TestMissionFile_CommentsNeedTheMission(t *testing.T) {
	t.Parallel()

	s := newChangesStage(t, nil, reviewedFile)

	elsewhere := filepath.Join(s.data, "attachments", reviewedFile)
	if err := errors.Join(os.MkdirAll(filepath.Dir(elsewhere), 0o700), os.WriteFile(elsewhere, []byte("one\n"), 0o600)); err != nil {
		t.Fatal(err)
	}

	s.comment(s.id, agentsdomain.ReviewCommentPutData{
		CommentID: onNewSide, Path: reviewedFile, Side: agentsdomain.ReviewSideNew, StartLine: 1, EndLine: 1, SHA256: hashOfText("one\n"), Quote: "one",
	})

	place := map[string]api.ReviewCommentPlace{onNewSide: {StartLine: 1, EndLine: 1}}

	inRepo, ofMission := url.QueryEscape(filepath.Join(s.dir, reviewedFile)), "&mission="+s.id

	for name, tc := range map[string]struct {
		query string
		want  map[string]api.ReviewCommentPlace
	}{
		"the mission's file":           {"path=" + inRepo + ofMission, place},
		"a path within the project":    {"path=" + reviewedFile + "&project=" + changesProject + ofMission, place},
		"nobody named the mission":     {"path=" + inRepo, nil},
		"a mission nobody knows":       {"path=" + inRepo + "&mission=nobody", nil},
		"the same name somewhere else": {"path=" + url.QueryEscape(elsewhere) + ofMission, nil},
	} {
		var got api.FileContentResponse

		doJSONRequest(t, s.a.Handler(), http.MethodGet, "/v1/files/content?"+tc.query, "", http.StatusOK, &got)
		s.wantPlaces(name, got, tc.want)

		if got.SHA256 != hashOfText("one\n") {
			t.Errorf("%s: sha256 = %q", name, got.SHA256)
		}
	}
}
