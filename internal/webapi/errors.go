package webapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
)

// ErrorCode は ApiError の code。
type ErrorCode string

const (
	CodeUnauthenticated ErrorCode = "unauthenticated"
	CodeNotMember       ErrorCode = "not_member"
	CodeForbidden       ErrorCode = "forbidden"
	CodeNotFound        ErrorCode = "not_found"
	CodeConflict        ErrorCode = "conflict"
	CodeInvalidValue    ErrorCode = "invalid_value"
	CodeRowLimit        ErrorCode = "row_limit"
	CodeTooLarge        ErrorCode = "too_large"
	CodeInTrash         ErrorCode = "in_trash"
	CodeBadRequest      ErrorCode = "bad_request"
	CodeInternal        ErrorCode = "internal"
)

// code ごとの、利用者向けの定型文。invalid_value は workspace.InvalidValueError の Reason を使う。
const (
	messageUnauthenticated = "ログインしてください。"
	messageNotMember       = "このサーバーの参加者ではありません。"
	messageForbidden       = "この操作を行う権限がありません。"
	messageNotFound        = "見つかりません。"
	messageConflict        = "他の人の変更と衝突しました。"
	messageRowLimit        = "行数の上限に達しています。"
	messageTooLarge        = "サイズの上限を超えています。"
	messageInTrash         = "ゴミ箱にあるため変更できません。"
	messageBadRequest      = "リクエストの形式が正しくありません。"
	messageInternal        = "サーバーでエラーが発生しました。"
)

const (
	contentTypeHeader = "Content-Type"
	contentTypeJSON   = "application/json"

	logMessageInternalError = "internal error"
	logKeyError             = "error"
)

// errorRule は、errors.Is で判定するエラーと、その HTTP ステータス・code・定型文の対応。
type errorRule struct {
	target  error
	status  int
	code    ErrorCode
	message string
}

var errorRules = []errorRule{
	{webauth.ErrUnauthenticated, http.StatusUnauthorized, CodeUnauthenticated, messageUnauthenticated},
	{webauth.ErrNotMember, http.StatusForbidden, CodeNotMember, messageNotMember},
	{workspace.ErrNotFound, http.StatusNotFound, CodeNotFound, messageNotFound},
	{workspace.ErrConflict, http.StatusConflict, CodeConflict, messageConflict},
	{workspace.ErrRowLimit, http.StatusConflict, CodeRowLimit, messageRowLimit},
	{workspace.ErrTooLarge, http.StatusRequestEntityTooLarge, CodeTooLarge, messageTooLarge},
	{workspace.ErrInTrash, http.StatusConflict, CodeInTrash, messageInTrash},
}

// badRequestError は、要求の形式が正しくない（JSON の解析失敗など）ことを表す。
type badRequestError struct{ cause error }

func (e *badRequestError) Error() string { return e.cause.Error() }

func (e *badRequestError) Unwrap() error { return e.cause }

// badRequest は、要求の本文の解析失敗などを 400 bad_request にするために err を包む。
func badRequest(err error) error { return &badRequestError{cause: err} }

// writeError は err を HTTP ステータスと ApiError にして書く。想定外のエラーは詳細をログにだけ出す。
func writeError(w http.ResponseWriter, logger *slog.Logger, err error) {
	status, body, known := classify(err)
	if !known {
		logger.Error(logMessageInternalError, logKeyError, err)
	}
	writeJSON(w, status, body)
}

// classify は err に対応するステータスと本文を返す。対応が無ければ known は false。
func classify(err error) (status int, body ApiError, known bool) {
	var invalid *workspace.InvalidValueError
	if errors.As(err, &invalid) {
		return http.StatusBadRequest, ApiError{Code: CodeInvalidValue, Message: invalid.Reason}, true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return http.StatusRequestEntityTooLarge, ApiError{Code: CodeTooLarge, Message: messageTooLarge}, true
	}
	var badReq *badRequestError
	if errors.As(err, &badReq) {
		return http.StatusBadRequest, ApiError{Code: CodeBadRequest, Message: messageBadRequest}, true
	}
	var conflict *workspace.ConflictError
	if errors.As(err, &conflict) {
		latest := pageDTO(conflict.Latest)
		return http.StatusConflict, ApiError{Code: CodeConflict, Message: messageConflict, Latest: &latest}, true
	}
	for _, rule := range errorRules {
		if errors.Is(err, rule.target) {
			return rule.status, ApiError{Code: rule.code, Message: rule.message}, true
		}
	}
	return http.StatusInternalServerError, ApiError{Code: CodeInternal, Message: messageInternal}, false
}

// writeAPIError は、エラーの値を介さずに code と定型文を直接書く（ミドルウェアの 403 など）。
func writeAPIError(w http.ResponseWriter, status int, code ErrorCode, message string) {
	writeJSON(w, status, ApiError{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set(contentTypeHeader, contentTypeJSON)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
