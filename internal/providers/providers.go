package providers

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/openai/openai-go"
)

type ProviderFunc func(ctx context.Context, prompt string) (string, error)

var Registry = map[string]ProviderFunc{
	"claude": callClaude,
	"openai": callOpenAI,
}

func callClaude(ctx context.Context, prompt string) (string, error) {
	var opts []option.RequestOption
	if token := os.Getenv("CLAUDE_OAUTH_TOKEN"); token != "" && os.Getenv("ANTHROPIC_API_KEY") == "" {
		opts = append(opts, option.WithHeader("Authorization", "Bearer "+token))
	}
	client := anthropic.NewClient(opts...)

	msg, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     "claude-sonnet-4-20250514",
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)),
		},
	})
	if err != nil {
		return "", err
	}

	var parts []string
	for _, block := range msg.Content {
		if block.Type == "text" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n"), nil
}

func callOpenAI(ctx context.Context, prompt string) (string, error) {
	client := openai.NewClient()

	resp, err := client.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model:     "gpt-4o",
		MaxTokens: openai.Int(1024),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.UserMessage(prompt),
		},
	})
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}
	return resp.Choices[0].Message.Content, nil
}
