//go:build integration

// Package workspacestore は workspace.DynamoStore を DynamoDB Local に対して動かす結合テスト。
// ほかの結合テストのコンテナは起動せず、amazon/dynamodb-local だけを起動する。
package workspacestore

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/test/dynamodblocal"
)

const tableName = "it-workspace"

// 結合テスト全体で共有する、DynamoDB Local へのクライアントと、それにつないだ Store。
var (
	client *dynamodb.Client
	store  workspace.Store
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()
	c, stop, err := dynamodblocal.Start(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer stop()
	client = c
	if err := dynamodblocal.CreateWorkspaceTable(ctx, client, tableName); err != nil {
		fmt.Fprintf(os.Stderr, "create table: %v\n", err)
		return 1
	}
	store = workspace.NewDynamoStore(client, tableName)
	return m.Run()
}
