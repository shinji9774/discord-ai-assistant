package webdeploytest_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"discord-ai-assistant/internal/webdeploy/webdeploytest"
)

const bucketName = "web-bucket"

func TestBucketPutObject_WithMetadata_StoresObject(t *testing.T) {
	// 条件: Content-Type と Cache-Control 付きで PutObject する。
	// 期待: 本文とメタデータが Objects に現れる。
	bucket := webdeploytest.NewBucket(bucketName)

	_, err := bucket.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: aws.String(bucketName), Key: aws.String("a.js"), Body: strings.NewReader("x"),
		ContentType: aws.String("text/javascript"), CacheControl: aws.String("no-cache"),
	})

	want := []webdeploytest.Object{{Key: "a.js", ContentType: "text/javascript", CacheControl: "no-cache", Body: "x"}}
	if err != nil || !reflect.DeepEqual(bucket.Objects(), want) {
		t.Errorf("err=%v objects=%v, want %v", err, bucket.Objects(), want)
	}
}

func TestBucketPutObject_OtherBucket_NoSuchBucket(t *testing.T) {
	// 条件: fake と違う名前のバケットへ PutObject する。
	// 期待: エラーになり、何も置かれない。
	bucket := webdeploytest.NewBucket(bucketName)

	_, err := bucket.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: aws.String("other"), Key: aws.String("a"), Body: strings.NewReader(""),
	})

	var noSuchBucket *s3types.NoSuchBucket
	if !errors.As(err, &noSuchBucket) || len(bucket.Objects()) != 0 {
		t.Errorf("err=%v objects=%v, want NoSuchBucket and no objects", err, bucket.Objects())
	}
}

func TestBucketPutObject_PutErrorSet_ReturnsThatError(t *testing.T) {
	// 条件: PutError を設定して PutObject する。
	// 期待: その error を返す。
	bucket := webdeploytest.NewBucket(bucketName)
	bucket.PutError = errors.New("boom")

	_, err := bucket.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: aws.String(bucketName), Key: aws.String("a"), Body: strings.NewReader(""),
	})

	if !errors.Is(err, bucket.PutError) {
		t.Errorf("err = %v, want %v", err, bucket.PutError)
	}
}

func TestBucketListObjectsV2_PageSizeTwo_PagesThroughAllKeysInOrder(t *testing.T) {
	// 条件: 5 件を置き、PageSize 2 で ContinuationToken をたどる。
	// 期待: ページ分けは [a b] [c d] [e] で、全キーがキー順に出る。
	bucket := webdeploytest.NewBucket(bucketName)
	bucket.PageSize = 2
	bucket.Seed("e", "b", "a", "d", "c")

	var pages [][]string
	var token *string
	for {
		out, err := bucket.ListObjectsV2(context.Background(), &s3.ListObjectsV2Input{Bucket: aws.String(bucketName), ContinuationToken: token})
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, object := range out.Contents {
			keys = append(keys, aws.ToString(object.Key))
		}
		pages = append(pages, keys)
		if !aws.ToBool(out.IsTruncated) {
			break
		}
		token = out.NextContinuationToken
	}

	want := [][]string{{"a", "b"}, {"c", "d"}, {"e"}}
	if !reflect.DeepEqual(pages, want) {
		t.Errorf("pages = %v, want %v", pages, want)
	}
}

func TestBucketDeleteObjects_ExistingKeys_RemovesOnlyThose(t *testing.T) {
	// 条件: 3 件のうち 2 件を DeleteObjects する。
	// 期待: 残りの 1 件だけが残る。
	bucket := webdeploytest.NewBucket(bucketName)
	bucket.Seed("a", "b", "c")

	_, err := bucket.DeleteObjects(context.Background(), &s3.DeleteObjectsInput{
		Bucket: aws.String(bucketName),
		Delete: &s3types.Delete{Objects: []s3types.ObjectIdentifier{{Key: aws.String("a")}, {Key: aws.String("c")}}},
	})

	want := []webdeploytest.Object{{Key: "b"}}
	if err != nil || !reflect.DeepEqual(bucket.Objects(), want) {
		t.Errorf("err=%v objects=%v, want %v", err, bucket.Objects(), want)
	}
}

func TestBucketDeleteObjects_OverMaxKeys_ReturnsError(t *testing.T) {
	// 条件: 1001 件を 1 回で DeleteObjects する。
	// 期待: S3 と同じくエラーになり、何も消えない。
	bucket := webdeploytest.NewBucket(bucketName)
	var identifiers []s3types.ObjectIdentifier
	for i := 0; i <= webdeploytest.MaxDeleteKeys; i++ {
		key := fmt.Sprintf("k%04d", i)
		bucket.Seed(key)
		identifiers = append(identifiers, s3types.ObjectIdentifier{Key: aws.String(key)})
	}

	_, err := bucket.DeleteObjects(context.Background(), &s3.DeleteObjectsInput{Bucket: aws.String(bucketName), Delete: &s3types.Delete{Objects: identifiers}})

	if err == nil || len(bucket.Objects()) != len(identifiers) {
		t.Errorf("err=%v remaining=%d, want error and %d remaining", err, len(bucket.Objects()), len(identifiers))
	}
}

func TestInvalidatorCreateInvalidation_Called_RecordsDistributionAndPaths(t *testing.T) {
	// 条件: ディストリビューション ID とパスを指定して CreateInvalidation する。
	// 期待: Invalidations にその内容が記録される。
	invalidator := &webdeploytest.Invalidator{}

	_, err := invalidator.CreateInvalidation(context.Background(), &cloudfront.CreateInvalidationInput{
		DistributionId: aws.String("DIST"),
		InvalidationBatch: &cftypes.InvalidationBatch{
			CallerReference: aws.String("ref"),
			Paths:           &cftypes.Paths{Quantity: aws.Int32(1), Items: []string{"/index.html"}},
		},
	})

	want := []webdeploytest.Invalidation{{DistributionID: "DIST", Paths: []string{"/index.html"}}}
	if err != nil || !reflect.DeepEqual(invalidator.Invalidations(), want) {
		t.Errorf("err=%v invalidations=%v, want %v", err, invalidator.Invalidations(), want)
	}
}

func TestInvalidatorCreateInvalidation_ErrorSet_ReturnsErrorAndRecordsNothing(t *testing.T) {
	// 条件: Error を設定して CreateInvalidation する。
	// 期待: その error を返し、記録は空。
	invalidator := &webdeploytest.Invalidator{Error: errors.New("boom")}

	_, err := invalidator.CreateInvalidation(context.Background(), &cloudfront.CreateInvalidationInput{})

	if !errors.Is(err, invalidator.Error) || len(invalidator.Invalidations()) != 0 {
		t.Errorf("err=%v invalidations=%v", err, invalidator.Invalidations())
	}
}

func TestBucketPutObject_CanceledContext_ReturnsContextError(t *testing.T) {
	// 条件: キャンセル済みの ctx で PutObject する。
	// 期待: context.Canceled を返し、何も置かれない。
	bucket := webdeploytest.NewBucket(bucketName)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := bucket.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucketName), Key: aws.String("a"), Body: strings.NewReader("")})

	if !errors.Is(err, context.Canceled) || len(bucket.Objects()) != 0 {
		t.Errorf("err=%v objects=%v", err, bucket.Objects())
	}
}
