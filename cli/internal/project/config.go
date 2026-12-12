package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ocelhq/ocel/cli/internal/framework"
)

const configFile = "ocel.json"

type config struct {
	Provider *providerConfig `json:"provider"`
	Apps     []appConfig     `json:"apps"`
}

type appConfig struct {
	Name       string       `json:"name"`
	Path       string       `json:"path"`
	Framework  framework.ID `json:"framework"`
	Entrypoint string       `json:"entrypoint"`
}

type providerConfig struct {
	ID      ProviderID
	Options json.RawMessage
}

func (p *providerConfig) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &p.ID) == nil {
		return nil
	}

	var keyed map[ProviderID]json.RawMessage
	if err := json.Unmarshal(raw, &keyed); err != nil || len(keyed) != 1 {
		return errors.New(`"provider" must be a name, like "aws", or one name with its options, like {"aws": {}}`)
	}
	for id, options := range keyed {
		p.ID, p.Options = id, options
	}
	return nil
}

func readConfig(dir string) (config, error) {
	raw, err := os.ReadFile(filepath.Join(dir, configFile))
	if errors.Is(err, fs.ErrNotExist) {
		return config{}, nil
	}
	if err != nil {
		return config{}, err
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var cfg config
	if err := decoder.Decode(&cfg); err != nil {
		return config{}, fmt.Errorf("%s: %w", configFile, err)
	}
	return cfg, nil
}
