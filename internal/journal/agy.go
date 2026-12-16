package journal

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	agyUserRequest = regexp.MustCompile(`(?s)<USER_REQUEST>(.*?)</USER_REQUEST>`)
	agyNoiseBlocks = regexp.MustCompile(`(?s)<(ADDITIONAL_METADATA|USER_SETTINGS_CHANGE|PLAN|USER_REQUEST)>.*?</(?:ADDITIONAL_METADATA|USER_SETTINGS_CHANGE|PLAN|USER_REQUEST)>`)
)

// findAgyTranscript resolves brain/<id>/.system_generated/logs/ under the
// Antigravity CLI root. transcript_full.jsonl is preferred; transcript.jsonl
// (which truncates long fields) is the fallback.
func findAgyTranscript(root, id string) (string, error) {
	brain := filepath.Join(root, "brain")
	logs := filepath.Join(brain, id, ".system_generated", "logs")
	for _, name := range []string{"transcript_full.jsonl", "transcript.jsonl"} {
		path := filepath.Join(logs, name)
		if _, err := os.Lstat(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return "", err
		}
		return verifiedRegular(brain, path)
	}
	return "", ErrUnavailable
}

type agyLine struct {
	Type      string `json:"type"`
	Status    string `json:"status"`
	Content   string `json:"content"`
	Thinking  string `json:"thinking"`
	Error     string `json:"error"`
	ToolCalls []struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"tool_calls"`
}

func agyUserText(content string) string {
	if m := agyUserRequest.FindStringSubmatch(content); m != nil {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(agyNoiseBlocks.ReplaceAllString(content, ""))
}

func agyErrorText(item agyLine) string {
	text := strings.TrimSpace(item.Error)
	if item.Type == "ERROR_MESSAGE" && strings.TrimSpace(item.Content) != "" {
		if text != "" {
			text += "\n"
		}
		text += strings.TrimSpace(item.Content)
	}
	return text
}

func parseAgyTrace(line []byte) []parsedEvent {
	var item agyLine
	if json.Unmarshal(line, &item) != nil {
		return nil
	}
	var out []parsedEvent
	switch item.Type {
	case "USER_INPUT":
		if text := agyUserText(item.Content); text != "" {
			out = append(out, parsedEvent{Event: Event{Type: "user", Text: text}})
		}
	case "PLANNER_RESPONSE":
		if strings.TrimSpace(item.Thinking) != "" {
			out = append(out, parsedEvent{Event: Event{Type: "thinking", Text: item.Thinking}})
		}
		if strings.TrimSpace(item.Content) != "" {
			out = append(out, parsedEvent{Event: Event{Type: "assistant", Text: item.Content}})
		}
		for _, call := range item.ToolCalls {
			if call.Name == "" {
				continue
			}
			out = append(out, parsedEvent{Event: Event{Type: "tool", Name: call.Name, Input: compactJSON(call.Args)}})
		}
		if text := agyErrorText(item); item.Status == "ERROR" && text != "" {
			out = append(out, parsedEvent{Event: Event{Type: "assistant", Text: text}})
		}
	case "ERROR_MESSAGE":
		if text := agyErrorText(item); text != "" {
			out = append(out, parsedEvent{Event: Event{Type: "assistant", Text: text}})
		}
	case "GENERIC":
		if strings.TrimSpace(item.Content) != "" {
			out = append(out, parsedEvent{Event: Event{Output: item.Content}, outputOnly: true})
		}
	}
	return out
}

// parseAgy reads one history message from a line: user requests and the
// assistant's reply text.
func parseAgy(line []byte) (Message, bool) {
	var texts []string
	role := ""
	for _, event := range parseAgyTrace(line) {
		if event.Type != "user" && event.Type != "assistant" {
			continue
		}
		role = event.Type
		texts = append(texts, event.Text)
	}
	if role == "" {
		return Message{}, false
	}
	return Message{Role: role, Text: strings.Join(texts, "\n\n")}, true
}
