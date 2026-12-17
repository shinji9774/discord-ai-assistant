package webdeploy_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/fstest"

	"discord-ai-assistant/internal/webdeploy"
	"discord-ai-assistant/internal/webdeploy/webdeploytest"
)

const (
	testBucketName     = "web-bucket"
	testDistributionID = "DIST123"
	cacheNoCache       = "no-cache"
	cacheImmutable     = "public, max-age=31536000, immutable"
	manyObjectsCount   = 2500
)

type uploadedMetadata struct {
	Key          string
	ContentType  string
	CacheControl string
}

func newDeployer(root fstest.MapFS) (webdeploy.Deployer, *webdeploytest.Bucket, *webdeploytest.Invalidator) {
	bucket := webdeploytest.NewBucket(testBucketName)
	invalidator := &webdeploytest.Invalidator{}
	deployer := webdeploy.Deployer{
		Bucket:         bucket,
		BucketName:     testBucketName,
		Invalidator:    invalidator,
		DistributionID: testDistributionID,
		Root:           root,
	}
	return deployer, bucket, invalidator
}

func metadataOf(bucket *webdeploytest.Bucket) []uploadedMetadata {
	var metadata []uploadedMetadata
	for _, object := range bucket.Objects() {
		metadata = append(metadata, uploadedMetadata{object.Key, object.ContentType, object.CacheControl})
	}
	return metadata
}

func TestUpload_IndexAndAssets_SetsContentTypeAndCacheControl(t *testing.T) {
	// 条件: index.html、assets/ 配下の js・css・woff2・svg、ルート直下の json と未知の拡張子のファイルがある。
	// 期待: キーは Root からの相対パス。assets/ の下だけ immutable、ほかは no-cache。
	//       Content-Type は表の値、表に無く mime にも無い拡張子は application/octet-stream。
	root := fstest.MapFS{
		"index.html":                 {Data: []byte("<html>")},
		"assets/app-1a2b.js":         {Data: []byte("js")},
		"assets/app-1a2b.css":        {Data: []byte("css")},
		"assets/fonts/inter.woff2":   {Data: []byte("font")},
		"assets/logo.svg":            {Data: []byte("svg")},
		"manifest.json":              {Data: []byte("{}")},
		"unknown.zzunknownextension": {Data: []byte("?")},
	}
	deployer, bucket, _ := newDeployer(root)

	err := deployer.Upload(context.Background())

	want := []uploadedMetadata{
		{"assets/app-1a2b.css", "text/css; charset=utf-8", cacheImmutable},
		{"assets/app-1a2b.js", "text/javascript; charset=utf-8", cacheImmutable},
		{"assets/fonts/inter.woff2", "font/woff2", cacheImmutable},
		{"assets/logo.svg", "image/svg+xml", cacheImmutable},
		{"index.html", "text/html; charset=utf-8", cacheNoCache},
		{"manifest.json", "application/json", cacheNoCache},
		{"unknown.zzunknownextension", "application/octet-stream", cacheNoCache},
	}
	if err != nil || !reflect.DeepEqual(metadataOf(bucket), want) {
		t.Errorf("err=%v\ngot  %v\nwant %v", err, metadataOf(bucket), want)
	}
}

func TestUpload_AfterPut_InvalidatesIndexHTML(t *testing.T) {
	// 条件: ファイルが 1 つある Root を上げる。
	// 期待: 上げた後に、指定のディストリビューションの /index.html だけが無効化される。
	deployer, _, invalidator := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})

	err := deployer.Upload(context.Background())

	want := []webdeploytest.Invalidation{{DistributionID: testDistributionID, Paths: []string{"/index.html"}}}
	if err != nil || !reflect.DeepEqual(invalidator.Invalidations(), want) {
		t.Errorf("err=%v invalidations=%v, want %v", err, invalidator.Invalidations(), want)
	}
}

func TestUpload_PutFails_ReturnsErrorWithoutInvalidating(t *testing.T) {
	// 条件: PutObject が失敗する。
	// 期待: 原因とキーを含むエラーを返し、無効化はしない。
	deployer, bucket, invalidator := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	bucket.PutError = errors.New("access denied")

	err := deployer.Upload(context.Background())

	wantMessage := "upload assets: put index.html: access denied"
	if err == nil || err.Error() != wantMessage || len(invalidator.Invalidations()) != 0 {
		t.Errorf("err=%v invalidations=%v, want %q and none", err, invalidator.Invalidations(), wantMessage)
	}
}

func TestUpload_InvalidationFails_ReturnsError(t *testing.T) {
	// 条件: CreateInvalidation が失敗する。
	// 期待: 原因を含むエラーを返す。
	deployer, _, invalidator := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	invalidator.Error = errors.New("throttled")

	err := deployer.Upload(context.Background())

	wantMessage := "invalidate /index.html: throttled"
	if err == nil || err.Error() != wantMessage {
		t.Errorf("err=%v, want %q", err, wantMessage)
	}
}

func TestUpload_OldObjectsExist_KeepsThem(t *testing.T) {
	// 条件: バケットに古い assets がある状態で上げる。
	// 期待: 古いファイルは消えずに残る（キャッシュ中の古い index.html が参照するため）。
	deployer, bucket, _ := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	bucket.Seed("assets/old-0000.js")

	err := deployer.Upload(context.Background())

	want := []uploadedMetadata{
		{"assets/old-0000.js", "", ""},
		{"index.html", "text/html; charset=utf-8", cacheNoCache},
	}
	if err != nil || !reflect.DeepEqual(metadataOf(bucket), want) {
		t.Errorf("err=%v\ngot  %v\nwant %v", err, metadataOf(bucket), want)
	}
}

func TestEmpty_ObjectsOverPageAndDeleteLimits_RemovesAll(t *testing.T) {
	// 条件: 2500 件あり、一覧は 1 ページ 1000 件、DeleteObjects は 1 回 1000 件まで。
	// 期待: ページ送りと分割をして、全件が消える。
	deployer, bucket, _ := newDeployer(fstest.MapFS{})
	for i := 0; i < manyObjectsCount; i++ {
		bucket.Seed(fmt.Sprintf("assets/f%05d.js", i))
	}

	err := deployer.Empty(context.Background())

	if err != nil || len(bucket.Objects()) != 0 {
		t.Errorf("err=%v remaining=%d, want none", err, len(bucket.Objects()))
	}
}

func TestEmpty_SmallPages_RemovesAllAcrossPages(t *testing.T) {
	// 条件: 一覧が 1 ページ 2 件で、5 件ある。
	// 期待: 全ページをたどって、全件が消える。
	deployer, bucket, _ := newDeployer(fstest.MapFS{})
	bucket.PageSize = 2
	bucket.Seed("a", "b", "c", "d", "e")

	err := deployer.Empty(context.Background())

	if err != nil || len(bucket.Objects()) != 0 {
		t.Errorf("err=%v remaining=%v, want none", err, bucket.Objects())
	}
}

func TestEmpty_EmptyBucket_Succeeds(t *testing.T) {
	// 条件: バケットが空。
	// 期待: エラーなし。
	deployer, _, _ := newDeployer(fstest.MapFS{})

	err := deployer.Empty(context.Background())

	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}
