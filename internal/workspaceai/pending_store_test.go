package workspaceai_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspaceai"
	"discord-ai-assistant/internal/workspaceai/workspaceaitest"
)

var baseTime = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func newProposal(expiresAt time.Time) workspaceai.Proposal {
	return workspaceai.Proposal{
		ID:        "p-1",
		UserID:    "u-1",
		Kind:      workspaceai.KindUpdateRow,
		TableID:   "t-1",
		RowID:     "r-1",
		Cells:     map[workspace.ColumnID]workspace.CellValue{"c-1": workspace.CellValue(`"完了"`)},
		BaseCells: map[workspace.ColumnID]int{"c-1": 3},
		ExpiresAt: expiresAt,
	}
}

// 条件: 保存した確認待ちを、期限内に 1 回取り出す。
// 期待: 保存した内容がそのまま返る。
func TestTake_AfterSave_ReturnsSavedProposal(t *testing.T) {
	now := baseTime
	store := workspaceaitest.NewPendingStore(func() time.Time { return now })
	saved := newProposal(baseTime.Add(workspaceai.ProposalTTL))
	if err := store.Save(context.Background(), saved); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Take(context.Background(), saved.ID)

	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	if !reflect.DeepEqual(got, saved) {
		t.Errorf("Take = %+v, want %+v", got, saved)
	}
}

// 条件: 保存した確認待ちを 2 回続けて取り出す。
// 期待: 2 回目は ErrProposalGone を返す（条件付き削除のため 1 回しか実行されない）。
func TestTake_Twice_SecondReturnsErrProposalGone(t *testing.T) {
	store := workspaceaitest.NewPendingStore(func() time.Time { return baseTime })
	saved := newProposal(baseTime.Add(workspaceai.ProposalTTL))
	if err := store.Save(context.Background(), saved); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := store.Take(context.Background(), saved.ID); err != nil {
		t.Fatalf("first Take: %v", err)
	}

	_, err := store.Take(context.Background(), saved.ID)

	if !errors.Is(err, workspaceai.ErrProposalGone) {
		t.Errorf("second Take error = %v, want ErrProposalGone", err)
	}
}

// 条件: 保存から ProposalTTL（15 分）ちょうど経った時刻で取り出す。
// 期待: 期限切れとして ErrProposalGone を返す。
func TestTake_AfterExpiry_ReturnsErrProposalGone(t *testing.T) {
	now := baseTime
	store := workspaceaitest.NewPendingStore(func() time.Time { return now })
	saved := newProposal(baseTime.Add(workspaceai.ProposalTTL))
	if err := store.Save(context.Background(), saved); err != nil {
		t.Fatalf("Save: %v", err)
	}
	now = baseTime.Add(workspaceai.ProposalTTL)

	_, err := store.Take(context.Background(), saved.ID)

	if !errors.Is(err, workspaceai.ErrProposalGone) {
		t.Errorf("Take error = %v, want ErrProposalGone", err)
	}
}

// 条件: 期限の 1 ナノ秒前に取り出す。
// 期待: 期限内として確認待ちが返る。
func TestTake_JustBeforeExpiry_ReturnsProposal(t *testing.T) {
	now := baseTime
	store := workspaceaitest.NewPendingStore(func() time.Time { return now })
	saved := newProposal(baseTime.Add(workspaceai.ProposalTTL))
	if err := store.Save(context.Background(), saved); err != nil {
		t.Fatalf("Save: %v", err)
	}
	now = baseTime.Add(workspaceai.ProposalTTL - time.Nanosecond)

	got, err := store.Take(context.Background(), saved.ID)

	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	if !reflect.DeepEqual(got, saved) {
		t.Errorf("Take = %+v, want %+v", got, saved)
	}
}

// 条件: 保存していない ID を取り出す。
// 期待: ErrProposalGone を返す。
func TestTake_UnknownID_ReturnsErrProposalGone(t *testing.T) {
	store := workspaceaitest.NewPendingStore(func() time.Time { return baseTime })

	_, err := store.Take(context.Background(), "unknown")

	if !errors.Is(err, workspaceai.ErrProposalGone) {
		t.Errorf("Take error = %v, want ErrProposalGone", err)
	}
}

// 条件: ExpiresAt を持つ確認待ちから DynamoDB の項目を組み立てる。
// 期待: キーは PENDING#<id> と META、ttl は ExpiresAt の Unix 秒、payload は Proposal の JSON になる。
func TestPendingItem_Proposal_HasTTLEqualToExpiresAt(t *testing.T) {
	proposal := newProposal(baseTime.Add(workspaceai.ProposalTTL))
	payload, err := json.Marshal(proposal)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	want := map[string]types.AttributeValue{
		"PK":      &types.AttributeValueMemberS{Value: "PENDING#p-1"},
		"SK":      &types.AttributeValueMemberS{Value: "META"},
		"userId":  &types.AttributeValueMemberS{Value: "u-1"},
		"kind":    &types.AttributeValueMemberS{Value: "update_row"},
		"payload": &types.AttributeValueMemberS{Value: string(payload)},
		"ttl":     &types.AttributeValueMemberN{Value: "1797416100"},
	}

	got, err := workspaceai.PendingItem(proposal)

	if err != nil {
		t.Fatalf("PendingItem: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PendingItem = %v, want %v", got, want)
	}
}
