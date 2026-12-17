package webdeploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/cfn"
)

const (
	unexpectedPanicFormat = "unexpected panic: %v"
	// deadlineMargin は、作業の期限を Lambda の期限より早める余裕。応答を返す時間を残す。
	deadlineMargin = 10 * time.Second
	// responseTimeout は、応答の PUT にかける時間。作業の ctx とは別に数える。
	responseTimeout = 10 * time.Second
	// maxResponseBytes は、CloudFormation が受け付ける応答の本文の上限。
	maxResponseBytes = 4096
)

// HandleEvent は Create/Update で Upload、Delete で Empty を行い、結果を ev.ResponseURL へ PUT する。
// 処理が失敗しても panic しても期限が迫っても、FAILED を返す（返さないとスタックが止まる）。
func HandleEvent(ctx context.Context, d Deployer, client *http.Client, ev cfn.Event) error {
	response := cfn.NewResponse(&ev)
	response.PhysicalResourceID = d.BucketName
	response.Status = cfn.StatusSuccess
	if isStaleBucketDelete(d, ev) {
		response.PhysicalResourceID = ev.PhysicalResourceID
	} else if err := runWithMargin(ctx, d, ev.RequestType); err != nil {
		response.Status = cfn.StatusFailed
		response.Reason = err.Error()
	}
	respondCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), responseTimeout)
	defer cancel()
	return sendResponse(respondCtx, client, ev.ResponseURL, response)
}

// isStaleBucketDelete は、置き換えられた古いバケットへの Delete かを返す。現在のバケットは空にしない。
func isStaleBucketDelete(d Deployer, ev cfn.Event) bool {
	return ev.RequestType == cfn.RequestDelete && ev.PhysicalResourceID != "" && ev.PhysicalResourceID != d.BucketName
}

// runWithMargin は、応答を返す余裕を残した期限で作業する。
func runWithMargin(ctx context.Context, d Deployer, requestType cfn.RequestType) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return handleGuarded(ctx, d, requestType)
	}
	workCtx, cancel := context.WithDeadline(ctx, deadline.Add(-deadlineMargin))
	defer cancel()
	return handleGuarded(workCtx, d, requestType)
}

func handleGuarded(ctx context.Context, d Deployer, requestType cfn.RequestType) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf(unexpectedPanicFormat, recovered)
		}
	}()
	switch requestType {
	case cfn.RequestCreate, cfn.RequestUpdate:
		return d.Upload(ctx)
	case cfn.RequestDelete:
		return d.Empty(ctx)
	default:
		return fmt.Errorf("unsupported request type: %q", requestType)
	}
}

func sendResponse(ctx context.Context, client *http.Client, url string, response *cfn.Response) error {
	body, err := encodeWithinLimit(response)
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build response request: %w", err)
	}
	result, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("send response: %w", err)
	}
	defer result.Body.Close()
	_, _ = io.Copy(io.Discard, result.Body)
	if result.StatusCode != http.StatusOK {
		return fmt.Errorf("send response: status %d", result.StatusCode)
	}
	return nil
}

// encodeWithinLimit は応答を JSON にする。上限を超えるときは、Reason の末尾を文字の境界で切り詰める。
func encodeWithinLimit(response *cfn.Response) ([]byte, error) {
	for {
		body, err := json.Marshal(response)
		excess := len(body) - maxResponseBytes
		if err != nil || excess <= 0 || response.Reason == "" {
			return body, err
		}
		response.Reason = truncateAtRuneBoundary(response.Reason, max(len(response.Reason)-excess, 0))
	}
}

func truncateAtRuneBoundary(s string, size int) string {
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}
	return s[:size]
}
