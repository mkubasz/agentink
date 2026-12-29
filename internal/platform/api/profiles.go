package api

// Profile is one profile of a user (INK-69 H5): the tenancy boundary that owns a world and a
// directory of data. The id is a ULID that never changes.
type Profile struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	User       string `json:"user"`
	World      string `json:"world"`
	CreatedAt  string `json:"created_at"`
	ArchivedAt string `json:"archived_at,omitempty"`
}

// ProfileList is GET /v1/profiles: the profiles of the request's user.
type ProfileList struct {
	Profiles []Profile `json:"profiles"`
}

// CreateProfileRequest is POST /v1/profiles. The user is the request's, never in the body;
// an empty world is the hub's default.
type CreateProfileRequest struct {
	Slug  string `json:"slug"`
	World string `json:"world,omitempty"`
}
