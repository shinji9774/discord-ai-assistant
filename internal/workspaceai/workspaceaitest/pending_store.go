// Package workspaceaitest は workspaceai.PendingStore のインメモリ実装を置く。
package workspaceaitest

import (
	"context"
	"sync"
	"time"

	"discord-ai-assistant/internal/workspaceai"
)

// PendingStore は DynamoDB 実装と同じ取り出しの規則（1 回だけ、期限切れは取り出せない）を持つ workspaceai.PendingStore のインメモリ実装。
type PendingStore struct {
	mu        sync.Mutex
	clock     func() time.Time
	proposals map[string]workspaceai.Proposal
}

var _ workspaceai.PendingStore = (*PendingStore)(nil)

func NewPendingStore(clock func() time.Time) *PendingStore {
	return &PendingStore{clock: clock, proposals: map[string]workspaceai.Proposal{}}
}

func (s *PendingStore) Save(_ context.Context, p workspaceai.Proposal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proposals[p.ID] = p
	return nil
}

func (s *PendingStore) Take(_ context.Context, id string) (workspaceai.Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.proposals[id]
	if !ok {
		return workspaceai.Proposal{}, workspaceai.ErrProposalGone
	}
	delete(s.proposals, id)
	if p.ExpiredAt(s.clock()) {
		return workspaceai.Proposal{}, workspaceai.ErrProposalGone
	}
	return p, nil
}
