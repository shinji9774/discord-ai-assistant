// Package webdeploytest は webdeploy のテスト用のインメモリ fake を置く。
package webdeploytest

import (
	"context"
	"fmt"
	"io"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// MaxDeleteKeys は S3 の DeleteObjects が 1 回で受け付ける最大件数。
const MaxDeleteKeys = 1000

// Object は上げられたオブジェクトのうち、検証に使う項目。
type Object struct {
	Key          string
	ContentType  string
	CacheControl string
	Body         string
}

// Bucket は webdeploy.Bucket のインメモリ実装。
type Bucket struct {
	Name     string
	PageSize int   // ListObjectsV2 の 1 ページの件数。0 なら MaxDeleteKeys。
	PutError error // 空でなければ PutObject が返す。
	objects  map[string]Object
}

// NewBucket は name のバケットを表す空の fake を返す。
func NewBucket(name string) *Bucket {
	return &Bucket{Name: name, objects: map[string]Object{}}
}

// Seed はオブジェクトを直接置く。
func (b *Bucket) Seed(keys ...string) {
	for _, key := range keys {
		b.objects[key] = Object{Key: key}
	}
}

// Objects は置かれているオブジェクトをキー順に返す。
func (b *Bucket) Objects() []Object {
	objects := make([]Object, 0, len(b.objects))
	for _, object := range b.objects {
		objects = append(objects, object)
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	return objects
}

func (b *Bucket) PutObject(ctx context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	if err := b.check(ctx, in.Bucket); err != nil {
		return nil, err
	}
	if b.PutError != nil {
		return nil, b.PutError
	}
	body, err := io.ReadAll(in.Body)
	if err != nil {
		return nil, err
	}
	key := aws.ToString(in.Key)
	b.objects[key] = Object{
		Key:          key,
		ContentType:  aws.ToString(in.ContentType),
		CacheControl: aws.ToString(in.CacheControl),
		Body:         string(body),
	}
	return &s3.PutObjectOutput{}, nil
}

// ListObjectsV2 はキー順に PageSize 件ずつ返す。ContinuationToken は直前に返した最後のキー。
func (b *Bucket) ListObjectsV2(ctx context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	if err := b.check(ctx, in.Bucket); err != nil {
		return nil, err
	}
	pageSize := b.PageSize
	if pageSize == 0 {
		pageSize = MaxDeleteKeys
	}
	after := aws.ToString(in.ContinuationToken)
	out := &s3.ListObjectsV2Output{}
	for _, object := range b.Objects() {
		if object.Key <= after {
			continue
		}
		if len(out.Contents) == pageSize {
			out.IsTruncated = aws.Bool(true)
			out.NextContinuationToken = out.Contents[len(out.Contents)-1].Key
			return out, nil
		}
		out.Contents = append(out.Contents, s3types.Object{Key: aws.String(object.Key)})
	}
	return out, nil
}

// DeleteObjects は MaxDeleteKeys を超える件数を S3 と同じく拒否する。
func (b *Bucket) DeleteObjects(ctx context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	if err := b.check(ctx, in.Bucket); err != nil {
		return nil, err
	}
	if len(in.Delete.Objects) > MaxDeleteKeys {
		return nil, fmt.Errorf("too many keys: %d (max %d)", len(in.Delete.Objects), MaxDeleteKeys)
	}
	for _, identifier := range in.Delete.Objects {
		delete(b.objects, aws.ToString(identifier.Key))
	}
	return &s3.DeleteObjectsOutput{}, nil
}

// check は ctx が終わっていないことと、バケットが存在することを確かめる。
func (b *Bucket) check(ctx context.Context, name *string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if aws.ToString(name) != b.Name {
		return &s3types.NoSuchBucket{Message: aws.String(aws.ToString(name))}
	}
	return nil
}
