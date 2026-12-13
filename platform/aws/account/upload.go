package account

import (
	"context"
	"io"
	"os"

	"github.com/ocelhq/ocel/pkg/progress"
)

const megabyte = 1 << 20

type upload struct {
	ctx  context.Context
	file io.ReadSeeker
	read int64
	size int64
}

func newUpload(ctx context.Context, file *os.File) (*upload, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return &upload{ctx: ctx, file: file, size: info.Size()}, nil
}

func (u *upload) Read(p []byte) (int, error) {
	n, err := u.file.Read(p)
	u.read += int64(n)
	progress.Update(u.ctx, "uploading %.1f of %.1f MB", float64(u.read)/megabyte, float64(u.size)/megabyte)
	return n, err
}

func (u *upload) Seek(offset int64, whence int) (int64, error) {
	position, err := u.file.Seek(offset, whence)
	u.read = position
	return position, err
}
