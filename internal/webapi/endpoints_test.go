package webapi_test

import (
	"testing"

	"discord-ai-assistant/internal/webapi"
)

// 条件: web base url が末尾のスラッシュ付き・なしの 2 通りで渡される
// 内容: どちらも Origin は末尾のスラッシュなし、RedirectURL は /api/auth/callback を付けた値になる
func TestWebEndpoints_TrailingSlash_Trimmed(t *testing.T) {
	want := webapi.WebEndpoints{Origin: "https://x.example", RedirectURL: "https://x.example/api/auth/callback"}

	withSlash, errWithSlash := webapi.NewWebEndpoints("https://x.example/")
	withoutSlash, errWithoutSlash := webapi.NewWebEndpoints("https://x.example")

	if errWithSlash != nil || errWithoutSlash != nil || withSlash != want || withoutSlash != want {
		t.Errorf("got %+v (%v) and %+v (%v), want both %+v", withSlash, errWithSlash, withoutSlash, errWithoutSlash, want)
	}
}

// 条件: port 付きの web base url が渡される
// 内容: Origin と RedirectURL に port が含まれる
func TestWebEndpoints_PortInBaseURL_KeptInOrigin(t *testing.T) {
	want := webapi.WebEndpoints{Origin: "http://localhost:50080", RedirectURL: "http://localhost:50080/api/auth/callback"}

	got, err := webapi.NewWebEndpoints("http://localhost:50080")

	if err != nil || got != want {
		t.Errorf("got %+v (%v), want %+v", got, err, want)
	}
}

// 条件: パス・クエリ・フラグメントが付いた、scheme か host が無い、または解析できない web base url が渡される
// 内容: どれもエラーを返す
func TestNewWebEndpoints_InvalidBaseURL_ReturnsError(t *testing.T) {
	invalid := map[string]string{
		"パス付き":      "https://x.example/app",
		"空":         "",
		"scheme 無し": "x.example",
		"host 無し":   "https:///",
		"クエリ付き":     "https://x.example?a=1",
		"フラグメント付き":  "https://x.example/#top",
		"解析不能":      "https://x.example:bad",
	}
	for name, baseURL := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := webapi.NewWebEndpoints(baseURL)

			if err == nil {
				t.Errorf("NewWebEndpoints(%q) = nil error, want error", baseURL)
			}
		})
	}
}
