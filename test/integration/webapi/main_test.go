//go:build integration

// Package webapiit は webapi と webauth を DynamoDB Local と Discord の fake に対して動かす結合テスト。
// ほかの結合テストのコンテナは起動せず、amazon/dynamodb-local だけを起動する。
package webapiit

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"discord-ai-assistant/test/dynamodblocal"
)

const tableName = "it-webapi"

// 結合テスト全体で共有する、DynamoDB Local へのクライアント。
var client *dynamodb.Client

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
	return m.Run()
}
