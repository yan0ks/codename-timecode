package entity

const (
	RoleViewer = "viewer"
	RoleEditor = "editor"
)

type Principal struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}
