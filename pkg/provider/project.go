package provider

import "fmt"

type ProjectID struct {
	Name        string
	Environment string
}

func (p ProjectID) String() string { return fmt.Sprintf("project %q", p.Name) }

type AppID struct {
	Project ProjectID
	Name    string
}

func (a AppID) String() string { return fmt.Sprintf("app %q", a.Name) }

type Project struct {
	Repository Repository
	Apps       []AppID
}

type Repository struct {
	Name      string
	Directory string
}

func (r Repository) String() string {
	if r.Directory == "." {
		return r.Name
	}
	return r.Name + "/" + r.Directory
}
