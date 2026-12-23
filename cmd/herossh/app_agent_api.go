package main

// Talking to the three kinds of API the assistant speaks, with tools:
//   anthropic  Claude's Messages API (and compatible servers)
//   responses  OpenAI's Responses API, which its current models need for tools
//   openai     Chat Completions, which most other providers speak
// The page keeps the conversation. It gets each answer of the model back as it came ("raw") and
// sends it again unchanged, as the APIs require between tool steps.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type aiCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type aiTurn struct {
	Format string          `json:"format"`
	Raw    json.RawMessage `json:"raw,omitempty"`
	Calls  []aiCall        `json:"calls,omitempty"`
}

type aiResult struct {
	ID     string `json:"id"`
	Output string `json:"output"`
	Error  bool   `json:"error,omitempty"`
}

// aiEntry is one step of a conversation: what the user said, an answer, or tool results.
type aiEntry struct {
	Role    string     `json:"role"` // user, assistant, tool
	Content string     `json:"content,omitempty"`
	Turn    *aiTurn    `json:"turn,omitempty"`
	Results []aiResult `json:"results,omitempty"`
}

type aiChatInput struct {
	Messages []aiEntry `json:"messages"`
}

const (
	aiMaxEntries = 60
	aiMaxBytes   = 600 << 10
)

func entrySize(e aiEntry) int {
	n := len(e.Content)
	if e.Turn != nil {
		n += len(e.Turn.Raw)
	}
	for _, r := range e.Results {
		n += len(r.Output)
	}
	return n
}

// trimEntries drops the oldest questions, whole: an answer must keep the results that belong to it.
func trimEntries(in []aiEntry) []aiEntry {
	size := 0
	for _, e := range in {
		size += entrySize(e)
	}
	start := 0
	for len(in)-start > aiMaxEntries || size > aiMaxBytes {
		next := start + 1
		for next < len(in) && in[next].Role != "user" {
			next++
		}
		if next >= len(in) {
			break // the question being worked on stays
		}
		for _, e := range in[start:next] {
			size -= entrySize(e)
		}
		start = next
	}
	in = in[start:]
	for len(in) > 0 && in[0].Role != "user" {
		in = in[1:]
	}
	return in
}

func (t aiTarget) wire() string {
	if t.id == "openai" {
		return "responses"
	}
	return t.format
}

func (t aiTarget) chatPath() string {
	switch t.wire() {
	case "anthropic":
		return "/messages"
	case "responses":
		return "/responses"
	}
	return "/chat/completions"
}

type jsonMap = map[string]any

// claudeContent is a message's content as a list, so two messages of one side can be joined.
func appendClaude(msgs []jsonMap, role string, blocks []any) []jsonMap {
	if n := len(msgs); n > 0 && msgs[n-1]["role"] == role {
		msgs[n-1]["content"] = append(msgs[n-1]["content"].([]any), blocks...)
		return msgs
	}
	return append(msgs, jsonMap{"role": role, "content": blocks})
}

func (t aiTarget) chatBody(in aiChatInput) ([]byte, error) {
	entries := trimEntries(in.Messages)
	if len(entries) == 0 || (entries[len(entries)-1].Role != "user" && entries[len(entries)-1].Role != "tool") {
		return nil, errors.New("type a question first")
	}
	wire := t.wire()
	system := aiSystem
	if t.textTag != "" {
		entries = textEntries(entries, t.textTag)
		system += textToolPrompt(t.textTag)
	}
	body := jsonMap{"model": t.model, "stream": true}
	var msgs []jsonMap
	var items []any  // Responses API
	matched := false // whether the last answer's tool calls are in the request
	for _, e := range entries {
		var raw []any
		if e.Role == "assistant" && e.Turn != nil && e.Turn.Format == wire && len(e.Turn.Raw) > 0 {
			if err := json.Unmarshal(e.Turn.Raw, &raw); err != nil {
				return nil, errors.New("the chat history is damaged; clear the chat")
			}
		}
		if e.Role == "assistant" {
			matched = len(raw) > 0
		}
		switch {
		case e.Role == "user" && wire == "anthropic":
			msgs = appendClaude(msgs, "user", []any{jsonMap{"type": "text", "text": e.Content}})
		case e.Role == "user" && wire == "responses":
			items = append(items, jsonMap{"role": "user", "content": e.Content})
		case e.Role == "user":
			msgs = append(msgs, jsonMap{"role": "user", "content": e.Content})
		case e.Role == "assistant" && len(raw) > 0 && wire == "anthropic":
			msgs = appendClaude(msgs, "assistant", raw)
		case e.Role == "assistant" && len(raw) > 0 && wire == "responses":
			items = append(items, raw...)
		case e.Role == "assistant" && len(raw) > 0:
			for _, m := range raw {
				if x, ok := m.(map[string]any); ok {
					msgs = append(msgs, x)
				}
			}
		case e.Role == "assistant" && strings.TrimSpace(e.Content) != "":
			// an answer from another provider: its words only
			switch wire {
			case "anthropic":
				msgs = appendClaude(msgs, "assistant", []any{jsonMap{"type": "text", "text": e.Content}})
			case "responses":
				items = append(items, jsonMap{"role": "assistant", "content": e.Content})
			default:
				msgs = append(msgs, jsonMap{"role": "assistant", "content": e.Content})
			}
		case e.Role == "tool" && matched:
			for _, r := range e.Results {
				switch wire {
				case "anthropic":
					block := jsonMap{"type": "tool_result", "tool_use_id": r.ID, "content": r.Output}
					if r.Error {
						block["is_error"] = true
					}
					msgs = appendClaude(msgs, "user", []any{block})
				case "responses":
					items = append(items, jsonMap{"type": "function_call_output", "call_id": r.ID, "output": r.Output})
				default:
					msgs = append(msgs, jsonMap{"role": "tool", "tool_call_id": r.ID, "content": r.Output})
				}
			}
		}
	}
	var tools []any
	if t.textTag == "" {
		for _, d := range agentTools {
			switch wire {
			case "anthropic":
				tools = append(tools, jsonMap{"name": d.name, "description": d.desc, "input_schema": d.schema()})
			case "responses":
				tools = append(tools, jsonMap{"type": "function", "name": d.name, "description": d.desc, "parameters": d.schema(), "strict": false})
			default:
				tools = append(tools, jsonMap{"type": "function", "function": jsonMap{"name": d.name, "description": d.desc, "parameters": d.schema()}})
			}
		}
		body["tools"] = tools
	}
	switch wire {
	case "anthropic":
		body["system"], body["messages"], body["max_tokens"] = system, msgs, aiMaxTokens
	case "responses":
		body["instructions"], body["input"] = system, items
		body["store"], body["include"] = false, []string{"reasoning.encrypted_content"}
	default:
		body["messages"] = append([]jsonMap{{"role": "system", "content": system}}, msgs...)
	}
	return json.Marshal(body)
}

// aiChat asks the provider, calls emit with each piece of the answer and returns the whole turn.
func (a *appAPI) aiChat(ctx context.Context, in aiChatInput, emit func(string) error) (*aiTurn, error) {
	t, err := a.aiTargetFor("")
	if err != nil {
		return nil, err
	}
	if t.model == "" {
		return nil, errors.New("choose a model first")
	}
	// A custom provider may not take tools the usual way for a model. An OpenAI-style one is then
	// tried on the Responses API, which OpenAI's newest models need, and after that, as for any
	// custom provider, tools are asked for in the text of the answer.
	chatStyle := t.id == "custom" && t.format == "openai"
	style, model := t.format, t.base+"\n"+t.model
	a.connMu.Lock()
	if a.toolTag == "" {
		a.toolTag = newID()
	}
	tag := a.toolTag
	if t.id == "custom" {
		switch a.toolWay[model] {
		case "responses":
			if chatStyle {
				t.format = "responses"
			}
		case "text":
			t.textTag = tag
		}
	}
	a.connMu.Unlock()
	remember := func(way string) {
		a.connMu.Lock()
		if a.toolWay == nil {
			a.toolWay = map[string]string{}
		}
		a.toolWay[model] = way
		a.connMu.Unlock()
	}
	trying := false // the Responses API, after Chat Completions said no
	asText := func() { t.format, t.textTag, trying = style, tag, false }
	said := false
	say := func(s string) error { said = true; return emit(s) }
	for {
		body, err := t.chatBody(in)
		if err != nil {
			return nil, err
		}
		req, err := t.request(ctx, http.MethodPost, t.endpoint(t.chatPath()), body)
		if err != nil {
			return nil, err
		}
		resp, err := aiClient().Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			err := apiError(resp)
			aboutTools := resp.StatusCode == 400 && strings.Contains(strings.ToLower(err.Error()), "tool")
			switch {
			case t.id != "custom" || t.textTag != "":
				return nil, err
			case trying && resp.StatusCode != 401 && resp.StatusCode != 403 && resp.StatusCode != 429:
				asText()
			case aboutTools && chatStyle && t.format == "openai":
				t.format, trying = "responses", true
			case aboutTools:
				asText()
			default:
				return nil, err
			}
			continue
		}
		if t.textTag != "" {
			filter := &textFilter{marker: "```tool-" + tag, emit: emit}
			turn, err := readAIStream(resp.Body, t.wire(), filter.add)
			if err != nil {
				return nil, err
			}
			remember("text")
			return filter.finish(turn)
		}
		turn, err := readAIStream(resp.Body, t.wire(), say)
		switch {
		case err != nil && trying && !said && ctx.Err() == nil:
			asText() // it answered, but not the way the Responses API does
			continue
		case err == nil && chatStyle && t.format == "responses":
			remember("responses")
		}
		return turn, err
	}
}

// sseData calls fn with the payload of each "data:" line until fn returns false.
func sseData(r io.Reader, fn func(data []byte) (more bool, err error)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		more, err := fn(bytes.TrimSpace(line))
		if err != nil || !more {
			return err
		}
	}
	return sc.Err()
}

const (
	noteCut     = "\n\n(The answer was cut off because it got too long.)"
	noteRefused = "\n\n(The provider declined to answer this.)"
)

var errCutStream = errors.New("the connection ended before the answer was complete")

// reader gathers one answer.
type aiReader struct {
	emit     func(string) error
	text     strings.Builder
	finished bool
	dropped  bool // the answer was cut or refused: its tool calls must not run
}

func (x *aiReader) say(s string) error {
	if s == "" {
		return nil
	}
	x.text.WriteString(s)
	return x.emit(s)
}

func callInput(s string) (json.RawMessage, error) {
	if strings.TrimSpace(s) == "" {
		return json.RawMessage("{}"), nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, errors.New("the model sent a tool request that cannot be read; try again")
	}
	return json.RawMessage(s), nil
}

func readAIStream(r io.Reader, wire string, emit func(string) error) (*aiTurn, error) {
	x := &aiReader{emit: emit}
	var raw []any
	var calls []aiCall
	var err error
	switch wire {
	case "anthropic":
		raw, calls, err = x.claude(r)
	case "responses":
		raw, calls, err = x.responses(r)
	default:
		raw, calls, err = x.completions(r)
	}
	if err != nil {
		return nil, err
	}
	if !x.finished {
		return nil, errCutStream
	}
	turn := &aiTurn{Format: wire}
	if x.dropped {
		return turn, nil // no raw either: a half answer is not sent back
	}
	if x.text.Len() == 0 && len(calls) == 0 {
		return nil, errors.New("the provider sent an empty answer")
	}
	turn.Calls = calls
	turn.Raw, err = json.Marshal(raw)
	return turn, err
}

func (x *aiReader) claude(r io.Reader) (raw []any, calls []aiCall, err error) {
	blocks := map[int]jsonMap{}
	input := map[int]*strings.Builder{}
	var order []int
	stop := ""
	err = sseData(r, func(data []byte) (bool, error) {
		var ev struct {
			Type  string  `json:"type"`
			Index int     `json:"index"`
			Block jsonMap `json:"content_block"`
			Delta struct {
				Type       string `json:"type"`
				Text       string `json:"text"`
				Thinking   string `json:"thinking"`
				Signature  string `json:"signature"`
				JSON       string `json:"partial_json"`
				Citation   any    `json:"citation"`
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &ev) != nil {
			return true, nil
		}
		if ev.Error != nil {
			return false, errors.New(ev.Error.Message)
		}
		add := func(key, s string) {
			if b := blocks[ev.Index]; b != nil {
				old, _ := b[key].(string)
				b[key] = old + s
			}
		}
		switch ev.Type {
		case "content_block_start":
			blocks[ev.Index], input[ev.Index] = ev.Block, &strings.Builder{}
			order = append(order, ev.Index)
		case "content_block_delta":
			if blocks[ev.Index] == nil { // a server that skips the start of a block
				blocks[ev.Index], input[ev.Index] = jsonMap{"type": "text", "text": ""}, &strings.Builder{}
				if ev.Delta.Type == "thinking_delta" {
					blocks[ev.Index] = jsonMap{"type": "thinking", "thinking": ""}
				}
				order = append(order, ev.Index)
			}
			switch ev.Delta.Type {
			case "text_delta":
				add("text", ev.Delta.Text)
				return true, x.say(ev.Delta.Text)
			case "thinking_delta":
				add("thinking", ev.Delta.Thinking)
			case "signature_delta":
				add("signature", ev.Delta.Signature)
			case "input_json_delta":
				input[ev.Index].WriteString(ev.Delta.JSON)
			case "citations_delta":
				list, _ := blocks[ev.Index]["citations"].([]any)
				blocks[ev.Index]["citations"] = append(list, ev.Delta.Citation)
			}
		case "message_delta":
			stop = ev.Delta.StopReason
			x.finished = x.finished || stop != ""
		case "message_stop":
			x.finished = true
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		return nil, nil, err
	}
	switch stop {
	case "max_tokens":
		x.dropped = true
		return nil, nil, x.say(noteCut)
	case "refusal":
		x.dropped = true
		return nil, nil, x.say(noteRefused)
	}
	for _, i := range order {
		b := blocks[i]
		switch b["type"] {
		case "text":
			if s, _ := b["text"].(string); s == "" {
				continue // the API refuses empty text
			}
		case "tool_use":
			in, err := callInput(input[i].String())
			if err != nil {
				return nil, nil, err
			}
			if input[i].Len() == 0 {
				if given, ok := b["input"].(map[string]any); ok && len(given) > 0 {
					in, _ = json.Marshal(given)
				}
			}
			b["input"] = in
			id, _ := b["id"].(string)
			name, _ := b["name"].(string)
			calls = append(calls, aiCall{id, name, in})
		}
		raw = append(raw, b)
	}
	return raw, calls, nil
}

func (x *aiReader) responses(r io.Reader) (raw []any, calls []aiCall, err error) {
	err = sseData(r, func(data []byte) (bool, error) {
		var ev struct {
			Type     string  `json:"type"`
			Delta    any     `json:"delta"`
			Item     jsonMap `json:"item"`
			Message  string  `json:"message"`
			Response struct {
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
				Incomplete *struct {
					Reason string `json:"reason"`
				} `json:"incomplete_details"`
			} `json:"response"`
		}
		if json.Unmarshal(data, &ev) != nil {
			return true, nil
		}
		switch ev.Type {
		case "response.output_text.delta", "response.refusal.delta":
			s, _ := ev.Delta.(string)
			return true, x.say(s)
		case "response.output_item.done":
			raw = append(raw, ev.Item)
			if ev.Item["type"] == "function_call" {
				args, _ := ev.Item["arguments"].(string)
				in, err := callInput(args)
				if err != nil {
					return false, err
				}
				id, _ := ev.Item["call_id"].(string)
				name, _ := ev.Item["name"].(string)
				calls = append(calls, aiCall{id, name, in})
			}
		case "response.completed":
			x.finished = true
			return false, nil
		case "response.incomplete":
			x.finished, x.dropped = true, true
			note := noteCut
			if ev.Response.Incomplete != nil && ev.Response.Incomplete.Reason == "content_filter" {
				note = noteRefused
			}
			return false, x.say(note)
		case "response.failed":
			if ev.Response.Error != nil {
				return false, errors.New(ev.Response.Error.Message)
			}
			return false, errors.New("the provider could not finish the answer")
		case "error":
			return false, errors.New(ev.Message)
		}
		return true, nil
	})
	return raw, calls, err
}

func (x *aiReader) completions(r io.Reader) (raw []any, calls []aiCall, err error) {
	type part struct{ id, name, args string }
	var parts []*part
	at := map[int]*part{} // the call each number belongs to now
	var said, reasoning strings.Builder
	stop := ""
	err = sseData(r, func(data []byte) (bool, error) {
		if string(data) == "[DONE]" {
			x.finished = true
			return false, nil
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					Refusal   string `json:"refusal"`
					Reasoning string `json:"reasoning_content"`
					Calls     []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				Finish string `json:"finish_reason"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &ev) != nil {
			return true, nil
		}
		if ev.Error != nil {
			return false, errors.New(ev.Error.Message)
		}
		if len(ev.Choices) == 0 {
			return true, nil
		}
		c := ev.Choices[0]
		reasoning.WriteString(c.Delta.Reasoning)
		for _, tc := range c.Delta.Calls {
			p := at[tc.Index]
			// some servers give every call the same number but its own id
			if p == nil || (tc.ID != "" && p.id != "" && tc.ID != p.id) {
				p = &part{}
				at[tc.Index] = p
				parts = append(parts, p)
			}
			if tc.ID != "" {
				p.id = tc.ID
			}
			if tc.Function.Name != "" {
				p.name = tc.Function.Name
			}
			p.args += tc.Function.Arguments
		}
		text := c.Delta.Content + c.Delta.Refusal
		said.WriteString(text)
		if c.Finish != "" {
			stop, x.finished = c.Finish, true
		}
		return true, x.say(text)
	})
	if err != nil || !x.finished {
		return nil, nil, err
	}
	switch stop {
	case "length":
		x.dropped = true
		return nil, nil, x.say(noteCut)
	case "content_filter":
		x.dropped = true
		return nil, nil, x.say(noteRefused)
	}
	msg := jsonMap{"role": "assistant", "content": said.String()}
	var list []any
	for n, p := range parts {
		in, err := callInput(p.args)
		if err != nil {
			return nil, nil, err
		}
		if p.id == "" {
			p.id = "call_" + newID() + string(rune('a'+n%26))
		}
		calls = append(calls, aiCall{p.id, p.name, in})
		list = append(list, jsonMap{"id": p.id, "type": "function", "function": jsonMap{"name": p.name, "arguments": string(in)}})
	}
	if len(list) > 0 {
		msg["tool_calls"] = list
		if reasoning.Len() > 0 { // DeepSeek wants its thinking back between tool steps
			msg["reasoning_content"] = reasoning.String()
		}
	}
	return []any{msg}, calls, nil
}
