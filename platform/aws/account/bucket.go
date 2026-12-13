package account

import (
	"context"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	bucketType = "aws:s3:Bucket"
	objectType = "aws:s3:Object"
)

type Bucket struct {
	Name    string
	account Account
	client  *s3.Client
}

type Object struct {
	Key       string
	VersionID string
}

func (a Account) Bucket() *Bucket {
	return &Bucket{Name: naming.Bucket(a.ID, a.Region), account: a, client: s3.NewFromConfig(a.Config)}
}

func (b *Bucket) Upload(ctx context.Context, key, path string) (_ Object, err error) {
	ctx, end := progress.Start(ctx, "uploading")
	defer end(&err)
	if err := b.ensure(ctx); err != nil {
		return Object{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return Object{}, err
	}
	defer file.Close()
	body, err := newUpload(ctx, file)
	if err != nil {
		return Object{}, err
	}
	stored, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.Name, Key: &key, Body: body, ExpectedBucketOwner: &b.account.ID})
	if err != nil {
		return Object{}, apierror.Wrap(err, "upload to the bucket %s", b.Name)
	}
	return Object{Key: key, VersionID: aws.ToString(stored.VersionId)}, nil
}

func (b *Bucket) Delete(ctx context.Context, object Object) error {
	_, err := b.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &b.Name, Key: &object.Key, VersionId: &object.VersionID, ExpectedBucketOwner: &b.account.ID})
	return apierror.Wrap(apierror.IgnoreNotFound(err), "delete %s from the bucket %s", object.Key, b.Name)
}

func (b *Bucket) ListUploads(ctx context.Context, prefix string) ([]resource.Resource, error) {
	found, err := b.client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: &b.Name, Prefix: &prefix, ExpectedBucketOwner: &b.account.ID})
	if apierror.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, apierror.Wrap(err, "list the bucket %s", b.Name)
	}
	if len(found.Versions)+len(found.DeleteMarkers) == 0 {
		return nil, nil
	}
	return []resource.Resource{resource.New(objectType, b.everythingUnder(prefix))}, nil
}

func (b *Bucket) DeleteAll(ctx context.Context, prefix string) error {
	deleted := false
	pages := s3.NewListObjectVersionsPaginator(b.client, &s3.ListObjectVersionsInput{Bucket: &b.Name, Prefix: &prefix, ExpectedBucketOwner: &b.account.ID})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if apierror.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return apierror.Wrap(err, "list the bucket %s", b.Name)
		}
		var objects []Object
		for _, version := range page.Versions {
			objects = append(objects, Object{Key: aws.ToString(version.Key), VersionID: aws.ToString(version.VersionId)})
		}
		for _, marker := range page.DeleteMarkers {
			objects = append(objects, Object{Key: aws.ToString(marker.Key), VersionID: aws.ToString(marker.VersionId)})
		}
		for _, object := range objects {
			if err := b.Delete(ctx, object); err != nil {
				return err
			}
			deleted = true
		}
	}
	if deleted {
		progress.ReportDeleted(ctx, objectType, b.everythingUnder(prefix))
	}
	return nil
}

func (b *Bucket) everythingUnder(prefix string) string { return b.Name + "/" + prefix + "*" }

func (b *Bucket) ensure(ctx context.Context) error {
	versioning, err := b.client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{Bucket: &b.Name, ExpectedBucketOwner: &b.account.ID})
	if err == nil && versioning.Status == types.BucketVersioningStatusEnabled {
		return nil
	}
	if err != nil && !apierror.IsNotFound(err) {
		return apierror.Wrap(err, "read the bucket %s", b.Name)
	}

	if err := b.create(ctx); err != nil {
		return err
	}
	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":["s3:GetObject","s3:GetObjectVersion"],"Resource":"arn:%s:s3:::%s/*","Condition":{"StringEquals":{"aws:SourceAccount":"%s"}}}]}`,
		b.account.Partition, b.Name, b.account.ID)
	tags := &types.Tagging{}
	for key, value := range naming.BucketTags() {
		tags.TagSet = append(tags.TagSet, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	if _, err := b.client.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{Bucket: &b.Name, Tagging: tags, ExpectedBucketOwner: &b.account.ID}); err != nil {
		return apierror.Wrap(err, "tag the bucket %s", b.Name)
	}
	if _, err := b.client.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{Bucket: &b.Name, Policy: &policy, ExpectedBucketOwner: &b.account.ID}); err != nil {
		return apierror.Wrap(err, "let Lambda read the bucket %s", b.Name)
	}
	_, err = b.client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket:                  &b.Name,
		ExpectedBucketOwner:     &b.account.ID,
		VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled},
	})
	return apierror.Wrap(err, "version the bucket %s", b.Name)
}

func (b *Bucket) create(ctx context.Context) error {
	input := &s3.CreateBucketInput{Bucket: &b.Name}
	if b.account.Region != "us-east-1" {
		input.CreateBucketConfiguration = &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraint(b.account.Region)}
	}
	_, err := b.client.CreateBucket(ctx, input)
	if apierror.Code(err) == "BucketAlreadyOwnedByYou" {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "create the bucket %s", b.Name)
	}
	progress.ReportCreated(ctx, bucketType, b.Name)
	return nil
}
