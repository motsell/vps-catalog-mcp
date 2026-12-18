package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const version = "0.1.0"

const inputSchema = `{
  "type":"object","additionalProperties":false,"required":["locale","term_months"],
  "properties":{
    "locale":{"type":"string","enum":["ru","en"],"description":"Language of the purchase page"},
    "term_months":{"type":"integer","enum":[1,3,6,12]},
    "plan_code":{"type":"string","enum":["vps-2c4g","vps-4c8g-80","vps-8c16g-160"]},
    "min_cpu":{"type":"integer","minimum":0,"maximum":128},
    "min_ram_gb":{"type":"integer","minimum":0,"maximum":1024},
    "min_disk_gb":{"type":"integer","minimum":0,"maximum":16384}
  }
}`

const outputSchema = `{
  "type":"object","additionalProperties":false,
  "required":["source_url","catalog_generated_at","currency","term_months","matches","note"],
  "properties":{
    "source_url":{"type":"string","const":"https://motsell.com/catalog.json"},
    "catalog_generated_at":{"type":"string","format":"date-time"},
    "currency":{"type":"string","const":"USD"},
    "term_months":{"type":"integer","enum":[1,3,6,12]},
    "matches":{"type":"array","maxItems":3,"items":{
      "type":"object","additionalProperties":false,
      "required":["plan_code","cpu","ram_gb","disk_gb","total_usd_cents","purchase_url"],
      "properties":{
        "plan_code":{"type":"string","enum":["vps-2c4g","vps-4c8g-80","vps-8c16g-160"]},
        "cpu":{"type":"integer","enum":[2,4,8]},
        "ram_gb":{"type":"integer","enum":[4,8,16]},
        "disk_gb":{"type":"integer","enum":[40,80,160]},
        "total_usd_cents":{"type":"integer","minimum":1,"maximum":99999999},
        "purchase_url":{"type":"string","maxLength":256}
      }
    }},
    "note":{"type":"string","maxLength":300}
  }
}`

func toolError(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}}
}

func newServer(client *http.Client) *mcp.Server {
	// Disable the SDK's default logging capability. This is a local stdio-only
	// process; it opens no listening socket and takes no credentials.
	server := mcp.NewServer(&mcp.Implementation{Name: "motsell-vps-catalog", Version: version}, &mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{}})
	server.AddTool(&mcp.Tool{
		Name:         "find_vps_plans",
		Description:  "Find MOTSELL VPS plans matching CPU, RAM, disk and rental term. Returns the current catalog price in USD cents, the source and a plan link. Does not check capacity or place an order.",
		InputSchema:  json.RawMessage(inputSchema),
		OutputSchema: json.RawMessage(outputSchema),
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if req == nil || req.Params == nil {
			return toolError(errArguments.Error()), nil
		}
		q, err := decodeQuery(req.Params.Arguments)
		if err != nil {
			// Do not return input or decoder error text to the model.
			return toolError(errArguments.Error()), nil
		}
		c, err := fetchCatalog(ctx, client)
		if err != nil {
			return toolError(errCatalog.Error()), nil
		}
		selected := selectPlans(c, q)
		// The structured result contains only bounded numbers, fixed enum values,
		// canonical dates, constructed official links and a fixed locale note.
		data, err := json.Marshal(selected)
		if err != nil {
			return toolError(errCatalog.Error()), nil
		}
		return &mcp.CallToolResult{StructuredContent: selected, Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil
	})
	return server
}

func main() {
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "This MCP server takes no command-line arguments.")
		os.Exit(1)
	}
	if err := newServer(catalogClient(nil)).Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		// Never print raw protocol, network or input errors.
		fmt.Fprintln(os.Stderr, "MOTSELL catalog MCP session ended with an error.")
		os.Exit(1)
	}
}
