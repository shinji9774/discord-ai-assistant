package webdeploy_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/cfn"

	"discord-ai-assistant/internal/webdeploy"
)

const (
	testRequestID    = "req-1"
	testStackID      = "stack-1"
	testLogicalID    = "WebAssetsDeployment"
	reasonContains   = "put index.html: access denied"
	maxResponseBytes = 4096
)

// responseRecorder は ResponseURL として CloudFormation の代わりに PUT を受ける。
type responseRecorder struct {
	server *httptest.Server
	status int

	mu      sync.Mutex
	method  string
	rawBody []byte
}

func newResponseRecorder(t *testing.T, status int) *responseRecorder {
	t.Helper()
	recorder := &responseRecorder{status: status}
	recorder.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		recorder.mu.Lock()
		recorder.method = r.Method
		recorder.rawBody = raw
		recorder.mu.Unlock()
		w.WriteHeader(recorder.status)
	}))
	t.Cleanup(recorder.server.Close)
	return recorder
}

// received は受け取った応答の本文（JSON のまま）と HTTP メソッドを返す。
func (r *responseRecorder) received() (method string, raw []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.method, r.rawBody
}

// response は受け取った応答を cfn.Response として返す。
func (r *responseRecorder) response() cfn.Response {
	_, raw := r.received()
	var response cfn.Response
	_ = json.Unmarshal(raw, &response)
	return response
}

func (r *responseRecorder) event(requestType cfn.RequestType) cfn.Event {
	return cfn.Event{
		RequestType:       requestType,
		RequestID:         testRequestID,
		ResponseURL:       r.server.URL,
		LogicalResourceID: testLogicalID,
		StackID:           testStackID,
	}
}

func (r *responseRecorder) wantResponse(status cfn.StatusType, reason string) cfn.Response {
	return cfn.Response{
		Status:             status,
		RequestID:          testRequestID,
		LogicalResourceID:  testLogicalID,
		StackID:            testStackID,
		PhysicalResourceID: testBucketName,
		Reason:             reason,
	}
}

func TestHandleEvent_Delete_EmptiesBucketAndRespondsSuccess(t *testing.T) {
	// 条件: バケットにファイルがある状態で Delete が来る。
	// 期待: バケットが空になり、ResponseURL へ PUT で SUCCESS（PhysicalResourceId はバケット名）を返す。
	deployer, bucket, _ := newDeployer(fstest.MapFS{})
	bucket.Seed("index.html", "assets/app.js")
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestDelete))

	want := recorder.wantResponse(cfn.StatusSuccess, "")
	if err != nil || len(bucket.Objects()) != 0 || recorderMethod(recorder) != http.MethodPut || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v remaining=%v method=%s\ngot  %+v\nwant %+v", err, bucket.Objects(), recorderMethod(recorder), recorder.response(), want)
	}
}

func TestHandleEvent_Create_UploadsAndRespondsSuccess(t *testing.T) {
	// 条件: Create が来る。
	// 期待: ファイルが上がり、無効化され、SUCCESS を返す。
	deployer, bucket, invalidator := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestCreate))

	want := recorder.wantResponse(cfn.StatusSuccess, "")
	if err != nil || len(bucket.Objects()) != 1 || len(invalidator.Invalidations()) != 1 || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v objects=%v\ngot  %+v\nwant %+v", err, bucket.Objects(), recorder.response(), want)
	}
}

func TestHandleEvent_UploadFails_RespondsFailed(t *testing.T) {
	// 条件: Update で PutObject が失敗する。
	// 期待: 原因を含む Reason の FAILED を返す。
	deployer, bucket, _ := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	bucket.PutError = errAccessDenied
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestUpdate))

	want := recorder.wantResponse(cfn.StatusFailed, "upload assets: "+reasonContains)
	if err != nil || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v\ngot  %+v\nwant %+v", err, recorder.response(), want)
	}
}

func TestHandleEvent_Panics_RespondsFailed(t *testing.T) {
	// 条件: 処理中に panic する（Invalidator が nil）。
	// 期待: panic を伝えず、FAILED を返す。
	deployer, _, _ := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	deployer.Invalidator = nil
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestCreate))

	if err != nil || recorder.response().Status != cfn.StatusFailed || recorder.response().Reason == "" {
		t.Errorf("err=%v body=%+v, want FAILED with a reason", err, recorder.response())
	}
}

func TestHandleEvent_UnknownRequestType_RespondsFailed(t *testing.T) {
	// 条件: 未知の RequestType が来る。
	// 期待: FAILED を返す。
	deployer, _, _ := newDeployer(fstest.MapFS{})
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event("Other"))

	want := recorder.wantResponse(cfn.StatusFailed, `unsupported request type: "Other"`)
	if err != nil || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v\ngot  %+v\nwant %+v", err, recorder.response(), want)
	}
}

func TestHandleEvent_ResponseUrlRejects_ReturnsError(t *testing.T) {
	// 条件: ResponseURL が 200 以外を返す。
	// 期待: エラーを返す。
	deployer, _, _ := newDeployer(fstest.MapFS{})
	recorder := newResponseRecorder(t, http.StatusForbidden)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestDelete))

	if err == nil {
		t.Error("err = nil, want error")
	}
}

var errAccessDenied = errors.New("access denied")

func recorderMethod(r *responseRecorder) string {
	method, _ := r.received()
	return method
}

func TestHandleEvent_WorkCanceled_StillRespondsFailed(t *testing.T) {
	// 条件: ctx がキャンセルされた状態で Create が来る（作業は ctx のキャンセルで失敗する）。
	// 期待: 応答の PUT は別の ctx で送られ、FAILED が届く。
	deployer, _, _ := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	recorder := newResponseRecorder(t, http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := webdeploy.HandleEvent(ctx, deployer, recorder.server.Client(), recorder.event(cfn.RequestCreate))

	want := recorder.wantResponse(cfn.StatusFailed, "upload assets: put index.html: context canceled")
	if err != nil || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v\ngot  %+v\nwant %+v", err, recorder.response(), want)
	}
}

func TestHandleEvent_DeadlineWithinMargin_RespondsFailedBeforeDeadline(t *testing.T) {
	// 条件: Lambda の期限まで、応答用の余裕（10 秒）より短い時間しか無い。
	// 期待: 作業は期限切れで失敗するが、FAILED が届く。
	deployer, _, _ := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	recorder := newResponseRecorder(t, http.StatusOK)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := webdeploy.HandleEvent(ctx, deployer, recorder.server.Client(), recorder.event(cfn.RequestCreate))

	want := recorder.wantResponse(cfn.StatusFailed, "upload assets: put index.html: context deadline exceeded")
	if err != nil || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v\ngot  %+v\nwant %+v", err, recorder.response(), want)
	}
}

func TestHandleEvent_DeleteBucketAlreadyGone_RespondsSuccess(t *testing.T) {
	// 条件: Delete のときに、バケットが既に無い（NoSuchBucket）。
	// 期待: スタックの削除を止めないよう、SUCCESS を返す。
	deployer, _, _ := newDeployer(fstest.MapFS{})
	deployer.BucketName = "gone-bucket"
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestDelete))

	want := recorder.wantResponse(cfn.StatusSuccess, "")
	want.PhysicalResourceID = "gone-bucket"
	if err != nil || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v\ngot  %+v\nwant %+v", err, recorder.response(), want)
	}
}

func TestHandleEvent_ErrorTooLong_TruncatesReasonWithinLimit(t *testing.T) {
	// 条件: エラーの文が 4096 バイトを大きく超える（多バイト文字）。
	// 期待: 応答の本文が上限以内になり、Reason は先頭が残り、UTF-8 として正しい。
	deployer, bucket, _ := newDeployer(fstest.MapFS{"index.html": {Data: []byte("<html>")}})
	bucket.PutError = errors.New(strings.Repeat("あ", maxResponseBytes))
	recorder := newResponseRecorder(t, http.StatusOK)

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), recorder.event(cfn.RequestCreate))

	_, raw := recorder.received()
	reason := recorder.response().Reason
	if err != nil || len(raw) > maxResponseBytes || !strings.HasPrefix(reason, "upload assets: put index.html: あ") || !utf8.ValidString(reason) {
		t.Errorf("err=%v bodyBytes=%d reason=%.60q", err, len(raw), reason)
	}
}

func TestHandleEvent_DeleteForReplacedBucket_KeepsCurrentBucketAndRespondsSuccess(t *testing.T) {
	// 条件: バケットの置き換え後に、古いバケット名（PhysicalResourceId）で Delete が来る。
	// 期待: 現在のバケットは空にせず、古い PhysicalResourceId のまま SUCCESS を返す。
	deployer, bucket, _ := newDeployer(fstest.MapFS{})
	bucket.Seed("index.html")
	recorder := newResponseRecorder(t, http.StatusOK)
	event := recorder.event(cfn.RequestDelete)
	event.PhysicalResourceID = "old-bucket"

	err := webdeploy.HandleEvent(context.Background(), deployer, recorder.server.Client(), event)

	want := recorder.wantResponse(cfn.StatusSuccess, "")
	want.PhysicalResourceID = "old-bucket"
	if err != nil || len(bucket.Objects()) != 1 || !reflect.DeepEqual(recorder.response(), want) {
		t.Errorf("err=%v remaining=%v\ngot  %+v\nwant %+v", err, bucket.Objects(), recorder.response(), want)
	}
}
