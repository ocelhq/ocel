package resource

import "regexp"

type Resource struct {
	Type string
	ID   string
}

var validType = regexp.MustCompile(`^[a-z][a-z0-9]*:[a-z][a-z0-9]*:[A-Z][A-Za-z0-9]*$`)

func New(typ, id string) Resource { return Resource{Type: typ, ID: id} }

func (r Resource) Valid() bool { return validType.MatchString(r.Type) && r.ID != "" }

func (r Resource) String() string { return r.Type + " " + r.ID }
