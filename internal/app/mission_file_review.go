package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// nameSides puts in the hash of what each side shows. Without a difference both
// show the same.
func nameSides(file *api.FileContentResponse) {
	file.SHA256 = contentHash(file.Content)
	file.OriginalSHA256 = file.SHA256

	if file.HasDiff {
		file.OriginalSHA256 = contentHash(file.Original)
	}
}

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(content))

	return hex.EncodeToString(sum[:])
}

// placeComments says where the comments of the mission's open review stand on
// the file, name in the mission's repository. The hub counts it for every page,
// so none of them can see a comment elsewhere than the others do.
func placeComments(open *api.MissionReview, name string, file *api.FileContentResponse) {
	if open == nil || name == "" {
		return
	}

	for _, c := range open.Comments {
		if c.Path != name {
			continue
		}

		hash, content := file.SHA256, file.Content
		if c.Side == agentsdomain.ReviewSideOld && file.HasDiff {
			hash, content = file.OriginalSHA256, file.Original
		}

		if file.Comments == nil {
			file.Comments = map[string]api.ReviewCommentPlace{}
		}

		file.Comments[c.ID] = agentsdomain.PlaceReviewComment(c, hash, content)
	}
}

// placeCommentsOnDisk is placeComments for a file on disk at path. One that is
// not in the mission's repository has no comments.
func (a *App) placeCommentsOnDisk(ctx context.Context, missionID, path string, file *api.FileContentResponse) {
	mission, ok := a.missions.Get(missionID)
	if !ok {
		return
	}

	open := a.reviews.Of(missionID).Open
	if open == nil {
		return
	}

	workdir, ok := a.missionWorkdir(mission)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, gitDiffTimeout)
	defer cancel()

	if repo, err := openMissionRepo(ctx, workdir); err == nil {
		placeComments(open, repo.relative(path, mission.Cwd), file)
	}
}
