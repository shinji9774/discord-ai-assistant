package webapi

import (
	"net/http"

	"discord-ai-assistant/internal/workspace"
)

const (
	pathTrashList        = "GET /api/trash"
	pathTrashRestorePage = "POST /api/trash/pages/{id}/restore"
	pathTrashRestoreTbl  = "POST /api/trash/tables/{id}/restore"
)

func (a *api) listTrash(w http.ResponseWriter, r *http.Request) {
	items, err := a.deps.Workspace.ListTrash(r.Context())
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	dtos := make([]TrashItemDTO, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, trashItemDTO(item))
	}
	writeJSON(w, http.StatusOK, dtos)
}

func (a *api) restorePage(w http.ResponseWriter, r *http.Request) {
	if err := a.deps.Workspace.RestorePage(r.Context(), workspace.PageID(r.PathValue(pathValueID))); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) restoreTable(w http.ResponseWriter, r *http.Request) {
	if err := a.deps.Workspace.RestoreTable(r.Context(), workspace.TableID(r.PathValue(pathValueID))); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
