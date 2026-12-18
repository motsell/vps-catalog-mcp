package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func checkSession(t *testing.T, ctx context.Context, session *mcp.ClientSession) {
	t.Helper()
	init := session.InitializeResult()
	if init == nil || init.ServerInfo == nil || init.ServerInfo.Name != "motsell-vps-catalog" || init.ServerInfo.Version != version || init.ProtocolVersion == "" {
		t.Fatal("MCP initialize failed")
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "find_vps_plans" || tools.Tools[0].Annotations == nil || !tools.Tools[0].Annotations.ReadOnlyHint {
		t.Fatal("MCP tools/list failed", err)
	}
	for _, schema := range []any{tools.Tools[0].InputSchema, tools.Tools[0].OutputSchema} {
		data, err := json.Marshal(schema)
		if err != nil || !strings.Contains(string(data), `"additionalProperties":false`) {
			t.Fatal("strict schema missing", err)
		}
	}
	answer, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "find_vps_plans", Arguments: map[string]any{"locale": "en", "term_months": 6, "min_cpu": 4, "min_ram_gb": 8}})
	if err != nil || answer.IsError || len(answer.Content) != 1 {
		t.Fatal("MCP tools/call failed", err)
	}
	data, err := json.Marshal(answer.StructuredContent)
	if err != nil || strings.Contains(string(data), extraText) || strings.Contains(string(data), "example.invalid") {
		t.Fatal("untrusted output", err)
	}
	var result result
	if err := json.Unmarshal(data, &result); err != nil || result.SourceURL != catalogURL || len(result.Matches) != 2 || result.Matches[0].TotalCents != 10140 || result.Matches[0].PlanCode != "vps-4c8g-80" {
		t.Fatal("unexpected structured result", err)
	}
	text, ok := answer.Content[0].(*mcp.TextContent)
	if !ok || !json.Valid([]byte(text.Text)) || strings.Contains(text.Text, extraText) {
		t.Fatal("legacy result is not safe structured JSON")
	}
}

func TestNativeSDKHandshakeAndErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	calls := 0
	server := newServer(fixtureClient(t, &calls))
	cTransport, sTransport := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, sTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture-client", Version: "0.1.0"}, nil)
	cs, err := client.Connect(ctx, cTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	checkSession(t, ctx, cs)
	for _, args := range []map[string]any{
		{"locale": extraText, "term_months": 1},
		{"locale": "en", "term_months": 2},
		{"locale": "en", "term_months": 1, "plan_code": extraText},
		{"locale": "en", "term_months": 1, "url": "https://example.invalid"},
		{"locale": "en", "term_months": 1, "file": extraText},
	} {
		answer, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "find_vps_plans", Arguments: args})
		if err != nil || !answer.IsError || len(answer.Content) != 1 || answer.StructuredContent != nil {
			t.Fatal("invalid MCP arguments were accepted", err)
		}
		data, _ := json.Marshal(answer.Content)
		if strings.Contains(string(data), extraText) || strings.Contains(string(data), "example.invalid") {
			t.Fatal("tool error echoed input")
		}
	}
	if calls != 1 {
		t.Fatal("invalid arguments contacted catalog")
	}
}

// Test-only subprocess: the shipped main function accepts no arguments and
// has no fixture or alternate destination mode.
func TestStdioFixtureHelper(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "motsell-test-fixture" {
		return
	}
	if err := newServer(fixtureClient(t, nil)).Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestNativeStdioHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture-client", Version: "0.1.0"}, nil)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioFixtureHelper$", "--", "motsell-test-fixture")
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	checkSession(t, ctx, cs)
}
