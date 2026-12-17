// Package catalog は提供するコマンドの一覧を組み立てる。
package catalog

import (
	"log/slog"
	"time"

	"github.com/disgoorg/disgo/discord"

	"discord-ai-assistant/internal/ask"
	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/config"
	"discord-ai-assistant/internal/help"
	"discord-ai-assistant/internal/imagegen"
	"discord-ai-assistant/internal/llm"
	"discord-ai-assistant/internal/summarize"
	"discord-ai-assistant/internal/translate"
	"discord-ai-assistant/internal/voicerecording"
	"discord-ai-assistant/internal/voicesummary"
	"discord-ai-assistant/internal/websearch"
	"discord-ai-assistant/internal/workspaceai"
	"discord-ai-assistant/internal/workspaceview"
)

// Dependencies はコマンドが必要とする依存。
type Dependencies struct {
	Generator      llm.TextGenerator
	ToolGenerator  llm.ToolGenerator
	Searcher       websearch.Searcher
	Logger         *slog.Logger
	ImageGenerator imagegen.Generator
	Translator     translate.Translator
	Fetcher        translate.AttachmentFetcher
	History        summarize.HistoryReader     // /summarize が会話履歴を読む
	Voice          voicesummary.Dependencies   // /summarize-voice が録音を受け付ける
	Recording      voicerecording.Dependencies // /record-start・/record-stop・/record-optout が録音を扱う
	Workspace      workspaceview.Deps          // /page・/table がワークスペースを読む。TableRows は設定から入れる
	WorkspaceAI    workspaceai.Deps            // /workspace が回答と変更の確認を扱う。Service などは Workspace と設定から入れる
	BotToken       string                      // 土台のコマンドは使わない。後続 spec のコマンドが受け取る
}

// Definitions は Discord へ登録する全コマンドの定義を、translate、ask、image、summarize、summarize-voice、record-start、record-stop、record-optout、page、table、workspace、help の順に返す。
// help は ingress が応答するため Registry には含めず、ここで足す。
func Definitions(cfg config.Config) []discord.ApplicationCommandCreate {
	return append(New(Dependencies{}, cfg).Definitions(), help.Definition())
}

// New は translate、ask、image、summarize、summarize-voice、record-start、record-stop、record-optout、page、table、workspace の順に
// コマンドを登録した Registry を返す。
func New(deps Dependencies, cfg config.Config) *command.Registry {
	workspace := deps.Workspace
	workspace.TableRows = cfg.WorkspaceView.TableRows
	workspaceAI := deps.WorkspaceAI
	workspaceAI.Service = workspace.Service
	workspaceAI.Generator = deps.ToolGenerator
	workspaceAI.Logger = deps.Logger
	workspaceAI.Clock = time.Now
	workspaceAI.WebBaseURL = workspace.WebBaseURL
	workspaceAI.StaffRoleID = workspace.StaffRoleID
	workspaceAI.MaxOutputTokens = int(cfg.WorkspaceAI.MaxOutputTokens)
	workspaceAI.MaxToolTurns = cfg.WorkspaceAI.MaxToolTurns
	workspaceAI.SystemPrompt = cfg.WorkspaceAI.SystemPrompt
	return command.NewRegistry(
		translate.New(deps.Translator, deps.Fetcher, cfg.Translate),
		ask.New(deps.ToolGenerator, deps.Searcher, cfg.Ask, time.Now, deps.Logger),
		imagegen.New(deps.Generator, deps.ImageGenerator, deps.Fetcher, cfg.Image),
		summarize.New(deps.Generator, deps.History, cfg.Summarize, time.Now),
		voicesummary.New(deps.Voice, cfg.SummarizeVoice),
		voicerecording.NewStartCommand(deps.Recording, cfg.Recording),
		voicerecording.NewStopCommand(deps.Recording),
		voicerecording.NewOptOutCommand(deps.Recording),
		workspaceview.NewPageCommand(workspace),
		workspaceview.NewTableCommand(workspace),
		workspaceai.NewCommand(workspaceAI),
	)
}
