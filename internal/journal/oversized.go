package journal

import "strings"

// oversizedText stands in the conversation for a shown line that is too large
// to read.
const oversizedText = "这条内容太大，未显示"

const (
	maxHeaderDepth = 4
	maxHeaderToken = 128
	maxHeaderCalls = 64
)

// headerPaths are the fields that decide whether a line is shown.
var headerPaths = map[string]bool{
	"type": true, "id": true, "parentId": true, "display": true,
	"isMeta": true, "isCompactSummary": true, "isVisibleInTranscriptOnly": true,
	"origin.kind": true, "attachment.type": true, "message.role": true, "message.isError": true,
	"payload.type": true, "payload.role": true,
	"method": true, "params.update.sessionUpdate": true,
}

type headerFrame struct {
	object  bool
	wantKey bool
	key     string
}

// callPaths are the fields naming the tool call a line holds the result of.
// An array element has an empty segment.
var callPaths = map[string]bool{
	"message.content..tool_use_id": true, "message.toolCallId": true,
	"payload.call_id": true, "params.update.toolCallId": true,
}

// callField is the header field that is present for a tool call a line names.
func callField(call string) string { return "call " + call }

// lineHeader collects the short scalar fields of one JSON line from pieces of
// any size. It keeps a fixed amount of state however long the line is, and it
// does not depend on the order of the keys.
type lineHeader struct {
	fields   map[string]string
	frames   [maxHeaderDepth]headerFrame
	depth    int
	inString bool
	escaped  bool
	token    []byte
	overflow bool
}

func newLineHeader() *lineHeader {
	return &lineHeader{fields: map[string]string{}, token: make([]byte, 0, maxHeaderToken)}
}

func (h *lineHeader) write(data []byte) {
	for _, c := range data {
		switch {
		case h.inString:
			h.stringByte(c)
		case c == '"':
			h.inString = true
			h.reset()
		case c == '{' || c == '[':
			h.open(c == '{')
		case c == '}' || c == ']':
			h.literal()
			h.depth--
		case c == ':':
			if frame := h.frame(); frame != nil {
				frame.wantKey = false
			}
			h.reset()
		case c == ',':
			h.literal()
			if frame := h.frame(); frame != nil {
				frame.wantKey = frame.object
			}
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			h.literal()
		default:
			h.keep(c)
		}
	}
}

func (h *lineHeader) stringByte(c byte) {
	switch {
	case h.escaped:
		h.escaped = false
	case c == '\\':
		h.escaped = true
	case c == '"':
		h.inString = false
		h.closeString()
		return
	}
	h.keep(c)
}

func (h *lineHeader) keep(c byte) {
	if len(h.token) == maxHeaderToken {
		h.overflow = true
		return
	}
	h.token = append(h.token, c)
}

func (h *lineHeader) reset() {
	h.token, h.overflow = h.token[:0], false
}

// frame is the container being read, or nil outside the depths that matter.
func (h *lineHeader) frame() *headerFrame {
	if h.depth < 1 || h.depth > maxHeaderDepth {
		return nil
	}
	return &h.frames[h.depth-1]
}

func (h *lineHeader) open(object bool) {
	h.depth++
	if frame := h.frame(); frame != nil {
		*frame = headerFrame{object: object, wantKey: object}
	}
	h.reset()
}

func (h *lineHeader) closeString() {
	frame := h.frame()
	if frame != nil && frame.wantKey {
		frame.key = ""
		if !h.overflow {
			frame.key = string(h.token)
		}
	} else {
		h.record()
	}
	h.reset()
}

// literal records a number, true, false or null that just ended.
func (h *lineHeader) literal() {
	if len(h.token) > 0 {
		h.record()
		h.reset()
	}
}

func (h *lineHeader) record() {
	if h.frame() == nil || h.overflow {
		return
	}
	keys := make([]string, h.depth)
	inArray := false
	for i, frame := range h.frames[:h.depth] {
		inArray = inArray || !frame.object
		keys[i] = frame.key
	}
	path := strings.Join(keys, ".")
	switch {
	case callPaths[path]:
		if len(h.fields) < maxHeaderCalls {
			h.fields[callField(string(h.token))] = ""
		}
	case !inArray && headerPaths[path]:
		h.fields[path] = string(h.token)
	}
}

// shownLine says how an oversized line appears. The zero value is a line its
// parser ignores.
type shownLine struct {
	role      string
	traceOnly bool // part of the execution timeline, not of the history
}

var (
	shownUser      = shownLine{role: "user"}
	shownAssistant = shownLine{role: "assistant"}
	shownStep      = shownLine{role: "assistant", traceOnly: true}
)

// oversizedMessage is the history entry that stands for an oversized line. An
// unfinished line may still be being written: it has none yet.
func oversizedMessage(agent string, line transcriptLine) (Message, bool) {
	shown := classifyOversized(agent, line.header)
	if !line.terminated || shown.role == "" || shown.traceOnly {
		return Message{}, false
	}
	return Message{Role: shown.role, Text: oversizedText}, true
}

// classifyOversized applies the agent parser's choice of lines to the header
// of an oversized one. A line whose kind cannot be told is shown.
func classifyOversized(agent string, fields map[string]string) shownLine {
	switch agent {
	case "claude":
		return classifyClaude(fields)
	case "codex":
		return classifyCodex(fields)
	case "pi":
		return classifyPi(fields)
	case "agy":
		switch fields["type"] {
		case "USER_INPUT":
			return shownUser
		case "PLANNER_RESPONSE", "ERROR_MESSAGE", "":
			return shownAssistant
		case "GENERIC":
			return shownStep
		}
	default:
		return classifyGrok(fields)
	}
	return shownLine{}
}

func classifyClaude(fields map[string]string) shownLine {
	switch fields["type"] {
	case "user":
		origin := claudeOrigin{Kind: fields["origin.kind"]}
		if claudeUserEntryShown(fields["isMeta"] == "true", fields["isCompactSummary"] == "true", fields["isVisibleInTranscriptOnly"] == "true", origin) {
			return shownUser
		}
	case "assistant", "":
		return shownAssistant
	case "attachment":
		if kind := fields["attachment.type"]; kind == "queued_command" || kind == "" {
			return shownUser
		}
	}
	return shownLine{}
}

func classifyCodex(fields map[string]string) shownLine {
	if fields["type"] == "" {
		return shownAssistant
	}
	if fields["type"] != "response_item" {
		return shownLine{}
	}
	switch fields["payload.type"] {
	case "message":
		switch fields["payload.role"] {
		case "user":
			return shownUser
		case "assistant", "":
			return shownAssistant
		}
	case "function_call", "custom_tool_call", "":
		return shownAssistant
	case "function_call_output", "custom_tool_call_output", "reasoning":
		return shownStep
	}
	return shownLine{}
}

func classifyGrok(fields map[string]string) shownLine {
	if method := fields["method"]; method != "" && method != "session/update" {
		return shownLine{}
	}
	switch fields["params.update.sessionUpdate"] {
	case "user_message_chunk":
		return shownUser
	case "agent_message_chunk", "":
		return shownAssistant
	case "agent_thought_chunk", "tool_call", "tool_call_update", "tool_result", "tool_call_result":
		return shownStep
	}
	return shownLine{}
}

func classifyPi(fields map[string]string) shownLine {
	switch fields["type"] {
	case "message":
		switch fields["message.role"] {
		case "user":
			return shownUser
		case "assistant", "":
			return shownAssistant
		case "toolResult":
			return shownStep
		}
	case "custom_message":
		if fields["display"] == "true" {
			return shownAssistant
		}
	case "":
		return shownAssistant
	}
	return shownLine{}
}

// endTools marks as done the tools whose output is in the oversized line. The
// output itself is not kept, so without this they would look still running.
func endTools(agent string, items []parsedEvent, header map[string]string) {
	for i := len(items) - 1; i >= 0; i-- {
		item := &items[i]
		if item.Type != "tool" || item.Output != "" || !holdsOutput(agent, header, item.call) {
			continue
		}
		item.State = "done"
		if item.call == "" {
			return // an unnamed output belongs to the latest tool only
		}
	}
}

// holdsOutput reports whether an oversized line holds the output of the tool
// call. Agy names no calls, so there any tool output counts. A line that is not
// shown, such as an api-request-blob, only repeats results.
func holdsOutput(agent string, header map[string]string, call string) bool {
	shown := classifyOversized(agent, header)
	if call == "" || shown.role == "" {
		return shown == shownStep
	}
	_, named := header[callField(call)]
	return named
}
