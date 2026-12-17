// Package webauthtest は webauth.SessionStore のインメモリ fake を持つ。
package webauthtest

import (
	"context"
	"slices"
	"sync"

	"discord-ai-assistant/internal/webauth"
)

// SessionStore は webauth.SessionStore のインメモリ実装。
type SessionStore struct {
	mu       sync.Mutex
	sessions map[string]webauth.Session
}

var _ webauth.SessionStore = (*SessionStore)(nil)

func NewSessionStore() *SessionStore {
	return &SessionStore{sessions: map[string]webauth.Session{}}
}

func (s *SessionStore) Save(_ context.Context, idHash string, session webauth.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[idHash] = session
	return nil
}

func (s *SessionStore) Update(_ context.Context, idHash string, session webauth.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[idHash]; !ok {
		return webauth.ErrUnauthenticated
	}
	s.sessions[idHash] = session
	return nil
}

func (s *SessionStore) Get(_ context.Context, idHash string) (webauth.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[idHash]
	if !ok {
		return webauth.Session{}, webauth.ErrUnauthenticated
	}
	return session, nil
}

func (s *SessionStore) Delete(_ context.Context, idHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, idHash)
	return nil
}

// Keys は保存されているキーを昇順で返す（テストで、保存のキーを確かめるために使う）。
func (s *SessionStore) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.sessions))
	for k := range s.sessions {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
