package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/process"
	"github.com/ocelhq/ocel/pkg/provider"
)

var (
	scpRemote = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):([^/].*)$`)
	urlRemote = regexp.MustCompile(`^[a-z+]+://(?:[^@/]*@)?([^:/]+)(?::\d+)?/(.+)$`)
)

func Identify(ctx context.Context, dir string) provider.Repository {
	directory := path.Clean(git(ctx, dir, "rev-parse", "--show-prefix"))
	if remote := normalize(git(ctx, dir, "config", "--get", "remote.origin.url")); remote != "" {
		return provider.Repository{Name: remote, Directory: directory}
	}
	if root := git(ctx, dir, "rev-parse", "--show-toplevel"); root != "" {
		dir = root
	}
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(host + "\x00" + dir))
	return provider.Repository{Name: "local/" + hex.EncodeToString(sum[:8]), Directory: directory}
}

func normalize(remote string) string {
	for _, pattern := range []*regexp.Regexp{urlRemote, scpRemote} {
		if match := pattern.FindStringSubmatch(remote); match != nil {
			name := strings.TrimSuffix(strings.Trim(match[2], "/"), ".git")
			return strings.ToLower(match[1] + "/" + name)
		}
	}
	return ""
}

func git(ctx context.Context, dir string, args ...string) string {
	var out strings.Builder
	if err := process.Run(ctx, process.Command{Args: append([]string{"git"}, args...), Dir: dir, Stdout: &out}); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}
