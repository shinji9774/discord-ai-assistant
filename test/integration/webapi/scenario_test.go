//go:build integration

package webapiit

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// cryptoRandom は crypto/rand を io.Reader として使う（state とセッション ID の乱数源）。
type cryptoRandom struct{}

func (cryptoRandom) Read(p []byte) (int, error) { return rand.Read(p) }

type pageResponse struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

func putPageBody(version int) string {
	return fmt.Sprintf(`{"title":"議事録","content":%s,"baseVersion":%d}`, pageContent, version)
}

// 条件: ログインしたスタッフがページを作り、保存し、古い version のまま保存し直す
// 内容: 1 回目の保存は 200 で version が進み、古い version での保存は 409 になる
func TestWebAPI_StaffSavesPageWithStaleVersion_ReturnsConflict(t *testing.T) {
	server := newAPIServer(t)
	cookies := server.loginAsStaff(t)
	_, createdBody := server.do(t, http.MethodPost, pathPages, `{"title":"議事録"}`, cookies)
	var created pageResponse
	mustNoError(t, json.Unmarshal([]byte(createdBody), &created))

	firstSave, firstBody := server.do(t, http.MethodPut, pathPages+"/"+created.ID, putPageBody(created.Version), cookies)
	staleSave, _ := server.do(t, http.MethodPut, pathPages+"/"+created.ID, putPageBody(created.Version), cookies)

	var saved pageResponse
	mustNoError(t, json.Unmarshal([]byte(firstBody), &saved))
	got := saveOutcome{firstSave.StatusCode, saved.Version, staleSave.StatusCode}
	want := saveOutcome{http.StatusOK, created.Version + 1, http.StatusConflict}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// saveOutcome は、ページの保存の観測値。
type saveOutcome struct {
	FirstStatus  int
	SavedVersion int
	StaleStatus  int
}
