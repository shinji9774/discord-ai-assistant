package workspaceview

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

const (
	testWebBaseURL = "https://web.example"
	testGuildID    = "guild-1"
	testStaffRole  = "role-staff"
	testTableRows  = 10
	testRowLimit   = 1000
)

var fixedNow = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

type scenario struct {
	store *workspacetest.MemoryStore
	deps  Deps
}

func newScenario() *scenario {
	store := workspacetest.NewMemoryStore()
	svc := workspace.NewService(store, func() time.Time { return fixedNow })
	return &scenario{store: store, deps: Deps{
		Service:     svc,
		WebBaseURL:  testWebBaseURL,
		GuildID:     testGuildID,
		StaffRoleID: testStaffRole,
		TableRows:   testTableRows,
	}}
}

func (s *scenario) addPage(t *testing.T, id, title, order, content string) {
	t.Helper()
	page := workspace.Page{
		PageMeta: workspace.PageMeta{ID: workspace.PageID(id), Title: title, Order: order},
		Content:  json.RawMessage(content),
		Version:  1,
	}
	if err := s.store.CreatePage(context.Background(), page); err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
}

func (s *scenario) addTable(t *testing.T, table workspace.Table, views ...workspace.View) {
	t.Helper()
	ctx := context.Background()
	if err := s.store.PutTableMeta(ctx, table, 0); err != nil {
		t.Fatalf("PutTableMeta: %v", err)
	}
	for _, v := range views {
		if err := s.store.PutView(ctx, table.ID, v); err != nil {
			t.Fatalf("PutView: %v", err)
		}
	}
}

func (s *scenario) addRow(t *testing.T, tableID workspace.TableID, id, order string, cells map[workspace.ColumnID]string) {
	t.Helper()
	row := workspace.Row{ID: workspace.RowID(id), Order: order, Cells: map[workspace.ColumnID]workspace.Cell{}}
	for col, text := range cells {
		row.Cells[col] = workspace.Cell{Value: json.RawMessage(fmt.Sprintf("%q", text))}
	}
	if err := s.store.InsertRow(context.Background(), tableID, row, testRowLimit); err != nil {
		t.Fatalf("InsertRow: %v", err)
	}
}

func invocation(name, option, value string, roleIDs ...string) command.Invocation {
	return command.Invocation{
		CommandName:   name,
		Options:       map[string]string{option: value},
		GuildID:       testGuildID,
		MemberRoleIDs: roleIDs,
	}
}

func assertReply(t *testing.T, got command.Result, err error, wantText string) {
	t.Helper()
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got.Guidance != nil {
		t.Fatalf("案内で終わった: %+v", got)
	}
	if got.Text != wantText || got.Format != command.TextFormatMarkdown {
		t.Errorf("Execute() = %q (format %v), want %q (markdown)", got.Text, got.Format, wantText)
	}
}

func assertGuided(t *testing.T, got command.Result, err error, wantText, wantReason string) {
	t.Helper()
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got.Guidance == nil || got.Guidance.Reason != wantReason || got.Text != wantText {
		t.Errorf("Execute() = %+v, want 案内 %q (reason %q)", got, wantText, wantReason)
	}
}

func paragraph(text string) string {
	return `[{"id":"b1","type":"paragraph","props":{},"content":[{"type":"text","text":"` + text + `","styles":{}}],"children":[]}]`
}

func joinLines(lines ...string) string { return strings.Join(lines, "\n") }

// afterSearchStore は、検索の後に選んだページや表の読み出し結果を差し替える MemoryStore。
// 検索の後に消えた、またはゴミ箱に入ったものを、fake のまま再現する。
type afterSearchStore struct {
	*workspacetest.MemoryStore
	getPage  func(workspace.Page, error) (workspace.Page, error)
	getTable func(workspace.TableSnapshot, error) (workspace.TableSnapshot, error)
}

func (s afterSearchStore) GetPage(ctx context.Context, id workspace.PageID) (workspace.Page, error) {
	page, err := s.MemoryStore.GetPage(ctx, id)
	if s.getPage == nil {
		return page, err
	}
	return s.getPage(page, err)
}

func (s afterSearchStore) GetTable(ctx context.Context, id workspace.TableID) (workspace.TableSnapshot, error) {
	snapshot, err := s.MemoryStore.GetTable(ctx, id)
	if s.getTable == nil {
		return snapshot, err
	}
	return s.getTable(snapshot, err)
}

func (s *scenario) useStore(store workspace.Store) {
	s.deps.Service = workspace.NewService(store, func() time.Time { return fixedNow })
}

var trashedMark = &workspace.TrashMark{DeletedAt: fixedNow, PurgeAt: fixedNow.Add(24 * time.Hour)}
