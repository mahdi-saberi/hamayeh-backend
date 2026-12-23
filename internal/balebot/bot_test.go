package balebot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroupIDWithoutBackend(t *testing.T) {
	for _, cmd := range []string{"/id", "/id@hamtalavat_bot"} {
		t.Run(cmd, func(t *testing.T) {
			var got map[string]any
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/sendMessage" {
					t.Errorf("unexpected API method: %s", r.URL.Path)
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				w.Write([]byte(`{"ok":true}`))
			}))
			defer api.Close()
			b := &Bot{base: api.URL, api: "http://127.0.0.1:1", client: api.Client()}
			err := b.handle(context.Background(), Update{Message: &Message{Chat: Chat{ID: "-123456789", Type: "group"}, From: User{ID: "123"}, Text: cmd}})
			if err != nil {
				t.Fatal(err)
			}
			if got["chat_id"] != "-123456789" || !strings.Contains(got["text"].(string), "-123456789") {
				t.Fatalf("unexpected message: %#v", got)
			}
		})
	}
}
