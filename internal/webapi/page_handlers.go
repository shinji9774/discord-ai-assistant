package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"discord-ai-assistant/internal/workspace"
)

const (
	pathPagesList  = "GET /api/pages"
	pathPageCreate = "POST /api/pages"
	pathPageGet    = "GET /api/pages/{id}"
	pathPagePut    = "PUT /api/pages/{id}"
	pathPageOrder  = "PATCH /api/pages/{id}/order"
	pathPageTrash  = "DELETE /api/pages/{id}"

	pathValueID = "id"

	// requestBodyLimit は要求の本文の上限（1 MiB）。ページ本文の上限（350KB）の判定はドメインに任せる。
	requestBodyLimit = 1 << 20
)

// createPageRequest は POST /api/pages の本文。どちらも省略できる。
type createPageRequest struct {
	Title string `json:"title"`
	Order string `json:"order"`
}

// putPageRequest は PUT /api/pages/{id} の本文。
type putPageRequest struct {
	Title       string          `json:"title"`
	Content     json.RawMessage `json:"content"`
	BaseVersion int             `json:"baseVersion"`
}

// patchPageOrderRequest は PATCH /api/pages/{id}/order の本文。
type patchPageOrderRequest struct {
	Order string `json:"order"`
}

// decodeBody は要求の本文を v に読む。上限（requestBodyLimit）を超えたときは、そのエラーを包まずに返す。
// 解析できないときは 400 になるよう badRequest で包む。
func decodeBody(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, requestBodyLimit)
	err := json.NewDecoder(r.Body).Decode(v)
	if err == nil {
		return nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return err
	}
	return badRequest(err)
}

func (a *api) listPages(w http.ResponseWriter, r *http.Request) {
	pages, err := a.deps.Workspace.ListPages(r.Context())
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	summaries := make([]PageSummaryDTO, 0, len(pages))
	for _, p := range pages {
		summaries = append(summaries, pageSummaryDTO(p))
	}
	writeJSON(w, http.StatusOK, summaries)
}

func (a *api) createPage(w http.ResponseWriter, r *http.Request) {
	session, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var req createPageRequest
	// 本文なしの POST は、題名も順序も省略した作成として扱う。
	if err := decodeBody(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, a.deps.Logger, err)
		return
	}
	page, err := a.deps.Workspace.CreatePage(r.Context(), actorOf(session), workspace.NewPage{Title: req.Title, Order: req.Order})
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, pageDTO(page))
}

func (a *api) getPage(w http.ResponseWriter, r *http.Request) {
	page, err := a.deps.Workspace.GetPage(r.Context(), workspace.PageID(r.PathValue(pathValueID)))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, pageDTO(page))
}

func (a *api) putPage(w http.ResponseWriter, r *http.Request) {
	session, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var req putPageRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	page, err := a.deps.Workspace.SavePage(r.Context(), actorOf(session), workspace.SavePageInput{
		ID:          workspace.PageID(r.PathValue(pathValueID)),
		Title:       req.Title,
		Content:     req.Content,
		BaseVersion: req.BaseVersion,
	})
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, pageDTO(page))
}

func (a *api) patchPageOrder(w http.ResponseWriter, r *http.Request) {
	var req patchPageOrderRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	if err := a.deps.Workspace.ReorderPage(r.Context(), workspace.PageID(r.PathValue(pathValueID)), req.Order); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) trashPage(w http.ResponseWriter, r *http.Request) {
	session, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if err := a.deps.Workspace.TrashPage(r.Context(), actorOf(session), workspace.PageID(r.PathValue(pathValueID))); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
