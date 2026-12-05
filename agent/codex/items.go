// This file turns one item_completed item into contrail message parts. It
// knows each item shape and nothing about turns or sessions.

package codex

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"contrails/agent"
)

// partDraft is a MessagePart plus the child thread it links to, if any.
// The assembler resolves the link into SubParts once the child is parsed.
type partDraft struct {
	part    agent.MessagePart
	childID string
}

// itemMapper turns one item payload into drafts.
type itemMapper func(json.RawMessage) ([]partDraft, error)

// itemMappers maps an item type to its mapper. A new item type is one
// function and one entry here.
var itemMappers = map[string]itemMapper{
	"AgentMessage":        mapAgentMessage,
	"Reasoning":           mapReasoning,
	"CommandExecution":    mapCommandExecution,
	"FileChange":          mapFileChange,
	"Extension":           mapExtension,
	"CollabAgentToolCall": mapCollabAgentToolCall,
	"SubAgentActivity":    mapSubAgentActivity,
	"ContextCompaction":   mapContextCompaction,
}

// itemParts maps one item type and its raw payload to drafts. A type with no
// mapper becomes a generic tool call; malformed JSON returns an error the
// caller can count and skip.
func itemParts(itemType string, raw json.RawMessage) ([]partDraft, error) {
	if !json.Valid(raw) {
		return nil, fmt.Errorf("codex: decode %s item: malformed JSON", itemType)
	}
	mapper, ok := itemMappers[itemType]
	if !ok {
		return []partDraft{{part: agent.MessagePart{
			Type: agent.PartToolCall,
			Tool: itemType,
		}}}, nil
	}
	drafts, err := mapper(raw)
	if err != nil {
		return nil, fmt.Errorf("codex: decode %s item: %w", itemType, err)
	}
	return drafts, nil
}

// agentMessageItem is an assistant message item.
type agentMessageItem struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

func mapAgentMessage(raw json.RawMessage) ([]partDraft, error) {
	var item agentMessageItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	var texts []string
	for _, content := range item.Content {
		if content.Type == "Text" && strings.TrimSpace(content.Text) != "" {
			texts = append(texts, content.Text)
		}
	}
	if len(texts) == 0 {
		return nil, nil
	}
	return []partDraft{{part: agent.MessagePart{
		Type:    agent.PartText,
		Content: strings.Join(texts, "\n"),
	}}}, nil
}

// reasoningItem is a reasoning item.
type reasoningItem struct {
	SummaryText []string `json:"summary_text"`
	RawContent  []string `json:"raw_content"`
}

func mapReasoning(raw json.RawMessage) ([]partDraft, error) {
	var item reasoningItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	content := joinText(item.SummaryText, "\n\n")
	if strings.TrimSpace(content) == "" {
		content = joinText(item.RawContent, "\n\n")
	}
	if strings.TrimSpace(content) == "" {
		return nil, nil
	}
	return []partDraft{{part: agent.MessagePart{
		Type:    agent.PartThinking,
		Content: content,
	}}}, nil
}

// commandExecutionItem is a shell command item.
type commandExecutionItem struct {
	Command   []string `json:"command"`
	ParsedCmd []struct {
		Cmd string `json:"cmd"`
	} `json:"parsed_cmd"`
	Status           string `json:"status"`
	AggregatedOutput string `json:"aggregated_output"`
	ExitCode         int    `json:"exit_code"`
}

func mapCommandExecution(raw json.RawMessage) ([]partDraft, error) {
	var item commandExecutionItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}

	command := readableCommand(item)
	drafts := []partDraft{{part: agent.MessagePart{
		Type:     agent.PartToolCall,
		Tool:     "shell",
		ToolArgs: shorten(command),
		ToolDetail: &agent.ToolDetail{
			Kind:    "terminal",
			Command: command,
		},
	}}}

	if result := commandResult(item); result != "" {
		drafts = append(drafts, partDraft{part: agent.MessagePart{
			Type:    agent.PartToolResult,
			Content: result,
		}})
	}
	return drafts, nil
}

// readableCommand prefers the commands Codex parsed, then the last argv
// element of a -c or -lc shell wrapper, then the argv itself.
func readableCommand(item commandExecutionItem) string {
	var parsed []string
	for _, cmd := range item.ParsedCmd {
		if strings.TrimSpace(cmd.Cmd) != "" {
			parsed = append(parsed, cmd.Cmd)
		}
	}
	if len(parsed) > 0 {
		return strings.Join(parsed, " && ")
	}

	if len(item.Command) > 1 {
		for _, arg := range item.Command[:len(item.Command)-1] {
			if arg == "-c" || arg == "-lc" {
				return item.Command[len(item.Command)-1]
			}
		}
	}
	return strings.Join(item.Command, " ")
}

// commandResult builds the command's output, exit code and declined marker.
func commandResult(item commandExecutionItem) string {
	var lines []string
	if output := capOutput(item.AggregatedOutput); output != "" {
		lines = append(lines, output)
	}
	if item.Status == "declined" {
		lines = append(lines, "declined")
	} else if item.ExitCode != 0 {
		lines = append(lines, fmt.Sprintf("exit code %d", item.ExitCode))
	}
	return strings.Join(lines, "\n")
}

// fileChangeItem is a patch item.
type fileChangeItem struct {
	Changes map[string]struct {
		MovePath string `json:"move_path"`
	} `json:"changes"`
	Status string `json:"status"`
	Stderr string `json:"stderr"`
}

func mapFileChange(raw json.RawMessage) ([]partDraft, error) {
	var item fileChangeItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}

	paths := make([]string, 0, len(item.Changes))
	for path := range item.Changes {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	args := ""
	if len(paths) > 0 {
		args = paths[0]
		if len(paths) > 1 {
			args += fmt.Sprintf(" (+%d more)", len(paths)-1)
		}
	}
	drafts := []partDraft{{part: agent.MessagePart{
		Type:     agent.PartToolCall,
		Tool:     "apply_patch",
		ToolArgs: args,
	}}}

	switch item.Status {
	case "completed":
		for _, path := range paths {
			filePath := path
			if change := item.Changes[path]; change.MovePath != "" {
				filePath = change.MovePath
			}
			drafts = append(drafts, partDraft{part: agent.MessagePart{
				Type:     agent.PartFileEdit,
				FilePath: filePath,
				IsEdit:   true,
			}})
		}
	case "failed", "declined":
		result := item.Status
		if stderr := capOutput(item.Stderr); stderr != "" {
			result += "\n" + stderr
		}
		drafts = append(drafts, partDraft{part: agent.MessagePart{
			Type:    agent.PartToolResult,
			Content: result,
		}})
	}
	return drafts, nil
}

// extensionItem is a web search, image generation or clock item.
type extensionItem struct {
	Kind   string `json:"kind"`
	Query  string `json:"query"`
	Action struct {
		URL string `json:"url"`
	} `json:"action"`
	Results []struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	} `json:"results"`
	RevisedPrompt string `json:"revisedPrompt"`
	SavedPath     string `json:"savedPath"`
	Failure       string `json:"failure"`
	DurationMs    int64  `json:"durationMs"`
}

func mapExtension(raw json.RawMessage) ([]partDraft, error) {
	var item extensionItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}

	args := ""
	switch item.Kind {
	case "web.search":
		args = item.Query
		if strings.TrimSpace(args) == "" {
			args = item.Action.URL
		}
	case "image_gen.generation":
		args = item.RevisedPrompt
	case "clock.sleep":
		if item.DurationMs > 0 {
			args = time.Duration(item.DurationMs * int64(time.Millisecond)).String()
		}
	}

	drafts := []partDraft{{part: agent.MessagePart{
		Type:     agent.PartToolCall,
		Tool:     item.Kind,
		ToolArgs: shorten(args),
	}}}

	switch item.Kind {
	case "web.search":
		if results := searchResults(item.Results); results != "" {
			drafts = append(drafts, partDraft{part: agent.MessagePart{
				Type:    agent.PartToolResult,
				Content: results,
			}})
		}
	case "image_gen.generation":
		result := item.SavedPath
		if result == "" {
			result = item.Failure
		}
		if result != "" {
			drafts = append(drafts, partDraft{part: agent.MessagePart{
				Type:    agent.PartToolResult,
				Content: result,
			}})
		}
	}
	return drafts, nil
}

// searchResults lists up to five results, one title and URL per line.
func searchResults(results []struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}) string {
	var lines []string
	for _, result := range results {
		if len(lines) == 5 {
			break
		}
		title := strings.TrimSpace(result.Title)
		url := strings.TrimSpace(result.URL)
		switch {
		case title != "" && url != "":
			lines = append(lines, title+" - "+url)
		case title != "":
			lines = append(lines, title)
		case url != "":
			lines = append(lines, url)
		}
	}
	return strings.Join(lines, "\n")
}

// collabAgentToolCallItem is an agent-to-agent tool call.
type collabAgentToolCallItem struct {
	Tool              string   `json:"tool"`
	ReceiverThreadIDs []string `json:"receiver_thread_ids"`
}

func mapCollabAgentToolCall(raw json.RawMessage) ([]partDraft, error) {
	var item collabAgentToolCallItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	return []partDraft{{part: agent.MessagePart{
		Type:     agent.PartToolCall,
		Tool:     item.Tool,
		ToolArgs: strings.Join(item.ReceiverThreadIDs, ", "),
	}}}, nil
}

// subAgentActivityItem is a subagent start, interaction or completion marker.
type subAgentActivityItem struct {
	Kind          string `json:"kind"`
	AgentThreadID string `json:"agent_thread_id"`
	AgentPath     string `json:"agent_path"`
}

func mapSubAgentActivity(raw json.RawMessage) ([]partDraft, error) {
	var item subAgentActivityItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	if item.Kind != "started" {
		return nil, nil
	}
	return []partDraft{{
		part: agent.MessagePart{
			Type:     agent.PartToolCall,
			Tool:     "subagent",
			ToolArgs: item.AgentPath,
		},
		childID: item.AgentThreadID,
	}}, nil
}

// contextCompactionItem is a compaction marker; its summary comes later from
// the top-level compacted line.
type contextCompactionItem struct{}

func mapContextCompaction(raw json.RawMessage) ([]partDraft, error) {
	var item contextCompactionItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	return []partDraft{{part: agent.MessagePart{Type: agent.PartCompaction}}}, nil
}

// userMessageItem is a user message item.
type userMessageItem struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
		Path string `json:"path"`
		Name string `json:"name"`
	} `json:"content"`
}

// userMessage returns the text and attachments for a UserMessage item. It is
// not a message part: the assembler puts these on its own user message.
func userMessage(raw json.RawMessage) (text string, attachments []string, err error) {
	var item userMessageItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return "", nil, fmt.Errorf("codex: decode UserMessage item: %w", err)
	}

	var texts []string
	for _, content := range item.Content {
		switch content.Type {
		case "text":
			if strings.TrimSpace(content.Text) != "" {
				texts = append(texts, content.Text)
			}
		case "local_image":
			if content.Path != "" {
				attachments = append(attachments, content.Path)
			}
		case "skill":
			attachments = append(attachments, "$"+content.Name)
		}
	}
	return strings.Join(texts, "\n"), attachments, nil
}

// joinText joins non-empty values with sep.
func joinText(values []string, sep string) string {
	var kept []string
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			kept = append(kept, value)
		}
	}
	return strings.Join(kept, sep)
}

// Output caps, matching the OpenCode and Claude Code parsers: 20 lines and
// 4000 characters, ending in "..." when anything was cut.
const (
	maxOutputLines  = 20
	maxOutputChars  = 4000
	maxSummaryRunes = 120
)

// capOutput shortens output to maxOutputLines lines and maxOutputChars
// characters, ending it with "..." when anything was cut.
func capOutput(output string) string {
	cut := false
	lines := strings.Split(output, "\n")
	if len(lines) > maxOutputLines {
		lines = lines[:maxOutputLines]
		cut = true
	}
	output = strings.Join(lines, "\n")

	if len(output) > maxOutputChars {
		// Dropping invalid bytes removes a character cut in half.
		output = strings.ToValidUTF8(output[:maxOutputChars], "")
		cut = true
	}

	if cut {
		output = strings.TrimRight(output, "\n\r\t ") + "\n..."
	}
	return output
}

// shorten collapses to one line and caps the summary at maxSummaryRunes.
func shorten(value string) string {
	value = oneLine(value)
	if runes := []rune(value); len(runes) > maxSummaryRunes {
		value = string(runes[:maxSummaryRunes]) + "…"
	}
	return value
}

// oneLine joins whitespace-separated fields with single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
