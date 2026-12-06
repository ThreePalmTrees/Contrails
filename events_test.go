package main

import (
	"encoding/json"
	"testing"
)

func TestEmitSourceChanged(t *testing.T) {
	tests := []struct {
		name       string
		sourceType AgentSourceType
		wantName   string
		wantErr    bool
	}{
		{"opencode", AgentSourceOpenCode, "opencode:changed", false},
		{"codex", AgentSourceCodex, "codex:changed", false},
		{"copilotcli", AgentSourceCopilotCLI, "copilotcli:changed", false},
		{"vscode has no change event", AgentSourceVSCode, "", true},
		{"unknown source type", AgentSourceType("unknown"), "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			emitter := &RecordingEmitter{}
			payload := SourceChangedEvent{ProjectID: "project-1"}

			err := emitSourceChanged(emitter, tt.sourceType, payload)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				if len(emitter.Events) != 0 {
					t.Fatalf("expected no events, got %d", len(emitter.Events))
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(emitter.Events) != 1 {
				t.Fatalf("expected 1 event, got %d", len(emitter.Events))
			}
			got := emitter.Events[0]
			if got.Name != tt.wantName {
				t.Errorf("event name = %q, want %q", got.Name, tt.wantName)
			}
			if len(got.Data) != 1 {
				t.Fatalf("expected 1 payload, got %d", len(got.Data))
			}
			gotPayload, ok := got.Data[0].(SourceChangedEvent)
			if !ok {
				t.Fatalf("payload type = %T, want SourceChangedEvent", got.Data[0])
			}
			if gotPayload != payload {
				t.Errorf("payload = %+v, want %+v", gotPayload, payload)
			}
		})
	}
}

func TestSourceChangedEvent_JSONProjectID(t *testing.T) {
	data, err := json.Marshal(SourceChangedEvent{ProjectID: "project-1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := string(data), `{"projectId":"project-1"}`; got != want {
		t.Errorf("JSON = %s, want %s", got, want)
	}
}
