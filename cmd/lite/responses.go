package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wangshuyu/workbuddy2api-test/internal/upstream"
)

// StreamHint normalizes the upstream into Chat SSE. Both output modes consume
// the same frames, including repaired tool calls and synthetic truncation.
type responseWriter struct {
	w        http.ResponseWriter
	stream   bool
	seq      int
	response obj
	items    []obj
	text     strings.Builder
	message  int
	calls    map[int]*responseCall
	specs    map[string]responseTool
	finish   string
	err      error
}
type responseCall struct {
	index    int
	id, name string
	args     strings.Builder
}

func writeResponse(w http.ResponseWriter, r io.Reader, model string, stream bool, allowed map[string]bool, specs map[string]responseTool) error {
	s := &responseWriter{w: w, stream: stream, message: -1, specs: specs, calls: map[int]*responseCall{},
		response: obj{"id": "resp_" + secret(), "object": "response", "created_at": time.Now().Unix(), "model": model, "status": "in_progress", "output": []obj{}, "error": nil, "incomplete_details": nil, "usage": nil}}
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		s.emit("response.created", obj{"response": s.response})
		s.emit("response.in_progress", obj{"response": s.response})
	}
	err := upstream.StreamHint(s, r, nil, upstream.WithMarkupRepair(upstream.NewMarkupRepair(allowed, false)))
	if err == nil {
		err = s.complete()
	}
	if err != nil && s.err == nil {
		s.response["status"] = "failed"
		s.response["error"] = obj{"code": "server_error", "message": "Upstream response failed"}
		s.emit("response.failed", obj{"response": s.response})
	} else if err == nil && !stream {
		reply(w, s.response)
	}
	return err
}

func (s *responseWriter) emit(kind string, data obj) {
	if !s.stream || s.err != nil {
		return
	}
	data["type"] = kind
	data["sequence_number"] = s.seq
	s.seq++
	b, _ := json.Marshal(data)
	_, s.err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", kind, b)
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
}

// StreamHint writes each normalized data frame in a single Write.
func (s *responseWriter) Header() http.Header { return http.Header{} }
func (s *responseWriter) WriteHeader(int)     {}
func (s *responseWriter) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	line := strings.TrimSpace(string(p))
	if !strings.HasPrefix(line, "data:") || line == "data: [DONE]" {
		return len(p), nil
	}
	var chunk struct {
		Error   any
		Usage   obj
		Choices []struct {
			Finish string `json:"finish_reason"`
			Delta  struct {
				Content string
				Calls   []struct {
					Index    int
					ID       string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
	}
	if json.Unmarshal([]byte(strings.TrimSpace(line[5:])), &chunk) != nil || chunk.Error != nil {
		return 0, errors.New("invalid upstream frame")
	}
	if u := chunk.Usage; u != nil {
		input, _ := u["prompt_tokens"].(float64)
		output, _ := u["completion_tokens"].(float64)
		cached, _ := object(u["prompt_tokens_details"])["cached_tokens"].(float64)
		reasoning, _ := object(u["completion_tokens_details"])["reasoning_tokens"].(float64)
		s.response["usage"] = obj{"input_tokens": input, "output_tokens": output, "total_tokens": input + output,
			"input_tokens_details": obj{"cached_tokens": cached}, "output_tokens_details": obj{"reasoning_tokens": reasoning}}
	}
	for _, c := range chunk.Choices {
		if c.Finish != "" {
			s.finish = c.Finish
		}
		if c.Delta.Content != "" {
			s.addText(c.Delta.Content)
		}
		for _, tc := range c.Delta.Calls {
			call := s.calls[tc.Index]
			if call == nil {
				call = &responseCall{index: -1}
				s.calls[tc.Index] = call
			}
			if tc.ID != "" {
				call.id = tc.ID
			}
			if tc.Function.Name != "" {
				call.name = tc.Function.Name
			}
			delta := tc.Function.Arguments
			call.args.WriteString(delta)
			if call.index < 0 {
				if call.name == "" {
					continue
				}
				if call.id == "" {
					call.id = "call_" + secret()
				}
				item := obj{"id": "fc_" + secret(), "type": "function_call", "call_id": call.id, "name": call.name, "arguments": "", "status": "in_progress"}
				spec := s.specs[call.name]
				if spec.namespace != "" {
					item["name"] = spec.name
					item["namespace"] = spec.namespace
				}
				if spec.custom {
					item["type"] = "custom_tool_call"
					item["input"] = ""
					delete(item, "arguments")
				}
				call.index = s.addItem(item)
				delta = call.args.String()
			}
			item := s.items[call.index]
			if delta != "" && item["type"] == "function_call" {
				s.emit("response.function_call_arguments.delta", obj{"item_id": item["id"], "output_index": call.index, "delta": delta})
			}
		}
	}
	if s.err != nil {
		return 0, s.err
	}
	return len(p), nil
}

func (s *responseWriter) addItem(item obj) int {
	i := len(s.items)
	s.items = append(s.items, item)
	s.emit("response.output_item.added", obj{"output_index": i, "item": item})
	return i
}
func (s *responseWriter) addText(delta string) {
	if s.message < 0 {
		s.message = s.addItem(obj{"id": "msg_" + secret(), "type": "message", "role": "assistant", "status": "in_progress", "content": []obj{}})
		s.emit("response.content_part.added", obj{"item_id": s.items[s.message]["id"], "output_index": s.message, "content_index": 0, "part": obj{"type": "output_text", "text": "", "annotations": []any{}}})
	}
	s.text.WriteString(delta)
	s.emit("response.output_text.delta", obj{"item_id": s.items[s.message]["id"], "output_index": s.message, "content_index": 0, "delta": delta})
}

func (s *responseWriter) complete() error {
	status := "completed"
	switch s.finish {
	case "length", "content_filter":
		status = "incomplete"
		reason := s.finish
		if reason == "length" {
			reason = "max_output_tokens"
		}
		s.response["incomplete_details"] = obj{"reason": reason}
	case "", "stop", "tool_calls", "function_call":
		if len(s.items) == 0 {
			return errors.New("empty response")
		}
	default:
		return errors.New("unexpected finish reason")
	}
	// Validate the entire batch before publishing any executable tool item.
	for _, call := range s.calls {
		if call.index < 0 {
			return errors.New("missing tool name")
		}
		item := s.items[call.index]
		args := call.args.String()
		if item["type"] == "custom_tool_call" {
			var v struct{ Input *string }
			if json.Unmarshal([]byte(args), &v) != nil || v.Input == nil {
				if status == "completed" {
					return errors.New("invalid custom tool input")
				}
			} else {
				item["input"] = *v.Input
			}
		} else {
			if status == "completed" && !json.Valid([]byte(args)) {
				return errors.New("invalid tool arguments")
			}
			item["arguments"] = args
		}
	}
	for i, item := range s.items {
		item["status"] = status
		id := item["id"]
		switch item["type"] {
		case "message":
			part := obj{"type": "output_text", "text": s.text.String(), "annotations": []any{}}
			item["content"] = []obj{part}
			s.emit("response.output_text.done", obj{"item_id": id, "output_index": i, "content_index": 0, "text": s.text.String()})
			s.emit("response.content_part.done", obj{"item_id": id, "output_index": i, "content_index": 0, "part": part})
		case "function_call":
			if status == "incomplete" {
				continue
			}
			s.emit("response.function_call_arguments.done", obj{"item_id": id, "output_index": i, "name": item["name"], "arguments": item["arguments"]})
		case "custom_tool_call":
			if status == "incomplete" {
				continue
			}
			s.emit("response.custom_tool_call_input.delta", obj{"item_id": id, "output_index": i, "delta": item["input"]})
			s.emit("response.custom_tool_call_input.done", obj{"item_id": id, "output_index": i, "input": item["input"]})
		}
		s.emit("response.output_item.done", obj{"output_index": i, "item": item})
	}
	s.response["status"] = status
	if len(s.items) > 0 {
		s.response["output"] = s.items
	}
	s.emit("response."+status, obj{"response": s.response})
	return s.err
}
