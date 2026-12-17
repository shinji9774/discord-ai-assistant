package webapi

import "net/http"

// 非公開の関数を、外部テストパッケージから検証するための公開名。
var (
	WriteError = writeError
	BadRequest = badRequest
	ActorOf    = actorOf
)

// MeHandlerWithoutMiddleware は、authenticate を通さずに /api/me のハンドラを返す。
func MeHandlerWithoutMiddleware(deps Deps) http.HandlerFunc { return (&api{deps: deps}).me }
