package awstest

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/ocelhq/ocel/platform/aws/account"
)

func DeleteBucketIfCreatedHere(t *testing.T) {
	t.Helper()
	a, err := account.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	client, bucket := s3.NewFromConfig(a.Config), a.Bucket().Name
	if _, err := client.HeadBucket(t.Context(), &s3.HeadBucketInput{Bucket: &bucket}); err == nil {
		return
	}
	t.Cleanup(func() {
		if _, err := client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: &bucket}); err != nil {
			t.Error(err)
		}
	})
}
