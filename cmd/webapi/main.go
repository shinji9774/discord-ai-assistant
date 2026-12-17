// webapi は Web ワークスペースの API（Lambda Function URL）のエントリポイント。依存の組み立てだけを行う。
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"discord-ai-assistant/internal/bottoken"
	"discord-ai-assistant/internal/discordapi"
	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
)

const (
	envTableName              = "WORKSPACE_TABLE_NAME"
	envGuildID                = "GUILD_ID"
	envStaffRoleID            = "STAFF_ROLE_ID"
	envOAuthClientID          = "OAUTH_CLIENT_ID"
	envOAuthClientSecretParam = "OAUTH_CLIENT_SECRET_PARAMETER"
	envBotTokenParameter      = "BOT_TOKEN_PARAMETER"
	envWebBaseURLParameter    = "WEB_BASE_URL_PARAMETER"
	msgWebBaseURLInvalid      = "web base url is invalid"
	msgParameterLoadFailed    = "ssm parameter load failed"
	logKeyParameter           = "parameter"
	logKeyError               = "error"
	exitCodeStartupFailure    = 1
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		fmt.Fprintln(os.Stderr, "webapi:", err)
		os.Exit(exitCodeStartupFailure)
	}
}

func run(logger *slog.Logger) error {
	env, err := requireEnvs(envTableName, envGuildID, envStaffRoleID, envOAuthClientID,
		envOAuthClientSecretParam, envBotTokenParameter, envWebBaseURLParameter)
	if err != nil {
		return err
	}
	ctx := context.Background()
	awsConfig, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	ssmClient := ssm.NewFromConfig(awsConfig)
	clientSecret, err := loadParameter(ctx, logger, ssmClient, env[envOAuthClientSecretParam])
	if err != nil {
		return err
	}
	botToken, err := loadParameter(ctx, logger, ssmClient, env[envBotTokenParameter])
	if err != nil {
		return err
	}
	webBaseURL, err := loadParameter(ctx, logger, ssmClient, env[envWebBaseURLParameter])
	if err != nil {
		return err
	}

	endpoints, err := webapi.NewWebEndpoints(webBaseURL)
	if err != nil {
		logger.Error(msgWebBaseURLInvalid, logKeyParameter, env[envWebBaseURLParameter], logKeyError, err)
		return fmt.Errorf("%s", msgWebBaseURLInvalid)
	}
	discordBaseURL := discordapi.BaseURL(os.Getenv(discordapi.EnvBaseURL))
	dynamoClient := dynamodb.NewFromConfig(awsConfig)
	members := guildmember.NewDiscordDirectory(http.DefaultClient, discordBaseURL, botToken, env[envGuildID], time.Now)
	oauth := webauth.NewDiscordOAuth(http.DefaultClient, discordBaseURL, env[envOAuthClientID], clientSecret, endpoints.RedirectURL)
	authCfg := webauth.Config{ClientID: env[envOAuthClientID], RedirectURL: endpoints.RedirectURL, StaffRoleID: env[envStaffRoleID]}
	auth := webauth.NewAuthenticator(authCfg, oauth, members, webauth.NewDynamoSessionStore(dynamoClient, env[envTableName]), time.Now, rand.Reader)
	service := workspace.NewService(workspace.NewDynamoStore(dynamoClient, env[envTableName]), time.Now)

	handler := webapi.NewHandler(webapi.Deps{
		Auth:      auth,
		Members:   members,
		Workspace: service,
		WebOrigin: endpoints.Origin,
		Logger:    logger,
		Clock:     time.Now,
		Random:    rand.Reader,
	})
	lambda.Start(webapi.LambdaHandler(handler))
	return nil
}

// loadParameter は SSM のパラメータを読む。失敗したらパラメータ名をログに出す（値は出さない）。
func loadParameter(ctx context.Context, logger *slog.Logger, client *ssm.Client, name string) (string, error) {
	value, err := bottoken.Load(ctx, client, name)
	if err != nil {
		logger.Error(msgParameterLoadFailed, logKeyParameter, name, logKeyError, err)
		return "", fmt.Errorf("%s", msgParameterLoadFailed)
	}
	return value, nil
}

// requireEnvs は名前の環境変数をすべて読む。どれかが無ければエラー。
func requireEnvs(names ...string) (map[string]string, error) {
	values := make(map[string]string, len(names))
	for _, name := range names {
		value := os.Getenv(name)
		if value == "" {
			return nil, fmt.Errorf("%s is not set", name)
		}
		values[name] = value
	}
	return values, nil
}
