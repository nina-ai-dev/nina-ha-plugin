package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Nina is her panel, as this plugin calls it (its token on every call).
type Nina struct {
	URL, Token string
	HTTP       *http.Client
}

func (n *Nina) do(action string, arg map[string]any) error {
	if n == nil || n.URL == "" {
		return nil
	}
	arg["token"] = n.Token
	a, _ := json.Marshal(arg)
	body, _ := json.Marshal(map[string]string{"action": action, "arg": string(a)})
	hc := n.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Post(n.URL+"/api/do", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s: %s %s", action, resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

// retry: a post Nina takes once she is ready (she is starting: her world not yet taking readings), tried for a minute.
func (n *Nina) retry(ctx context.Context, action string, arg map[string]any) error {
	var err error
	for i := 0; i < 30 && ctx.Err() == nil; i++ {
		if err = n.do(action, arg); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	if err != nil {
		log.Printf("nina-ha: %s: %v", action, err)
	}
	return err
}

// Tool is one MCP tool.
type Tool struct {
	Name, Description string
	Schema            map[string]any
	Call              func(ctx context.Context, args map[string]any) (string, bool)
}

// MCP is its MCP server (streamable HTTP, JSON answers).
type MCP struct{ Tools []Tool }

func (s *MCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST JSON-RPC", http.StatusMethodNotAllowed)
		return
	}
	var q struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(q.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	out := map[string]any{"jsonrpc": "2.0", "id": q.ID}
	switch q.Method {
	case "initialize":
		b := make([]byte, 8)
		rand.Read(b)
		w.Header().Set("Mcp-Session-Id", hex.EncodeToString(b))
		out["result"] = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "nina-ha", "version": "0.2.0"}}
	case "ping":
		out["result"] = map[string]any{}
	case "tools/list":
		ts := []map[string]any{}
		for _, t := range s.Tools {
			ts = append(ts, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Schema})
		}
		out["result"] = map[string]any{"tools": ts}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		json.Unmarshal(q.Params, &p)
		text, isErr := "no tool "+p.Name, true
		for _, t := range s.Tools {
			if t.Name == p.Name {
				text, isErr = t.Call(r.Context(), p.Arguments)
			}
		}
		out["result"] = map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}
	default:
		out["error"] = map[string]any{"code": -32601, "message": "no method " + q.Method}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
