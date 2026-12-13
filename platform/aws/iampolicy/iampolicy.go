package iampolicy

import "encoding/json"

const version = "2012-10-17"

type Statement struct {
	Principal any `json:",omitempty"`
	Action    []string
	Resource  []string
	Condition Condition `json:",omitempty"`
}

type Condition map[string]map[string]string

func Service(name string) any { return map[string]string{"Service": name} }

func Write(statements ...Statement) (string, error) {
	type allow struct {
		Effect string
		Statement
	}
	policy := struct {
		Version   string
		Statement []allow
	}{Version: version}
	for _, statement := range statements {
		policy.Statement = append(policy.Statement, allow{"Allow", statement})
	}
	raw, err := json.Marshal(policy)
	return string(raw), err
}
