package main

import (
	"encoding/json"
	"errors"
	"strings"
)

func str(v any) string { s, _ := v.(string); return s }
func object(v any) obj { m, _ := v.(obj); return m }

var badInput = errors.New("Invalid Responses input or tool definition")

// Stateless replay: the caller supplies the messages and tool results every turn.
func responsesToChat(body []byte) ([]byte, map[string]responseTool, error) {
	var req obj
	if json.Unmarshal(body, &req) != nil || strings.TrimSpace(str(req["model"])) == "" {
		return nil, nil, badInput
	}
	if req["previous_response_id"] != nil || req["conversation"] != nil || req["store"] == true || req["background"] == true {
		return nil, nil, errors.New("Only stateless Responses requests are supported. Set store=false and send the full input history")
	}
	chat := obj{}
	for _, k := range []string{"model", "stream", "temperature", "top_p", "parallel_tool_calls"} {
		if req[k] != nil {
			chat[k] = req[k]
		}
	}
	if n := req["max_output_tokens"]; n != nil {
		chat["max_tokens"] = n
	}
	if effort := object(req["reasoning"])["effort"]; effort != nil {
		chat["reasoning_effort"] = effort
	}
	if format := object(object(req["text"])["format"]); format != nil {
		if format["type"] == "json_schema" {
			delete(format, "type")
			format = obj{"type": "json_schema", "json_schema": format}
		}
		chat["response_format"] = format
	}
	specs := map[string]responseTool{}
	var tools []obj
	defs, ok := req["tools"].([]any)
	if !ok && req["tools"] != nil {
		return nil, nil, badInput
	}
	// Chat has a flat function list. Preserve the namespace for the return trip.
	var flat []any
	for _, d := range defs {
		group := object(d)
		if group["type"] != "namespace" {
			flat = append(flat, d)
			continue
		}
		children, _ := group["tools"].([]any)
		if len(children) == 0 || str(group["name"]) == "" {
			return nil, nil, badInput
		}
		for _, v := range children {
			f := object(v)
			if f == nil {
				return nil, nil, badInput
			}
			f["namespace"] = group["name"]
			flat = append(flat, f)
		}
	}
	for _, d := range flat {
		f := object(d)
		switch f["type"] {
		case "function", "custom":
			name := str(f["name"])
			if name == "" {
				return nil, nil, badInput
			}
			wire := toolName(f)
			if _, exists := specs[wire]; exists {
				return nil, nil, badInput
			}
			specs[wire] = responseTool{name, str(f["namespace"]), f["type"] == "custom"}
			f["name"] = wire
			delete(f, "namespace")
			if f["type"] == "custom" {
				f["parameters"] = obj{"type": "object", "properties": obj{"input": obj{"type": "string"}}, "required": []string{"input"}, "additionalProperties": false}
				delete(f, "format")
			}
			delete(f, "type")
			tools = append(tools, obj{"type": "function", "function": f})
		case "web_search", "web_search_preview":
			// Hosted search is unavailable. Keep the client's local tools usable.
		default:
			return nil, nil, errors.New("Unsupported tool type")
		}
	}
	if len(tools) > 0 {
		chat["tools"] = tools
	}
	if choice := req["tool_choice"]; choice != nil {
		if m := object(choice); m != nil {
			if (m["type"] != "function" && m["type"] != "custom") || str(m["name"]) == "" {
				return nil, nil, badInput
			}
			choice = obj{"type": "function", "function": obj{"name": toolName(m)}}
		}
		if len(tools) > 0 {
			chat["tool_choice"] = choice
		} else if choice != "auto" && choice != "none" {
			return nil, nil, badInput
		}
	}
	var messages []obj
	if s := req["instructions"]; s != nil {
		if _, ok := s.(string); !ok {
			return nil, nil, badInput
		}
		if s != "" {
			messages = append(messages, obj{"role": "system", "content": s})
		}
	}
	count := len(messages)
	items, ok := req["input"].([]any)
	if s, isText := req["input"].(string); isText {
		items = []any{obj{"role": "user", "content": s}}
	} else if !ok {
		return nil, nil, badInput
	}
	var calls []obj
	flush := func() {
		if len(calls) > 0 {
			messages = append(messages, obj{"role": "assistant", "tool_calls": calls})
			calls = nil
		}
	}
	for _, raw := range items {
		item := object(raw)
		id := str(item["call_id"])
		switch item["type"] {
		case "reasoning":
			continue
		case "function_call", "custom_tool_call":
			if id == "" || str(item["name"]) == "" {
				return nil, nil, badInput
			}
			args, ok := item["arguments"].(string)
			if item["type"] == "custom_tool_call" {
				_, ok = item["input"].(string)
				b, _ := json.Marshal(obj{"input": item["input"]})
				args = string(b)
			}
			if !ok {
				return nil, nil, badInput
			}
			calls = append(calls, obj{"type": "function", "id": id, "function": obj{"name": toolName(item), "arguments": args}})
		case "function_call_output", "custom_tool_call_output":
			flush()
			content, err := chatContent(item["output"], false)
			if err != nil || id == "" {
				return nil, nil, badInput
			}
			messages = append(messages, obj{"role": "tool", "tool_call_id": id, "content": content})
		case nil, "message":
			flush()
			role := str(item["role"])
			switch role {
			case "developer":
				role = "system"
			case "system", "user", "assistant":
			default:
				return nil, nil, badInput
			}
			content, err := chatContent(item["content"], role == "user")
			if err != nil {
				return nil, nil, err
			}
			messages = append(messages, obj{"role": role, "content": content})
		default:
			return nil, nil, errors.New("Unsupported Responses input item")
		}
	}
	flush()
	if len(messages) == count {
		return nil, nil, badInput
	}
	chat["messages"] = messages
	b, err := json.Marshal(chat)
	return b, specs, err
}

type responseTool struct {
	name, namespace string
	custom          bool
}

func toolName(f obj) string {
	if ns := str(f["namespace"]); ns != "" {
		return ns + "__" + str(f["name"])
	}
	return str(f["name"])
}

func chatContent(raw any, images bool) (any, error) {
	if s, ok := raw.(string); ok {
		return s, nil
	}
	parts, _ := raw.([]any)
	if len(parts) == 0 {
		return nil, badInput
	}
	var texts []string
	var out []obj
	for _, v := range parts {
		p := object(v)
		switch p["type"] {
		case "input_text", "output_text", "text":
			s, ok := p["text"].(string)
			if !ok {
				return nil, badInput
			}
			texts = append(texts, s)
			out = append(out, obj{"type": "text", "text": s})
		case "input_image":
			if !images || str(p["image_url"]) == "" {
				return nil, badInput
			}
			image := obj{"url": p["image_url"]}
			if p["detail"] != nil {
				image["detail"] = p["detail"]
			}
			out = append(out, obj{"type": "image_url", "image_url": image})
		default:
			return nil, badInput
		}
	}
	if len(texts) == len(parts) {
		return strings.Join(texts, "\n"), nil
	}
	return out, nil
}
