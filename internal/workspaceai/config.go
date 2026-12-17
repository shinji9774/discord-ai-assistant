package workspaceai

// Config は /workspace の調整値と、モデルへの指示文。
type Config struct {
	MaxOutputTokens int32  `yaml:"max_output_tokens" validate:"min=1"`
	MaxToolTurns    int    `yaml:"max_tool_turns" validate:"min=1"`
	SystemPrompt    string `yaml:"system_prompt" validate:"notblank"`
}
