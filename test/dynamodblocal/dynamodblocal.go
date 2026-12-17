// Package dynamodblocal は結合テスト用に DynamoDB Local のコンテナを起動し、ワークスペースのテーブルを作る。
package dynamodblocal

import (
	"context"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	envImage = "DYNAMODB_LOCAL_IMAGE"
	// defaultImage は CI の再現性のため版を固定する（2026-10-15 公開の最新版）。
	defaultImage = "amazon/dynamodb-local:3.3.2"

	containerPort = "8000/tcp"
	awsRegion     = "ap-northeast-1"
	indexName     = "GSI1"
)

// Start は DynamoDB Local を起動し、それにつないだクライアントと、コンテナを止める関数を返す。
func Start(ctx context.Context) (*dynamodb.Client, func(), error) {
	container, err := startContainer(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("start dynamodb-local: %w", err)
	}
	stop := func() { _ = testcontainers.TerminateContainer(container, testcontainers.StopContext(ctx)) }
	endpoint, err := containerEndpoint(ctx, container)
	if err != nil {
		stop()
		return nil, nil, fmt.Errorf("resolve endpoint: %w", err)
	}
	client := dynamodb.NewFromConfig(aws.Config{
		Region:      awsRegion,
		Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
	}, func(o *dynamodb.Options) { o.BaseEndpoint = aws.String(endpoint) })
	return client, stop, nil
}

func startContainer(ctx context.Context) (testcontainers.Container, error) {
	image := os.Getenv(envImage)
	if image == "" {
		image = defaultImage
	}
	return testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image,
			Cmd:          []string{"-jar", "DynamoDBLocal.jar", "-inMemory", "-sharedDb"},
			ExposedPorts: []string{containerPort},
			WaitingFor:   wait.ForListeningPort(containerPort),
		},
		Started: true,
	})
}

func containerEndpoint(ctx context.Context, c testcontainers.Container) (string, error) {
	host, err := c.Host(ctx)
	if err != nil {
		return "", err
	}
	port, err := c.MappedPort(ctx, containerPort)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("http://%s:%s", host, port.Port()), nil
}

// CreateWorkspaceTable は、design.md の物理モデルのテーブルと、INCLUDE 射影の GSI1 を作る。
func CreateWorkspaceTable(ctx context.Context, client *dynamodb.Client, tableName string) error {
	stringKey := func(name string) types.AttributeDefinition {
		return types.AttributeDefinition{AttributeName: aws.String(name), AttributeType: types.ScalarAttributeTypeS}
	}
	keySchema := func(hash, rng string) []types.KeySchemaElement {
		return []types.KeySchemaElement{
			{AttributeName: aws.String(hash), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(rng), KeyType: types.KeyTypeRange},
		}
	}
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:            aws.String(tableName),
		BillingMode:          types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{stringKey("PK"), stringKey("SK"), stringKey("GSI1PK"), stringKey("GSI1SK")},
		KeySchema:            keySchema("PK", "SK"),
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: aws.String(indexName),
			KeySchema: keySchema("GSI1PK", "GSI1SK"),
			Projection: &types.Projection{
				ProjectionType:   types.ProjectionTypeInclude,
				NonKeyAttributes: []string{"title", "name", "order", "embeddedTableIds", "deletedAt", "deletedBy", "ttl"},
			},
		}},
	})
	return err
}
