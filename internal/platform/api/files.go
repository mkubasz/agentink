package api

// AttachmentResponse is returned by POST /v1/attachments when uploading an
// image, screenshot, or document to <data>/attachments/<id>/<name>.
type AttachmentResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	IsImage     bool   `json:"is_image"`
}

// FileContentResponse is returned by GET /v1/files/content for the embedded
// CodeMirror 6 viewer and unified diff review modal.
type FileContentResponse struct {
	Path      string `json:"path"`
	RelPath   string `json:"rel_path,omitempty"`
	Root      string `json:"root,omitempty"`
	Language  string `json:"language,omitempty"`
	Content   string `json:"content"`
	Original  string `json:"original,omitempty"`
	HasDiff   bool   `json:"has_diff,omitempty"`
	Size      int64  `json:"size"`
	LineCount int    `json:"line_count"`
	// SHA256 and OriginalSHA256 name what the new and the old side show; a review
	// comment keeps the one of the side it is on.
	SHA256         string `json:"sha256"`
	OriginalSHA256 string `json:"original_sha256"`
	// Comments says where the comments of the mission's open review stand on this
	// file, by comment id. It is there only when the request names the mission.
	Comments map[string]ReviewCommentPlace `json:"comments,omitempty"`
}

// FileSearchItem is one entry returned by GET /v1/files/search.
type FileSearchItem struct {
	Rel string `json:"rel"`
	Abs string `json:"abs"`
	Dir bool   `json:"dir,omitempty"`
}

// FileSearchResponse is returned by GET /v1/files/search for project path
// picking and @ autocomplete.
type FileSearchResponse struct {
	Root  string           `json:"root"`
	Files []FileSearchItem `json:"files"`
}
