package telemetry

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/userconfig"
)

var frameworkPackages = map[framework.ID]string{
	"nextjs":  "next",
	"nestjs":  "@nestjs/core",
	"express": "express",
	"fastify": "fastify",
	"koa":     "koa",
	"hono":    "hono",
}

var (
	numericVersion = regexp.MustCompile(`^\d+\.\d+\.\d+`)
	majorVersion   = regexp.MustCompile(`\d+`)
)

func describeProject(p project.Project) map[string]any {
	frameworks, frameworkVersions, nodeVersions := []string{}, []string{}, []string{}
	for _, app := range p.Apps {
		id := app.Framework.ID
		if id == "" {
			continue
		}
		frameworks = append(frameworks, string(id))
		if version := installedVersion(app.Dir, frameworkPackages[id]); version != "" {
			frameworkVersions = append(frameworkVersions, string(id)+"@"+version)
		}
		if version := declaredNodeVersion(app.Dir); version != "" {
			nodeVersions = append(nodeVersions, "node@"+version)
		}
	}
	return map[string]any{
		"project_id":         hashProjectName(p.ID.Name),
		"provider":           p.Provider.ID,
		"app_count":          len(p.Apps),
		"frameworks":         frameworks,
		"framework_versions": frameworkVersions,
		"runtime_versions":   nodeVersions,
	}
}

func hashProjectName(name string) string {
	key, err := userconfig.EnsureProjectHashKey()
	if err != nil {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(name))
	return hex.EncodeToString(mac.Sum(nil))[:16]
}

func installedVersion(dir, name string) string {
	if name == "" {
		return ""
	}
	for {
		if raw, err := os.ReadFile(filepath.Join(dir, "node_modules", filepath.FromSlash(name), "package.json")); err == nil {
			var manifest struct {
				Version string `json:"version"`
			}
			_ = json.Unmarshal(raw, &manifest)
			return numericVersion.FindString(manifest.Version)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func declaredNodeVersion(dir string) string {
	var manifest struct {
		Engines map[string]string `json:"engines"`
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		_ = json.Unmarshal(raw, &manifest)
	}
	if version := majorVersion.FindString(manifest.Engines["node"]); version != "" {
		return version
	}
	for _, name := range []string{".nvmrc", ".node-version"} {
		if raw, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			return majorVersion.FindString(string(raw))
		}
	}
	return ""
}
