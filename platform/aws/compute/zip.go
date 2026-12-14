package compute

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/runtime/node"
	awsnode "github.com/ocelhq/ocel/platform/aws/compute/node"
)

const (
	RuntimeDir = ".ocel"
	StartFile  = RuntimeDir + "/index.mjs"

	megabyte = 1 << 20
)

var zipTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

type File struct {
	Path    string
	Mode    fs.FileMode
	Content []byte
}

func (p Package) Zip(path string, maxMegabytes int64, extra ...File) error {
	if !strings.HasPrefix(p.Function.Runtime, "nodejs") {
		return failure.New(failure.RuntimeRefused, "the aws provider can't run %s yet", p.Function.Runtime).WithHint("it runs Node.js")
	}
	index, err := startNodeApp(p.Function)
	if err != nil {
		return err
	}
	platform, err := awsnode.Platform()
	if err != nil {
		return err
	}
	files := append([]File{
		{Path: StartFile, Mode: 0o644, Content: index},
		{Path: RuntimeDir + "/platform.mjs", Mode: 0o644, Content: platform},
		{Path: RuntimeDir + "/start.mjs", Mode: 0o644, Content: []byte(node.Start)},
	}, extra...)
	for _, link := range slices.Sorted(maps.Keys(p.Function.Links)) {
		files = append(files, File{Path: link, Mode: fs.ModeSymlink | 0o777, Content: []byte(p.Function.Links[link])})
	}

	target, err := os.Create(path)
	if err != nil {
		return err
	}
	size, err := writeZip(target, buildoutput.FunctionDir(p.Build.Dir), files)
	if err := errors.Join(err, target.Close()); err != nil {
		return fmt.Errorf("zip %s: %w", p.Build.App.Name, err)
	}
	if size > maxMegabytes*megabyte {
		return failure.New(failure.ReleaseTooLarge, "%s is %d MB, and Lambda takes at most %d MB", p.Build.App, size/megabyte, maxMegabytes).
			WithHint("look in %s for what makes it large", p.Build.Dir)
	}
	return nil
}

func startNodeApp(function buildoutput.Function) ([]byte, error) {
	options, err := json.Marshal(map[string]string{"entrypoint": function.Handler, "workingDirectory": function.WorkingDirectory})
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, `import { dirname } from "node:path";
import "./platform.mjs";
import { start } from "./start.mjs";

await start({ root: dirname(import.meta.dirname), address: process.env.AWS_LAMBDA_HTTP_ENDPOINT, ...%s });
`, options), nil
}

func writeZip(target io.Writer, dir string, extra []File) (size int64, err error) {
	archive := zip.NewWriter(target)
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil || relative == buildoutput.FunctionConfigFile {
			return err
		}
		file, err := readFile(path, filepath.ToSlash(relative), entry)
		if err != nil {
			return err
		}
		size += int64(len(file.Content))
		return add(archive, file)
	})
	if err != nil {
		return 0, err
	}
	for _, file := range extra {
		size += int64(len(file.Content))
		if err := add(archive, file); err != nil {
			return 0, err
		}
	}
	return size, archive.Close()
}

func readFile(path, name string, entry fs.DirEntry) (File, error) {
	info, err := entry.Info()
	if err != nil {
		return File{}, err
	}
	mode := fs.FileMode(0o644)
	if info.Mode()&0o111 != 0 || runtime.GOOS == "windows" {
		mode = 0o755
	}
	content, err := os.ReadFile(path)
	return File{Path: name, Mode: mode, Content: content}, err
}

func add(archive *zip.Writer, file File) error {
	header := &zip.FileHeader{Name: file.Path, Method: zip.Deflate, Modified: zipTime}
	header.SetMode(file.Mode)
	writer, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = writer.Write(file.Content)
	return err
}
