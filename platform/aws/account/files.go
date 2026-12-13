package account

import (
	"context"
	"mime"
	"os"
	"path"
	"strings"
	"sync/atomic"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"golang.org/x/sync/errgroup"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/platform/aws/apierror"
)

const uploadsAtOnce = 32

type File struct {
	Key          string
	Path         string
	ContentType  string
	CacheControl string
}

func (b *Bucket) UploadFiles(ctx context.Context, files []File) (err error) {
	ctx, end := progress.Start(ctx, "uploading files")
	defer end(&err)
	if err := b.Ensure(ctx); err != nil {
		return err
	}
	var uploaded atomic.Int64
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(uploadsAtOnce)
	for _, file := range files {
		group.Go(func() error {
			if err := b.uploadFile(groupCtx, file); err != nil {
				return err
			}
			progress.Update(ctx, "uploading %d of %d files", uploaded.Add(1), len(files))
			return nil
		})
	}
	return group.Wait()
}

func (b *Bucket) uploadFile(ctx context.Context, file File) error {
	body, err := os.Open(file.Path)
	if err != nil {
		return err
	}
	defer body.Close()
	contentType := file.ContentType
	if contentType == "" {
		contentType = mime.TypeByExtension(path.Ext(file.Key))
	}
	input := &s3.PutObjectInput{Bucket: &b.Name, Key: &file.Key, Body: body, ExpectedBucketOwner: &b.account.ID}
	if contentType != "" {
		input.ContentType = &contentType
	}
	if file.CacheControl != "" {
		input.CacheControl = &file.CacheControl
	}
	_, err = b.client.PutObject(ctx, input)
	return apierror.Wrap(err, "upload %s to the bucket %s", file.Key, b.Name)
}

func (b *Bucket) ListFolders(ctx context.Context, prefix string) ([]string, error) {
	var folders []string
	pages := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{Bucket: &b.Name, Prefix: &prefix, Delimiter: aws.String("/"), ExpectedBucketOwner: &b.account.ID})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if apierror.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, apierror.Wrap(err, "list the bucket %s", b.Name)
		}
		for _, found := range page.CommonPrefixes {
			folders = append(folders, strings.TrimSuffix(strings.TrimPrefix(aws.ToString(found.Prefix), prefix), "/"))
		}
	}
	return folders, nil
}
