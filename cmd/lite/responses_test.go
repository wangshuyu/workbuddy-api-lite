package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponsesReplay(t *testing.T) {
	body, custom, err := responsesToChat([]byte(`{"model":"test","instructions":"help","reasoning":{"effort":"high"},"max_output_tokens":512,
 "tools":[{"type":"function","name":"read"},{"type":"custom","name":"patch"}],
 "input":[{"role":"user","content":[{"type":"input_text","text":"read"}]},
 {"type":"function_call","name":"read","call_id":"c1","arguments":"{}"},
 {"type":"custom_tool_call","name":"patch","call_id":"c2","input":"abc"},
 {"type":"function_call_output","call_id":"c1","output":"ok"},
 {"type":"custom_tool_call_output","call_id":"c2","output":[{"type":"input_text","text":"done"}]}]}`))
	var chat struct {
		Messages []obj
		Tools    []obj
	}
	if err != nil || json.Unmarshal(body, &chat) != nil || len(chat.Messages) != 5 || len(chat.Tools) != 2 || !custom["patch"].custom || len(chat.Messages[2]["tool_calls"].([]any)) != 2 || chat.Messages[4]["tool_call_id"] != "c2" || !strings.Contains(string(body), `"reasoning_effort":"high"`) || !strings.Contains(string(body), `"max_tokens":512`) {
		t.Fatal(err, string(body))
	}
	for _, input := range []string{`{"model":"test","input":"hi","previous_response_id":"x"}`, `{"model":"test","input":[{"type":"function_call_output","output":"?"}]}`} {
		if _, _, err := responsesToChat([]byte(input)); err == nil {
			t.Fatal(input)
		}
	}
}

func TestResponsesTools(t *testing.T) {
	const frames = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"read","arguments":"{"}},{"index":1,"id":"c2","type":"function","function":{"name":"patch","arguments":"{\"input\":\"abc\"}"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}

data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":3}}

data: [DONE]

`
	w := httptest.NewRecorder()
	if err := writeResponse(w, strings.NewReader(frames), "test", true, map[string]bool{"read": true, "patch": true}, map[string]responseTool{"patch": {custom: true}}); err != nil {
		t.Fatal(err, w.Body.String())
	}
	seq := 0
	var last obj
	for _, line := range strings.Split(w.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		last = nil
		if json.Unmarshal([]byte(line[6:]), &last) != nil || last["sequence_number"] != float64(seq) {
			t.Fatal(line)
		}
		seq++
	}
	resp := object(last["response"])
	output, _ := resp["output"].([]any)
	if last["type"] != "response.completed" || len(output) != 2 || object(output[0])["arguments"] != "{}" || object(output[1])["input"] != "abc" || object(resp["usage"])["total_tokens"] != float64(15) {
		t.Fatal(w.Body.String())
	}
}

func TestResponsesInterrupted(t *testing.T) {
	for input, want := range map[string]string{"": "response.failed", `data: {"choices":[{"delta":{"content":"partial"}}]}` + "\n\n": "response.incomplete"} {
		w := httptest.NewRecorder()
		err := writeResponse(w, strings.NewReader(input), "test", true, nil, nil)
		if (err != nil) != (want == "response.failed") || !strings.Contains(w.Body.String(), "event: "+want) || strings.Contains(w.Body.String(), "response.completed") {
			t.Fatal(err, w.Body.String())
		}
	}
}
