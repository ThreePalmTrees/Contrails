package codex

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"contrails/agent"
)

func TestItemParts(t *testing.T) {
	thirtyLines := make([]string, 30)
	for i := range thirtyLines {
		thirtyLines[i] = fmt.Sprintf("line %02d", i+1)
	}
	cappedThirty := strings.Join(thirtyLines[:20], "\n") + "\n..."

	tests := []struct {
		name     string
		itemType string
		raw      string
		want     []partDraft
		wantErr  bool
	}{
		{
			name:     "agent message joins text",
			itemType: "AgentMessage",
			raw:      `{"id":"x","content":[{"type":"Text","text":"first"},{"type":"Text","text":"second"}],"phase":"final_answer"}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:    agent.PartText,
				Content: "first\nsecond",
			}}},
		},
		{
			name:     "agent message empty",
			itemType: "AgentMessage",
			raw:      `{"id":"x","content":[]}`,
		},
		{
			name:     "reasoning joins summary with blank lines",
			itemType: "Reasoning",
			raw:      `{"id":"x","summary_text":["step one","step two"],"raw_content":[]}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:    agent.PartThinking,
				Content: "step one\n\nstep two",
			}}},
		},
		{
			name:     "reasoning falls back to raw content",
			itemType: "Reasoning",
			raw:      `{"id":"x","summary_text":[],"raw_content":["raw one","raw two"]}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:    agent.PartThinking,
				Content: "raw one\n\nraw two",
			}}},
		},
		{
			name:     "reasoning empty",
			itemType: "Reasoning",
			raw:      `{"id":"x","summary_text":[],"raw_content":[]}`,
		},
		{
			name:     "command uses parsed commands",
			itemType: "CommandExecution",
			raw:      `{"id":"x","command":["/bin/zsh","-lc","ignored"],"parsed_cmd":[{"type":"exec","cmd":"ls"},{"type":"exec","cmd":"pwd"}],"status":"completed","aggregated_output":"out","exit_code":0}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "shell",
					ToolArgs: "ls && pwd",
					ToolDetail: &agent.ToolDetail{
						Kind:    "terminal",
						Command: "ls && pwd",
					},
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "out",
				}},
			},
		},
		{
			name:     "command unwraps shell flag",
			itemType: "CommandExecution",
			raw:      `{"id":"x","command":["/bin/zsh","-lc","echo hello"],"status":"completed","aggregated_output":"","exit_code":0}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:       agent.PartToolCall,
				Tool:       "shell",
				ToolArgs:   "echo hello",
				ToolDetail: &agent.ToolDetail{Kind: "terminal", Command: "echo hello"},
			}}},
		},
		{
			name:     "command joins argv",
			itemType: "CommandExecution",
			raw:      `{"id":"x","command":["git","status"],"status":"completed"}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:       agent.PartToolCall,
				Tool:       "shell",
				ToolArgs:   "git status",
				ToolDetail: &agent.ToolDetail{Kind: "terminal", Command: "git status"},
			}}},
		},
		{
			name:     "command shows non-zero exit code",
			itemType: "CommandExecution",
			raw:      `{"id":"x","command":["/bin/zsh","-lc","false"],"parsed_cmd":[{"cmd":"false"}],"status":"completed","aggregated_output":"boom","exit_code":2}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:       agent.PartToolCall,
					Tool:       "shell",
					ToolArgs:   "false",
					ToolDetail: &agent.ToolDetail{Kind: "terminal", Command: "false"},
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "boom\nexit code 2",
				}},
			},
		},
		{
			name:     "command shows declined",
			itemType: "CommandExecution",
			raw:      `{"id":"x","command":["/bin/zsh","-lc","rm -rf /"],"parsed_cmd":[{"cmd":"rm -rf /"}],"status":"declined","aggregated_output":"","exit_code":0}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:       agent.PartToolCall,
					Tool:       "shell",
					ToolArgs:   "rm -rf /",
					ToolDetail: &agent.ToolDetail{Kind: "terminal", Command: "rm -rf /"},
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "declined",
				}},
			},
		},
		{
			name:     "command caps thirty line output",
			itemType: "CommandExecution",
			raw:      `{"id":"x","command":["/bin/zsh","-lc","seq 30"],"parsed_cmd":[{"cmd":"seq 30"}],"status":"completed","aggregated_output":"` + strings.Join(thirtyLines, `\n`) + `","exit_code":0}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:       agent.PartToolCall,
					Tool:       "shell",
					ToolArgs:   "seq 30",
					ToolDetail: &agent.ToolDetail{Kind: "terminal", Command: "seq 30"},
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: cappedThirty,
				}},
			},
		},
		{
			name:     "file change completed moves path",
			itemType: "FileChange",
			raw: `{"id":"x","changes":{` +
				`"/repo/a.txt":{"type":"add","content":"a"},` +
				`"/repo/b.txt":{"type":"update","unified_diff":"...","move_path":"/repo/c.txt"}},` +
				`"status":"completed"}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "apply_patch",
					ToolArgs: "/repo/a.txt (+1 more)",
				}},
				{part: agent.MessagePart{Type: agent.PartFileEdit, FilePath: "/repo/a.txt", IsEdit: true}},
				{part: agent.MessagePart{Type: agent.PartFileEdit, FilePath: "/repo/c.txt", IsEdit: true}},
			},
		},
		{
			name:     "file change failed shows stderr",
			itemType: "FileChange",
			raw: `{"id":"x","changes":{"/repo/a.txt":{"type":"update","unified_diff":"..."}},` +
				`"status":"failed","stderr":"patch did not apply"}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "apply_patch",
					ToolArgs: "/repo/a.txt",
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "failed\npatch did not apply",
				}},
			},
		},
		{
			name:     "file change declined shows status",
			itemType: "FileChange",
			raw:      `{"id":"x","changes":{"/repo/a.txt":{"type":"add","content":"a"}},"status":"declined"}`,
			want: []partDraft{
				{part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "apply_patch",
					ToolArgs: "/repo/a.txt",
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "declined",
				}},
			},
		},
		{
			name:     "web search lists results",
			itemType: "Extension",
			raw: `{"id":"x","kind":"web.search","query":"golang generics",` +
				`"action":{"type":"search","url":"https://example.com"},` +
				`"results":[{"title":"Go","url":"https://go.dev"},{"title":"Docs","url":"https://doc.example"}]}`,
			want: []partDraft{
				{part: agent.MessagePart{Type: agent.PartToolCall, Tool: "web.search", ToolArgs: "golang generics"}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "Go - https://go.dev\nDocs - https://doc.example",
				}},
			},
		},
		{
			name:     "web search falls back to action url",
			itemType: "Extension",
			raw:      `{"id":"x","kind":"web.search","query":"","action":{"type":"open","url":"https://example.com"},"results":[]}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:     agent.PartToolCall,
				Tool:     "web.search",
				ToolArgs: "https://example.com",
			}}},
		},
		{
			name:     "image generation shows saved path",
			itemType: "Extension",
			raw:      `{"id":"x","kind":"image_gen.generation","revisedPrompt":"a blue cat","savedPath":"/tmp/cat.png"}`,
			want: []partDraft{
				{part: agent.MessagePart{Type: agent.PartToolCall, Tool: "image_gen.generation", ToolArgs: "a blue cat"}},
				{part: agent.MessagePart{Type: agent.PartToolResult, Content: "/tmp/cat.png"}},
			},
		},
		{
			name:     "image generation shows failure",
			itemType: "Extension",
			raw:      `{"id":"x","kind":"image_gen.generation","revisedPrompt":"","savedPath":"","failure":"rate limited"}`,
			want: []partDraft{
				{part: agent.MessagePart{Type: agent.PartToolCall, Tool: "image_gen.generation"}},
				{part: agent.MessagePart{Type: agent.PartToolResult, Content: "rate limited"}},
			},
		},
		{
			name:     "clock sleep shows seconds",
			itemType: "Extension",
			raw:      `{"id":"x","kind":"clock.sleep","durationMs":30000}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:     agent.PartToolCall,
				Tool:     "clock.sleep",
				ToolArgs: "30s",
			}}},
		},
		{
			name:     "unknown extension kind is a bare tool call",
			itemType: "Extension",
			raw:      `{"id":"x","kind":"future.kind","query":"ignored"}`,
			want: []partDraft{{part: agent.MessagePart{
				Type: agent.PartToolCall,
				Tool: "future.kind",
			}}},
		},
		{
			name:     "collab tool call lists receivers",
			itemType: "CollabAgentToolCall",
			raw:      `{"id":"x","tool":"send_input","status":"completed","receiver_thread_ids":["id-1","id-2"]}`,
			want: []partDraft{{part: agent.MessagePart{
				Type:     agent.PartToolCall,
				Tool:     "send_input",
				ToolArgs: "id-1, id-2",
			}}},
		},
		{
			name:     "subagent started carries child id",
			itemType: "SubAgentActivity",
			raw:      `{"id":"x","kind":"started","agent_thread_id":"child-thread","agent_path":"/root/worker","model":"gpt","reasoning_effort":"high"}`,
			want: []partDraft{{
				part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "subagent",
					ToolArgs: "/root/worker",
				},
				childID: "child-thread",
			}},
		},
		{
			name:     "subagent interacted is ignored",
			itemType: "SubAgentActivity",
			raw:      `{"id":"x","kind":"interacted","agent_thread_id":"child-thread"}`,
		},
		{
			name:     "subagent completed is ignored",
			itemType: "SubAgentActivity",
			raw:      `{"id":"x","kind":"completed","agent_thread_id":"child-thread"}`,
		},
		{
			name:     "context compaction is a marker",
			itemType: "ContextCompaction",
			raw:      `{"id":"x"}`,
			want:     []partDraft{{part: agent.MessagePart{Type: agent.PartCompaction}}},
		},
		{
			name:     "unknown item type is a generic tool call",
			itemType: "FutureThing",
			raw:      `{"id":"x","value":1}`,
			want: []partDraft{{part: agent.MessagePart{
				Type: agent.PartToolCall,
				Tool: "FutureThing",
			}}},
		},
		{
			name:     "malformed item returns an error",
			itemType: "AgentMessage",
			raw:      `{"content":`,
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := itemParts(tt.itemType, json.RawMessage(tt.raw))
			if tt.wantErr {
				if err == nil {
					t.Fatal("itemParts accepted a malformed item")
				}
				return
			}
			if err != nil {
				t.Fatalf("itemParts: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("itemParts = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUserMessage(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantText   string
		wantAttach []string
		wantErr    bool
	}{
		{
			name: "joins text and collects attachments",
			raw: `{"id":"x","content":[` +
				`{"type":"text","text":"line one"},` +
				`{"type":"text","text":"line two"},` +
				`{"type":"local_image","path":"/tmp/a.png"},` +
				`{"type":"skill","name":"review","path":"/skills/review"}]}`,
			wantText:   "line one\nline two",
			wantAttach: []string{"/tmp/a.png", "$review"},
		},
		{
			name:     "empty content",
			raw:      `{"id":"x","content":[]}`,
			wantText: "",
		},
		{
			name:    "malformed",
			raw:     `{"content":`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, attachments, err := userMessage(json.RawMessage(tt.raw))
			if tt.wantErr {
				if err == nil {
					t.Fatal("userMessage accepted a malformed item")
				}
				return
			}
			if err != nil {
				t.Fatalf("userMessage: %v", err)
			}
			if text != tt.wantText {
				t.Errorf("text = %q, want %q", text, tt.wantText)
			}
			if !reflect.DeepEqual(attachments, tt.wantAttach) {
				t.Errorf("attachments = %#v, want %#v", attachments, tt.wantAttach)
			}
		})
	}
}
