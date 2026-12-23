package main

// Tools without the provider's help. Some gateways refuse function tools for a model, both on
// Chat Completions and on the Responses API. There the model is told to write its requests as
// fenced blocks, and HeroSSH reads them from the answer. They pass the same permission check as
// any other request.
//
// The block's name carries a random tag, so a block that sits in a file or in output from a
// server, and that the model repeats, is not taken for a request.

import (
	"encoding/json"
	"fmt"
	"strings"
)

func textToolPrompt(tag string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `

How to use your tools here: this provider cannot call them directly, so you call one by ending your reply with a block like this, with nothing after it:

`+"```"+`tool-%[1]s
{"name":"sendcmd","input":{"command":"df -h","reason":"See the free space"}}
`+"```"+`

The block holds one JSON object. HeroSSH runs it, asking the user first where needed, and sends you the result in the next message inside result-%[1]s. Write one block, then wait for its result. Never write a result yourself, and never write such a block as an example.

Your tools:
`, tag)
	for _, d := range agentTools {
		schema, _ := json.Marshal(d.schema())
		fmt.Fprintf(&b, "- %s: %s Input: %s\n", d.name, d.desc, schema)
	}
	return b.String()
}

// textEntries turns a conversation with tool steps into one that only has words.
func textEntries(in []aiEntry, tag string) []aiEntry {
	names := map[string]string{}
	var out []aiEntry
	for _, e := range in {
		switch {
		case e.Role == "assistant" && e.Turn != nil:
			said := e.Content
			var raw string
			if e.Turn.Format == "text" && json.Unmarshal(e.Turn.Raw, &raw) == nil && raw != "" {
				said = raw
			} else {
				for _, c := range e.Turn.Calls { // asked for the other way, earlier in this chat
					said += fmt.Sprintf("\n```tool-%s\n{\"name\":%q,\"input\":%s}\n```", tag, c.Name, c.Input)
				}
			}
			for _, c := range e.Turn.Calls {
				names[c.ID] = c.Name
			}
			out = append(out, aiEntry{Role: "assistant", Content: said})
		case e.Role == "tool":
			var b strings.Builder
			for _, r := range e.Results {
				failed := ""
				if r.Error {
					failed = ` failed="true"`
				}
				fmt.Fprintf(&b, "<result-%s tool=%q%s>\n%s\n</result-%s>\n", tag, names[r.ID], failed, r.Output, tag)
			}
			out = append(out, aiEntry{Role: "user", Content: b.String()})
		default:
			out = append(out, e)
		}
	}
	return out
}

// textFilter keeps tool blocks out of what the user sees while the answer arrives.
type textFilter struct {
	marker string
	emit   func(string) error
	full   strings.Builder
	shown  int
}

func (f *textFilter) add(s string) error {
	f.full.WriteString(s)
	all := f.full.String()
	end := strings.Index(all, f.marker)
	if end < 0 {
		// hold back what may be the start of a marker
		end = len(all)
		for n := min(len(f.marker)-1, len(all)); n > 0; n-- {
			if strings.HasSuffix(all, f.marker[:n]) {
				end = len(all) - n
				break
			}
		}
	}
	return f.show(end)
}

func (f *textFilter) show(end int) error {
	if end <= f.shown {
		return nil
	}
	s := f.full.String()[f.shown:end]
	f.shown = end
	return f.emit(s)
}

// parseTextCalls reads the blocks an answer ends with. Anything else after a block, or a block
// that is not finished, means nothing is run.
func parseTextCalls(all, marker string) ([]aiCall, bool) {
	at := strings.Index(all, marker)
	if at < 0 {
		return nil, true
	}
	rest := all[at:]
	var calls []aiCall
	for rest != "" {
		body, ok := strings.CutPrefix(rest, marker)
		if !ok {
			return nil, false
		}
		var v struct {
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		// the decoder, not the closing fence, finds the end: the text may hold backticks
		dec := json.NewDecoder(strings.NewReader(body))
		if dec.Decode(&v) != nil || v.Name == "" {
			return nil, false
		}
		in, err := callInput(string(v.Input))
		if err != nil {
			return nil, false
		}
		rest, ok = strings.CutPrefix(strings.TrimSpace(body[dec.InputOffset():]), "```")
		if !ok {
			return nil, false
		}
		rest = strings.TrimSpace(rest)
		calls = append(calls, aiCall{"text_" + newID(), v.Name, in})
	}
	return calls, true
}

// finish turns the answer that was read into a turn of the text way.
func (f *textFilter) finish(turn *aiTurn) (*aiTurn, error) {
	all := f.full.String()
	if turn.Raw == nil { // cut off or refused: run nothing, show it all
		return &aiTurn{Format: "text"}, f.show(len(all))
	}
	calls, ok := parseTextCalls(all, f.marker)
	if !ok || len(calls) == 0 {
		if err := f.show(len(all)); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(all)
	return &aiTurn{Format: "text", Raw: raw, Calls: calls}, err
}
