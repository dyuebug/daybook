package modelapi

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"
)

type openAI struct{}

func (openAI) Request(c Config, messages []Message) (string, any, error) {
	lines, err := openAIMessages(messages)
	if err != nil {
		return "", nil, err
	}
	payload := map[string]any{"model": c.Model, "messages": lines, "stream": c.Stream, "max_tokens": c.MaxTokens}
	if c.Temperature != nil {
		payload["temperature"] = *c.Temperature
	}
	if c.Stream {
		payload["stream_options"] = map[string]bool{"include_usage": true}
	}
	return "/chat/completions", payload, nil
}

type completion struct {
	Error   any `json:"error"`
	Choices []struct {
		Message Message `json:"message"`
		Delta   Message `json:"delta"`
		Reason  string  `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Prompt     int `json:"prompt_tokens"`
		Completion int `json:"completion_tokens"`
		Total      int `json:"total_tokens"`
	} `json:"usage"`
}

func (openAI) Read(r io.Reader, stream bool, accept func(string) error) (*Usage, error) {
	var usage *Usage
	consume := func(data []byte) error {
		var c completion
		if json.Unmarshal(data, &c) != nil || c.Error != nil {
			return errIncomplete
		}
		if u := c.Usage; u != nil {
			total := u.Total
			if total == 0 {
				total = u.Prompt + u.Completion
			}
			usage = &Usage{u.Prompt, u.Completion, total}
		}
		if len(c.Choices) == 0 {
			if stream && c.Usage != nil {
				return nil
			}
			return errIncomplete
		}
		choice := c.Choices[0]
		switch choice.Reason {
		case "length":
			return errLimit
		case "", "stop":
		default:
			return errIncomplete
		}
		if stream {
			return accept(choice.Delta.Content)
		}
		return accept(choice.Message.Content)
	}
	if !stream {
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, errIncomplete
		}
		err = consume(data)
		return usage, err
	}

	// Chat Completions 每帧为一个 data 行。忽略空行、心跳及 SSE 元数据。
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxResponseBytes)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") || strings.HasPrefix(line, "id:") || strings.HasPrefix(line, "retry:") {
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			return nil, errIncomplete
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			return usage, nil
		}
		if err := consume([]byte(data)); err != nil {
			return nil, err
		}
	}
	return nil, errIncomplete
}

func openAIMessages(lines []Message) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var content any = line.Content
		if len(line.Images) > 0 {
			parts := []map[string]any{{"type": "text", "text": line.Content}}
			for _, encoded := range line.Images {
				data, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					return nil, &Error{400, "MODEL_IMAGE", "图片数据无效"}
				}
				_, format, err := image.DecodeConfig(bytes.NewReader(data))
				if err != nil || (format != "png" && format != "jpeg") {
					return nil, &Error{400, "MODEL_IMAGE", "图片格式无效"}
				}
				mime := "image/png"
				if format == "jpeg" {
					mime = "image/jpeg"
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + encoded}})
			}
			content = parts
		}
		out = append(out, map[string]any{"role": line.Role, "content": content})
	}
	return out, nil
}
