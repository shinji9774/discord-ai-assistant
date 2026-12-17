// Package webapi は Web ワークスペースの HTTP API（/api/*）を提供する。
package webapi

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
)

// MemberSearchLimit は /api/members が返す参加者の最大件数。
const MemberSearchLimit = 10

const (
	pathAPI          = "/api/"
	pathAuthLogin    = "GET /api/auth/login"
	pathAuthCallback = "GET /api/auth/callback"
	pathAuthLogout   = "POST /api/auth/logout"
	pathMe           = "GET /api/me"
	pathMembers      = "GET /api/members"
)

// Deps は NewHandler が使う依存。
type Deps struct {
	Auth      webauth.Authenticator
	Members   guildmember.Directory
	Workspace *workspace.Service
	WebOrigin string // scheme://host。書き込みの Origin と照合する
	Logger    *slog.Logger
	Clock     func() time.Time
	Random    io.Reader // state の生成に使う
}

type api struct{ deps Deps }

// NewHandler は /api/* の http.Handler を返す。認証の API（/api/auth/*）以外は、ログイン済みの参加者だけが使える。
func NewHandler(deps Deps) http.Handler {
	a := &api{deps: deps}

	protected := http.NewServeMux()
	protected.HandleFunc(pathMe, a.me)
	protected.HandleFunc(pathMembers, a.searchMembers)
	protected.HandleFunc(pathPagesList, a.listPages)
	protected.HandleFunc(pathPageCreate, a.createPage)
	protected.HandleFunc(pathPageGet, a.getPage)
	protected.HandleFunc(pathPagePut, a.putPage)
	protected.HandleFunc(pathPageOrder, a.patchPageOrder)
	protected.HandleFunc(pathPageTrash, a.trashPage)
	protected.HandleFunc(pathTablesList, a.listTables)
	protected.HandleFunc(pathTableCreate, a.createTable)
	protected.HandleFunc(pathTableGet, a.getTable)
	protected.HandleFunc(pathTableRename, a.renameTable)
	protected.HandleFunc(pathTablePlacements, a.tablePlacements)
	protected.HandleFunc(pathTableTrash, a.trashTable)
	protected.HandleFunc(pathColumnAdd, a.addColumn)
	protected.HandleFunc(pathColumnPatch, a.patchColumn)
	protected.HandleFunc(pathColumnDelete, a.deleteColumn)
	protected.HandleFunc(pathColumnOrder, a.putColumnOrder)
	protected.HandleFunc(pathRowAdd, a.addRow)
	protected.HandleFunc(pathRowDelete, a.deleteRow)
	protected.HandleFunc(pathCellsPatch, a.patchCells)
	protected.HandleFunc(pathViewAdd, a.addView)
	protected.HandleFunc(pathViewPut, a.putView)
	protected.HandleFunc(pathViewDelete, a.deleteView)
	protected.HandleFunc(pathTrashList, a.listTrash)
	protected.HandleFunc(pathTrashRestorePage, a.restorePage)
	protected.HandleFunc(pathTrashRestoreTbl, a.restoreTable)

	mux := http.NewServeMux()
	mux.HandleFunc(pathAuthLogin, a.login)
	mux.HandleFunc(pathAuthCallback, a.callback)
	mux.HandleFunc(pathAuthLogout, a.logout)
	mux.Handle(pathAPI, a.authenticate(protected))
	return a.logRequests(mux)
}

func (a *api) me(w http.ResponseWriter, r *http.Request) {
	session, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, meDTO(session))
}

func (a *api) searchMembers(w http.ResponseWriter, r *http.Request) {
	found, err := a.deps.Members.Search(r.Context(), r.URL.Query().Get(queryParamSearch), MemberSearchLimit)
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	members := make([]MemberDTO, 0, len(found))
	for _, m := range found {
		members = append(members, memberDTO(m))
	}
	writeJSON(w, http.StatusOK, members)
}

// queryParamSearch は参加者の検索語のクエリ名。
const queryParamSearch = "q"
