package workspace

import "errors"

var (
	ErrNotFound = errors.New("見つかりません")
	ErrConflict = errors.New("他の人の変更と衝突しました")
	ErrRowLimit = errors.New("行数の上限に達しています")
	ErrTooLarge = errors.New("サイズの上限を超えています")
	ErrInTrash  = errors.New("ごみ箱にあります")
)

// ConflictError はページの保存が他の人の変更と衝突したことを表し、最新のページを持つ。
type ConflictError struct{ Latest Page }

func (e *ConflictError) Error() string { return ErrConflict.Error() }

func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

// CellConflictError はセルの更新が他の人の変更と衝突したことを表し、最新のセルを持つ。
type CellConflictError struct{ Latest Cell }

func (e *CellConflictError) Error() string { return ErrConflict.Error() }

func (e *CellConflictError) Is(target error) bool { return target == ErrConflict }

// InvalidValueError はセルの値が列の型に合わないことを表す。Reason は利用者向けの日本語。
type InvalidValueError struct{ Reason string }

func (e *InvalidValueError) Error() string { return e.Reason }
