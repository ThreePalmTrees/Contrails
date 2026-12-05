package agent

import (
	"strings"
	"testing"
)

// A tool result that itself contains a fenced code block must not end the
// fence that wraps it. When it did, the rest of the result leaked into the
// document and any HTML in it (e.g. a <details> tag echoed from an earlier
// contrail) unbalanced the collapsible section around the tool group.
func TestRenderMarkdown_ToolResultWithFence_KeepsDetailsBalanced(t *testing.T) {
	session := &ParsedSession{
		Agent: "Claude Code",
		Messages: []ParsedMessage{
			{
				Role: "assistant",
				Parts: []MessagePart{
					{Type: PartToolCall, Tool: "Bash", ToolArgs: "cat contrail.md"},
					{Type: PartToolResult, Content: "<details>\n<summary>Tool Calls (3)</summary>\n\n```\nsome output\n```\n"},
				},
			},
		},
	}

	markdown := RenderMarkdown(session)
	outside := outsideCodeFences(markdown)

	if opens, closes := strings.Count(outside, "<details>"), strings.Count(outside, "</details>"); opens != closes {
		t.Errorf("Unbalanced details tags: %d opening, %d closing", opens, closes)
	}
	if !strings.Contains(markdown, "````") {
		t.Error("Expected the wrapping fence to be longer than the fence inside the result")
	}
	if strings.Count(markdown, "````") != 2 {
		t.Errorf("Expected exactly one wrapping fence pair, got %d fence lines", strings.Count(markdown, "````"))
	}
}

func TestCodeFenceFor(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"plain text", "hello\nworld", "```"},
		{"inline backticks only", "run `ls` first", "```"},
		{"contains a fence", "```\ncode\n```", "````"},
		{"contains an indented fence", "  ```go\ncode\n  ```", "````"},
		{"contains a longer fence", "````\n```\ncode\n```\n````", "`````"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := CodeFenceFor(testCase.content); got != testCase.want {
				t.Errorf("CodeFenceFor(%q) = %q, want %q", testCase.content, got, testCase.want)
			}
		})
	}
}

// A thinking part carrying a Title renders it as a tag attribute, while an
// untitled thinking part keeps the plain tag. Copilot supplies generatedTitle
// on response-array thinking items; other agents leave it empty.
func TestRenderMarkdown_ThinkingTitle(t *testing.T) {
	session := &ParsedSession{
		Agent: "GitHub Copilot",
		Messages: []ParsedMessage{
			{
				Role: "assistant",
				Parts: []MessagePart{
					{Type: PartThinking, Title: "Analyzing the bug", Content: "first thought"},
					{Type: PartThinking, Content: "second thought"},
				},
			},
		},
	}

	markdown := RenderMarkdown(session)

	if !strings.Contains(markdown, "<thinking title=\"Analyzing the bug\">\nfirst thought\n</thinking>") {
		t.Errorf("Expected titled thinking block, got:\n%s", markdown)
	}
	if !strings.Contains(markdown, "<thinking>\nsecond thought\n</thinking>") {
		t.Errorf("Expected plain thinking block, got:\n%s", markdown)
	}
}

// A model-generated title may contain quotes, angle brackets or newlines.
// They must not end the title attribute early or split the tag, or the
// <thinking> block is no longer recognised as one.
func TestRenderMarkdown_ThinkingTitleEscaped(t *testing.T) {
	session := &ParsedSession{
		Agent: "GitHub Copilot",
		Messages: []ParsedMessage{
			{
				Role: "assistant",
				Parts: []MessagePart{
					{Type: PartThinking, Title: "Fixing \"parse\" <err> & retry\nsecond line", Content: "thought"},
				},
			},
		},
	}

	markdown := RenderMarkdown(session)

	want := "<thinking title=\"Fixing &#34;parse&#34; &lt;err&gt; &amp; retry second line\">\nthought\n</thinking>"
	if !strings.Contains(markdown, want) {
		t.Errorf("Expected escaped title %q, got:\n%s", want, markdown)
	}
}

// A compaction marker ends an open tool group, so it is not hidden inside the
// collapsed tool calls, and an empty summary renders no summary section.
func TestRenderMarkdown_Compaction(t *testing.T) {
	session := &ParsedSession{
		Agent: "OpenCode",
		Messages: []ParsedMessage{
			{
				Role: "assistant",
				Parts: []MessagePart{
					{Type: PartToolCall, Tool: "shell", ToolArgs: "ls"},
					{Type: PartCompaction, Title: "auto", Content: "\n## Goal\n- keep going\n"},
					{Type: PartText, Content: "after"},
					{Type: PartCompaction},
				},
			},
		},
	}

	markdown := RenderMarkdown(session)

	want := "- **shell**: `ls`\n\n</details>\n\n" +
		"**📦 Context compacted** *(auto)*\n\n" +
		"<details>\n<summary>Compaction summary</summary>\n\n## Goal\n- keep going\n\n</details>\n\n" +
		"after\n\n" +
		"**📦 Context compacted**\n\n"
	if !strings.Contains(markdown, want) {
		t.Errorf("Expected compaction markers, got:\n%s", markdown)
	}
	if strings.Count(markdown, "<summary>Compaction summary</summary>") != 1 {
		t.Errorf("Expected exactly one summary section, got:\n%s", markdown)
	}
}

func TestRenderMarkdown_ForkedFromLine(t *testing.T) {
	session := &ParsedSession{
		SessionID:     "child",
		CreatedAt:     "created",
		LastMessageAt: "last",
		User:          "User",
		Agent:         "Codex",
		Model:         "gpt-5",
		ForkedFrom:    "Parent title",
	}

	markdown := RenderMarkdown(session)

	want := "- **Forked from:** Parent title\n"
	if !strings.Contains(markdown, want) {
		t.Fatalf("missing fork line %q in:\n%s", want, markdown)
	}
	agentIndex := strings.Index(markdown, "- **Agent:** Codex\n")
	modelIndex := strings.Index(markdown, "- **Model:** gpt-5\n")
	forkIndex := strings.Index(markdown, want)
	if !(agentIndex < modelIndex && modelIndex < forkIndex) {
		t.Errorf("fork line is not after Agent and Model lines:\n%s", markdown)
	}
}

func TestRenderMarkdown_NoForkedFromUnchanged(t *testing.T) {
	session := &ParsedSession{
		SessionID:     "child",
		CreatedAt:     "created",
		LastMessageAt: "last",
		User:          "User",
		Agent:         "Codex",
		Model:         "gpt-5",
		Messages: []ParsedMessage{{
			Timestamp: "time",
			Role:      "assistant",
			Parts:     []MessagePart{{Type: PartText, Content: "hello"}},
		}},
	}

	want := "- **Session ID:** `child`\n" +
		"- **Created:** created\n" +
		"- **Last Message:** last\n" +
		"- **User:** User\n" +
		"- **Agent:** Codex\n" +
		"- **Model:** gpt-5\n" +
		"\n" +
		"## 🤖 Assistant - time\n\nhello\n\n"
	if got := RenderMarkdown(session); got != want {
		t.Errorf("RenderMarkdown changed without ForkedFrom:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// outsideCodeFences drops every fenced code block from markdown so that tags
// quoted inside a tool result are not mistaken for markup of the document.
// A fence closes only on a run of backticks at least as long as the one that
// opened it, which is the rule the renderer follows.
func outsideCodeFences(markdown string) string {
	var kept []string
	openFence := ""
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		run := 0
		for run < len(trimmed) && trimmed[run] == '`' {
			run++
		}
		if openFence != "" {
			if run >= len(openFence) {
				openFence = ""
			}
			continue
		}
		if run >= 3 {
			openFence = strings.Repeat("`", run)
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}
