package modelapi

import (
	"bufio"
	"encoding/json"
	"io"
)

type ollama struct{}

func (ollama) Request(c Config, messages []Message) (string, any, error) {
	options := map[string]any{"num_predict": c.MaxTokens}
	if c.ContextLimit > 0 {
		options["num_ctx"] = c.ContextLimit
	}
	if c.Temperature != nil {
		options["temperature"] = *c.Temperature
	}
	return "/api/chat", map[string]any{"model": c.Model, "messages": messages, "stream": c.Stream, "options": options}, nil
}

type chatChunk struct {
	Error      any     `json:"error"`
	Message    Message `json:"message"`
	Done       *bool   `json:"done"`
	Reason     string  `json:"done_reason"`
	Prompt     int     `json:"prompt_eval_count"`
	Completion int     `json:"eval_count"`
}

func (c chatChunk) usage() *Usage {
	if c.Prompt == 0 && c.Completion == 0 {
		return nil
	}
	return &Usage{c.Prompt, c.Completion, c.Prompt + c.Completion}
}

func (ollama) Read(r io.Reader, stream bool, accept func(string) error) (*Usage, error) {
	var c chatChunk
	consume := func(data []byte) error {
		c = chatChunk{}
		if json.Unmarshal(data, &c) != nil || c.Error != nil {
			return errIncomplete
		}
		if c.Reason == "length" {
			return errLimit
		}
		return accept(c.Message.Content)
	}
	if !stream {
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, errIncomplete
		}
		if err = consume(data); err != nil {
			return nil, err
		}
		if c.Done != nil && !*c.Done {
			return nil, errIncomplete
		}
		return c.usage(), nil
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxResponseBytes)
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		if err := consume(scanner.Bytes()); err != nil {
			return nil, err
		}
		if c.Done != nil && *c.Done {
			return c.usage(), nil
		}
	}
	return nil, errIncomplete
}
