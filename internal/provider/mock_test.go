package provider

import (
	"context"
	"testing"
)

func TestMockChat(t *testing.T) {
	tests := []struct {
		name    string
		mock    *Mock
		wantErr bool
	}{
		{"works", &Mock{}, false},
		{"simulated failure", &Mock{Fail: true}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}}
			resp, err := tt.mock.Chat(context.Background(), req)

			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && resp.Content != "mock reply to: hi" {
				t.Errorf("unexpected content: %q", resp.Content)
			}
		})
	}
}
