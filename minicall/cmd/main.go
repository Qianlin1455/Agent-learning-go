package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"minicall/internal/llm"
	"minicall/internal/transport"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"minicall"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	question := strings.Join(os.Args[1:], " ")
	if strings.TrimSpace(question) == "" {
		return fmt.Errorf("请输入问题")
	}

	cfg, err := minicall.LoadConfigFromEnv()
	if err != nil {
		return err
	}

	return runOnce(ctx, cfg, question)
}

func runOnce(ctx context.Context, cfg minicall.Config, question string) error {
	payload := llm.ChatRequest{
		Model: cfg.Model,
		Messages: []llm.Message{
			{Role: llm.RoleUser,
				Content: question},
		},
		Stream: false,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		cfg.BaseURL+"/chat/completions",
		bytes.NewBuffer(body),
	)
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")

	client := transport.NewClient()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	result, err := parseResponse(resp.Body)
	if err != nil {
		return err
	}
	fmt.Println(result.Content)
	fmt.Printf("\nInput tokens: %d\n", result.InputTokens)
	fmt.Printf("Output tokens: %d\n", result.OutputTokens)
	fmt.Printf("Total tokens: %d\n",
		result.InputTokens+result.OutputTokens)
	return nil
}

func parseResponse(body io.Reader) (llm.ChatResponse, error) {
	var raw struct {
		Choices []struct {
			Message llm.Message `json:"message"`
		} `json:"choices"`

		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}

	if err := json.NewDecoder(body).Decode(&raw); err != nil {
		return llm.ChatResponse{}, err
	}

	if len(raw.Choices) == 0 {
		return llm.ChatResponse{}, fmt.Errorf("模型未返回 choices")
	}

	return llm.ChatResponse{
		Content:      raw.Choices[0].Message.Content,
		InputTokens:  raw.Usage.PromptTokens,
		OutputTokens: raw.Usage.CompletionTokens,
	}, nil
}
