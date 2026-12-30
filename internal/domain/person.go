package domain

type Role string

const (
	RoleActor    Role = "actor"
	RoleDirector Role = "director"
	RoleComposer Role = "composer"
)

// Person это человек в конкретной роли в конкретном фильме.
type Person struct {
	ID          int
	Name        string
	ProfilePath string
	Role        Role
}
