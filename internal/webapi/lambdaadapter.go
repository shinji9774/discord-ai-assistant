package webapi

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

const (
	headerCookie    = "Cookie"
	headerSetCookie = "Set-Cookie"

	cookieSeparator      = "; "
	headerValueSeparator = ", "
	querySeparator       = "?"
)

// LambdaHandler は、Lambda Function URL のイベントを http.Handler への要求に変換し、応答をイベントに戻す。
// 応答の本文はテキストのまま返す（この API は JSON とリダイレクトしか返さない）。
func LambdaHandler(h http.Handler) func(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	return func(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
		httpReq, err := toHTTPRequest(ctx, req)
		if err != nil {
			return events.LambdaFunctionURLResponse{}, err
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httpReq)
		return toLambdaResponse(rec.Result())
	}
}

func toHTTPRequest(ctx context.Context, req events.LambdaFunctionURLRequest) (*http.Request, error) {
	body, err := requestBody(req)
	if err != nil {
		return nil, err
	}
	target := req.RawPath
	if req.RawQueryString != "" {
		target += querySeparator + req.RawQueryString
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.RequestContext.HTTP.Method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	for name, value := range req.Headers {
		httpReq.Header.Set(name, value)
	}
	if len(req.Cookies) > 0 {
		httpReq.Header.Set(headerCookie, strings.Join(req.Cookies, cookieSeparator))
	}
	return httpReq, nil
}

func requestBody(req events.LambdaFunctionURLRequest) (string, error) {
	if !req.IsBase64Encoded {
		return req.Body, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(req.Body)
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}

func toLambdaResponse(res *http.Response) (events.LambdaFunctionURLResponse, error) {
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return events.LambdaFunctionURLResponse{}, err
	}
	headers := make(map[string]string, len(res.Header))
	for name, values := range res.Header {
		if name == headerSetCookie {
			continue
		}
		headers[name] = strings.Join(values, headerValueSeparator)
	}
	return events.LambdaFunctionURLResponse{
		StatusCode: res.StatusCode,
		Headers:    headers,
		Body:       string(body),
		Cookies:    res.Header.Values(headerSetCookie),
	}, nil
}
