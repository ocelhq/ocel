package account

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/iampolicy"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	bucketType = "aws:s3:Bucket"
	objectType = "aws:s3:Object"

	StaticFolder  = "static/"
	lastSetupStep = "ocel-1"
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

func (b *Bucket) Domain() string {
	return fmt.Sprintf("%s.s3.%s.amazonaws.com", b.Name, b.account.Region)
}

func (b *Bucket) Upload(ctx context.Context, key, path string) (_ Object, err error) {
	ctx, end := progress.Start(ctx, "uploading")
	defer end(&err)
	if err := b.Ensure(ctx); err != nil {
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

func (b *Bucket) Put(ctx context.Context, key string, body []byte) error {
	if err := b.Ensure(ctx); err != nil {
		return err
	}
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.Name, Key: &key, Body: bytes.NewReader(body), ExpectedBucketOwner: &b.account.ID})
	return apierror.Wrap(err, "write %s to the bucket %s", key, b.Name)
}

func (b *Bucket) Get(ctx context.Context, key string) ([]byte, error) {
	found, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.Name, Key: &key, ExpectedBucketOwner: &b.account.ID})
	if apierror.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, apierror.Wrap(err, "read %s from the bucket %s", key, b.Name)
	}
	defer found.Body.Close()
	return io.ReadAll(found.Body)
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
	return []resource.Resource{resource.New(objectType, b.objectsUnder(prefix))}, nil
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
		var objects []types.ObjectIdentifier
		for _, version := range page.Versions {
			objects = append(objects, types.ObjectIdentifier{Key: version.Key, VersionId: version.VersionId})
		}
		for _, marker := range page.DeleteMarkers {
			objects = append(objects, types.ObjectIdentifier{Key: marker.Key, VersionId: marker.VersionId})
		}
		if len(objects) == 0 {
			continue
		}
		result, err := b.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: &b.Name, ExpectedBucketOwner: &b.account.ID, Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)}})
		if err != nil {
			return apierror.Wrap(err, "delete from the bucket %s", b.Name)
		}
		if len(result.Errors) > 0 {
			refused := result.Errors[0]
			return fmt.Errorf("can't delete %s from the bucket %s: %s", aws.ToString(refused.Key), b.Name, aws.ToString(refused.Message))
		}
		deleted = true
	}
	if deleted {
		progress.ReportDeleted(ctx, objectType, b.objectsUnder(prefix))
	}
	return nil
}

func (b *Bucket) objectsUnder(prefix string) string { return b.Name + "/" + prefix + "*" }

func (b *Bucket) Ensure(ctx context.Context) error {
	found, err := b.client.GetBucketLifecycleConfiguration(ctx, &s3.GetBucketLifecycleConfigurationInput{Bucket: &b.Name, ExpectedBucketOwner: &b.account.ID})
	switch {
	case err == nil && slices.ContainsFunc(found.Rules, func(rule types.LifecycleRule) bool { return aws.ToString(rule.ID) == lastSetupStep }):
		return nil
	case apierror.IsNotFound(err):
		if err := b.create(ctx); err != nil {
			return err
		}
	case err != nil && apierror.Code(err) != "NoSuchLifecycleConfiguration":
		return apierror.Wrap(err, "read the bucket %s", b.Name)
	}
	tags := &types.Tagging{}
	for key, value := range naming.BucketTags() {
		tags.TagSet = append(tags.TagSet, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	if _, err := b.client.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{Bucket: &b.Name, Tagging: tags, ExpectedBucketOwner: &b.account.ID}); err != nil {
		return apierror.Wrap(err, "tag the bucket %s", b.Name)
	}
	policy, err := b.policy()
	if err != nil {
		return err
	}
	if _, err := b.client.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{Bucket: &b.Name, Policy: &policy, ExpectedBucketOwner: &b.account.ID}); err != nil {
		return apierror.Wrap(err, "let Lambda and CloudFront read the bucket %s", b.Name)
	}
	_, err = b.client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
		Bucket:                  &b.Name,
		ExpectedBucketOwner:     &b.account.ID,
		VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled},
	})
	if err != nil {
		return apierror.Wrap(err, "version the bucket %s", b.Name)
	}
	_, err = b.client.PutBucketLifecycleConfiguration(ctx, &s3.PutBucketLifecycleConfigurationInput{
		Bucket:              &b.Name,
		ExpectedBucketOwner: &b.account.ID,
		LifecycleConfiguration: &types.BucketLifecycleConfiguration{Rules: []types.LifecycleRule{{
			ID:                             aws.String(lastSetupStep),
			Status:                         types.ExpirationStatusEnabled,
			Filter:                         &types.LifecycleRuleFilter{Prefix: aws.String("")},
			NoncurrentVersionExpiration:    &types.NoncurrentVersionExpiration{NoncurrentDays: aws.Int32(1)},
			Expiration:                     &types.LifecycleExpiration{ExpiredObjectDeleteMarker: aws.Bool(true)},
			AbortIncompleteMultipartUpload: &types.AbortIncompleteMultipartUpload{DaysAfterInitiation: aws.Int32(1)},
		}}},
	})
	return apierror.Wrap(err, "expire overwritten files in the bucket %s", b.Name)
}

func (b *Bucket) policy() (string, error) {
	objects := fmt.Sprintf("arn:%s:s3:::%s", b.account.Partition, b.Name)
	distributions := fmt.Sprintf("arn:%s:cloudfront::%s:distribution/*", b.account.Partition, b.account.ID)
	return iampolicy.Write(
		iampolicy.Statement{
			Principal: iampolicy.Service("lambda.amazonaws.com"),
			Action:    []string{"s3:GetObject", "s3:GetObjectVersion"},
			Resource:  []string{objects + "/*"},
			Condition: iampolicy.Condition{"StringEquals": {"aws:SourceAccount": b.account.ID}},
		},
		iampolicy.Statement{
			Principal: iampolicy.Service("cloudfront.amazonaws.com"),
			Action:    []string{"s3:GetObject"},
			Resource:  []string{objects + "/*/" + StaticFolder + "*"},
			Condition: iampolicy.Condition{"ArnLike": {"aws:SourceArn": distributions}},
		},
		iampolicy.Statement{
			Principal: iampolicy.Service("cloudfront.amazonaws.com"),
			Action:    []string{"s3:ListBucket"},
			Resource:  []string{objects},
			Condition: iampolicy.Condition{"ArnLike": {"aws:SourceArn": distributions}},
		},
	)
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
