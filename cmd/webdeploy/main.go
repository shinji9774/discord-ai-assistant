// webdeploy は、SPA を S3 に上げる CloudFormation カスタムリソースの Lambda のエントリポイント。依存の組み立てだけを行う。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/aws/aws-lambda-go/cfn"
	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-ai-assistant/internal/webdeploy"
)

const (
	envBucketName          = "WEB_BUCKET_NAME"
	envDistributionID      = "WEB_DISTRIBUTION_ID"
	envRoot                = "WEB_ROOT"
	defaultRoot            = "/web"
	exitCodeStartupFailure = 1
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		fmt.Fprintln(os.Stderr, "webdeploy:", err)
		os.Exit(exitCodeStartupFailure)
	}
}

func run(logger *slog.Logger) error {
	bucketName, err := requireEnv(envBucketName)
	if err != nil {
		return err
	}
	distributionID, err := requireEnv(envDistributionID)
	if err != nil {
		return err
	}
	root := os.Getenv(envRoot)
	if root == "" {
		root = defaultRoot
	}
	awsConfig, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	deployer := webdeploy.Deployer{
		Bucket:         s3.NewFromConfig(awsConfig),
		BucketName:     bucketName,
		Invalidator:    cloudfront.NewFromConfig(awsConfig),
		DistributionID: distributionID,
		Root:           os.DirFS(root),
	}
	lambda.Start(func(ctx context.Context, ev cfn.Event) error {
		err := webdeploy.HandleEvent(ctx, deployer, http.DefaultClient, ev)
		if err != nil {
			logger.Error("custom resource response failed", "error", err)
		}
		return err
	})
	return nil
}

func requireEnv(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	return value, nil
}
