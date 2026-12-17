package webapi_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"discord-ai-assistant/internal/webapi"
)

const (
	lambdaPath       = "/api/pages"
	lambdaPostMethod = "POST"
	lambdaGetMethod  = "GET"
	lambdaBody       = `{"title":"日本語"}`
)

func lambdaRequest(method, rawPath, rawQuery string) events.LambdaFunctionURLRequest {
	return events.LambdaFunctionURLRequest{
		RawPath:        rawPath,
		RawQueryString: rawQuery,
		RequestContext: events.LambdaFunctionURLRequestContext{
			HTTP: events.LambdaFunctionURLRequestContextHTTPDescription{Method: method},
		},
	}
}

func invokeLambda(t *testing.T, h http.Handler, req events.LambdaFunctionURLRequest) events.LambdaFunctionURLResponse {
	t.Helper()
	resp, err := webapi.LambdaHandler(h)(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// 条件: Cookies を 2 つ持ち、本文が base64 の要求が届く
// 内容: Cookie ヘッダは "; " でつながれ、本文はデコードされてハンドラに届く
func TestLambdaHandler_CookiesAndBase64Body_ReachHandler(t *testing.T) {
	type received struct{ Cookie, Body string }
	var got received
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = received{Cookie: r.Header.Get("Cookie"), Body: string(body)}
	})
	req := lambdaRequest(lambdaPostMethod, lambdaPath, "")
	req.Cookies = []string{"a=1", "b=2"}
	req.Body = base64.StdEncoding.EncodeToString([]byte(lambdaBody))
	req.IsBase64Encoded = true

	invokeLambda(t, h, req)

	want := received{Cookie: "a=1; b=2", Body: lambdaBody}
	if got != want {
		t.Errorf("ハンドラが受けた値: got %+v, want %+v", got, want)
	}
}

// 条件: ハンドラが Set-Cookie を 2 つと Content-Type を返す
// 内容: Set-Cookie は Cookies に移り、Headers には残らない。本文はテキストのまま返る
func TestLambdaHandler_SetCookieHeaders_MovedToCookies(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "a", Value: "1", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "b", Value: "2", Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, lambdaBody)
	})
	req := lambdaRequest(lambdaGetMethod, lambdaPath, "")

	got := invokeLambda(t, h, req)

	want := events.LambdaFunctionURLResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       lambdaBody,
		Cookies:    []string{"a=1; Path=/", "b=2; Path=/"},
	}
	assertLambdaResponse(t, got, want)
}

// 条件: ハンドラが同じ名前のヘッダを複数の値で返す
// 内容: Headers には ", " でつないだ 1 つの値になる
func TestLambdaHandler_MultiValueHeader_JoinedWithComma(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		w.Header().Add("Vary", "Cookie")
	})
	req := lambdaRequest(lambdaGetMethod, lambdaPath, "")

	got := invokeLambda(t, h, req)

	want := events.LambdaFunctionURLResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Vary": "Origin, Cookie"},
	}
	assertLambdaResponse(t, got, want)
}

// 条件: クエリ付きの要求に、ハンドラが 302 と Location を返す
// 内容: クエリはハンドラに届き、ステータスコードと Location が応答に載る
func TestLambdaHandler_RedirectWithQuery_ReturnsStatusAndLocation(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/done?code="+r.URL.Query().Get("code"))
		w.WriteHeader(http.StatusFound)
	})
	req := lambdaRequest(lambdaGetMethod, "/api/auth/callback", "code=abc&state=xyz")

	got := invokeLambda(t, h, req)

	want := events.LambdaFunctionURLResponse{
		StatusCode: http.StatusFound,
		Headers:    map[string]string{"Location": "/done?code=abc"},
	}
	assertLambdaResponse(t, got, want)
}

func assertLambdaResponse(t *testing.T, got, want events.LambdaFunctionURLResponse) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("応答: got %+v, want %+v", got, want)
	}
}
