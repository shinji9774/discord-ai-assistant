package discordapi_test

import (
	"testing"

	"discord-ai-assistant/internal/discordapi"
)

// 条件: 環境変数が未設定（空）
// 内容: disgo の既定のベース URL（https://discord.com/api/v10）を返す
func TestBaseURL_Unset_ReturnsDefault(t *testing.T) {
	got := discordapi.BaseURL("")

	if want := "https://discord.com/api/v10"; got != want {
		t.Errorf("BaseURL(\"\") = %q, want %q", got, want)
	}
}

// 条件: 環境変数に fake のルート URL が設定されている
// 内容: その値をそのまま返す
func TestBaseURL_Configured_ReturnsValueAsIs(t *testing.T) {
	const fakeURL = "http://127.0.0.1:50080"

	got := discordapi.BaseURL(fakeURL)

	if got != fakeURL {
		t.Errorf("BaseURL(%q) = %q, want the same value", fakeURL, got)
	}
}
