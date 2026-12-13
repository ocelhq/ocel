package provider

import (
	"context"
	"encoding/json"
)

type Provider interface {
	FindRepository(ctx context.Context, app AppID) (repository string, exists bool, err error)
	CreateRelease(ctx context.Context, build Build) (Release, error)
	Promote(ctx context.Context, release Release) (url string, err error)
	DeleteOldReleases(ctx context.Context, app AppID, keep int) error
	DeleteApp(ctx context.Context, app AppID) error
}

type Open func(ctx context.Context, settings Settings) (Provider, error)

type Settings struct {
	Options json.RawMessage
	Report  func(message string)
}

type AppID struct {
	Name        string
	Environment string
}

type Build struct {
	App        AppID
	Repository string
	Dir        string
}

type Release struct {
	App AppID
	ID  string
}
