package studio

import "github.com/StephenQiu30/apelles/backend/internal/creation/domain"

// AccessResponse identifies the caller's active workspace role.
type AccessResponse struct {
	WorkspaceID string `json:"workspaceId" example:"workshop"`
	Role        string `json:"role" enums:"owner,member" example:"member"`
}

// ErrorResponse is a stable error code for API consumers.
type ErrorResponse struct {
	Error string `json:"error" example:"workspace_access_denied"`
}

// CreateIPRequest names the project to create in the current workspace.
type CreateIPRequest struct {
	Title string `json:"title" binding:"required" maxLength:"120" minLength:"1"`
}

// IPList contains only the caller's visible projects.
type IPList struct {
	CanCreate bool        `json:"canCreate" binding:"required"`
	Items     []domain.IP `json:"items" binding:"required"`
}

// IPDetail includes assignment options for the IP owner.
type IPDetail struct {
	Project domain.IP          `json:"project" binding:"required"`
	Members []domain.Candidate `json:"members,omitempty"`
}
