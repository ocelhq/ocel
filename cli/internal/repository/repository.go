package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var (
	scpRemote = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):([^/].*)$`)
	urlRemote = regexp.MustCompile(`^[a-z+]+://(?:[^@/]*@)?([^:/]+)(?::\d+)?/(.+)$`)
)

func Identify(ctx context.Context, dir string) string {
	if remote := normalize(git(ctx, dir, "config", "--get", "remote.origin.url")); remote != "" {
		return remote
	}
	if root := git(ctx, dir, "rev-parse", "--show-toplevel"); root != "" {
		dir = root
	}
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(host + "\x00" + dir))
	return "local/" + hex.EncodeToString(sum[:8])
}

func normalize(remote string) string {
	for _, pattern := range []*regexp.Regexp{urlRemote, scpRemote} {
		if match := pattern.FindStringSubmatch(remote); match != nil {
			path := strings.TrimSuffix(strings.Trim(match[2], "/"), ".git")
			return strings.ToLower(match[1] + "/" + path)
		}
	}
	return ""
}

func git(ctx context.Context, dir string, args ...string) string {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
