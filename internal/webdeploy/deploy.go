// Package webdeploy は、イメージに同梱した SPA を S3 に上げ、CloudFront の /index.html を無効化する。
package webdeploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	invalidationPath        = "/index.html"
	assetsPrefix            = "assets/"
	cacheControlNoCache     = "no-cache"
	cacheControlImmutable   = "public, max-age=31536000, immutable"
	defaultContentType      = "application/octet-stream"
	maxKeysPerDeleteRequest = 1000
)

// contentTypes は拡張子ごとの Content-Type。実行環境の mime.types に頼らないため自前で持つ。
var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".svg":         "image/svg+xml",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".png":         "image/png",
	".ico":         "image/x-icon",
	".map":         "application/json",
	".txt":         "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json",
}

// Bucket は aws-sdk-go-v2 の *s3.Client が満たす最小の形。
type Bucket interface {
	PutObject(ctx context.Context, in *s3.PutObjectInput, opts ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	ListObjectsV2(ctx context.Context, in *s3.ListObjectsV2Input, opts ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	DeleteObjects(ctx context.Context, in *s3.DeleteObjectsInput, opts ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

// Invalidator は aws-sdk-go-v2 の *cloudfront.Client が満たす最小の形。
type Invalidator interface {
	CreateInvalidation(ctx context.Context, in *cloudfront.CreateInvalidationInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateInvalidationOutput, error)
}

// Deployer は Root の SPA をバケットへ上げ、バケットを空にする。
type Deployer struct {
	Bucket         Bucket
	BucketName     string
	Invalidator    Invalidator
	DistributionID string
	Root           fs.FS
}

// Upload は Root の全ファイルを上げ、最後に /index.html を無効化する。古いファイルは消さない。
func (d Deployer) Upload(ctx context.Context) error {
	err := fs.WalkDir(d.Root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		return d.putFile(ctx, name)
	})
	if err != nil {
		return fmt.Errorf("upload assets: %w", err)
	}
	if err := d.invalidateIndex(ctx); err != nil {
		return fmt.Errorf("invalidate %s: %w", invalidationPath, err)
	}
	return nil
}

func (d Deployer) putFile(ctx context.Context, key string) error {
	body, err := fs.ReadFile(d.Root, key)
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	_, err = d.Bucket.PutObject(ctx, &s3.PutObjectInput{
		Bucket:       aws.String(d.BucketName),
		Key:          aws.String(key),
		Body:         bytes.NewReader(body),
		ContentType:  aws.String(contentTypeOf(key)),
		CacheControl: aws.String(cacheControlOf(key)),
	})
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

func (d Deployer) invalidateIndex(ctx context.Context) error {
	_, err := d.Invalidator.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{
		DistributionId: aws.String(d.DistributionID),
		InvalidationBatch: &cftypes.InvalidationBatch{
			CallerReference: aws.String(strconv.FormatInt(time.Now().UnixNano(), 10)),
			Paths: &cftypes.Paths{
				Quantity: aws.Int32(1),
				Items:    []string{invalidationPath},
			},
		},
	})
	return err
}

// Empty はバケットの全オブジェクトを消す。バケットが既に無ければ何もしない。
func (d Deployer) Empty(ctx context.Context) error {
	keys, err := d.listKeys(ctx)
	var noSuchBucket *s3types.NoSuchBucket
	if errors.As(err, &noSuchBucket) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list objects: %w", err)
	}
	for start := 0; start < len(keys); start += maxKeysPerDeleteRequest {
		end := min(start+maxKeysPerDeleteRequest, len(keys))
		if err := d.deleteKeys(ctx, keys[start:end]); err != nil {
			return fmt.Errorf("delete objects: %w", err)
		}
	}
	return nil
}

func (d Deployer) listKeys(ctx context.Context) ([]string, error) {
	var keys []string
	var token *string
	for {
		out, err := d.Bucket.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(d.BucketName),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, object := range out.Contents {
			keys = append(keys, aws.ToString(object.Key))
		}
		if !aws.ToBool(out.IsTruncated) {
			return keys, nil
		}
		token = out.NextContinuationToken
	}
}

func (d Deployer) deleteKeys(ctx context.Context, keys []string) error {
	identifiers := make([]s3types.ObjectIdentifier, 0, len(keys))
	for _, key := range keys {
		identifiers = append(identifiers, s3types.ObjectIdentifier{Key: aws.String(key)})
	}
	out, err := d.Bucket.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(d.BucketName),
		Delete: &s3types.Delete{Objects: identifiers, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return err
	}
	if len(out.Errors) > 0 {
		failed := out.Errors[0]
		return fmt.Errorf("%d objects not deleted (first: %s: %s)", len(out.Errors), aws.ToString(failed.Key), aws.ToString(failed.Message))
	}
	return nil
}

func contentTypeOf(key string) string {
	extension := strings.ToLower(path.Ext(key))
	if known, ok := contentTypes[extension]; ok {
		return known
	}
	if detected := mime.TypeByExtension(extension); detected != "" {
		return detected
	}
	return defaultContentType
}

func cacheControlOf(key string) string {
	if strings.HasPrefix(key, assetsPrefix) {
		return cacheControlImmutable
	}
	return cacheControlNoCache
}
