package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

//go:embed version.txt
var embeddedVersion string

var version = strings.TrimSpace(embeddedVersion)

// Old spellings resolve to tools only when the current server advertises them.
var legacyCommands = map[string]string{
	"accounts list": "accounts_list", "accounts refresh": "account_refresh",
	"publish": "task_create", "calendar": "calendar_list",
	"tasks list": "tasks_list", "tasks get": "task_get", "tasks reschedule": "task_reschedule",
	"tasks retry": "target_retry", "tasks resume": "target_resume", "tasks verify": "target_verify",
}

type result struct {
	OK      bool         `json:"ok"`
	Action  string       `json:"action"`
	Version string       `json:"version"`
	Data    any          `json:"data"`
	Error   *resultError `json:"error,omitempty"`
}

type resultError struct {
	Message string `json:"message"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 1 {
		switch argv[0] {
		case "--refresh-update-cache":
			refreshUpdateCache()
			return 0
		case "--prime-mcp-tools":
			if installCLISettings() != nil {
				return 1
			}
			return runToolCacheWorker(primeIfMissing)
		case "--refresh-mcp-tools":
			return runToolCacheWorker(refreshIfDue)
		}
	}
	var args []string
	help, asJSON := false, false
	for index, arg := range argv {
		switch arg {
		case "--":
			args = append(args, argv[index:]...)
			goto parsed
		case "--help", "-h":
			help = true
		case "--version", "-v":
			fmt.Fprintln(stdout, version)
			return 0
		case "--json", "--json=true":
			asJSON = true
		case "--no-json", "--json=false":
			asJSON = false
		default:
			args = append(args, arg)
		}
	}
parsed:
	if len(args) > 0 && args[0] == "doctor" {
		switch {
		case help:
			fmt.Fprintln(stdout, "Usage: mediax-cli doctor [options]\n\nCheck the local MediaX MCP configuration and connection.\n\nOptions:\n  --json  Output JSON\n  -h, --help  Show help")
			return 0
		case len(args) != 1:
			fmt.Fprintln(stderr, "Usage: mediax-cli doctor [--json]")
			return 1
		}
		notifyUpdate(stderr)
		settings, err := readCLISettings()
		if err != nil {
			return writeResult(stdout, "doctor", asJSON, false, nil, &resultError{Message: err.Error()}, nil)
		}
		report := diagnose(settings)
		return writeResult(stdout, "doctor", asJSON, report.Readiness.CanCallControlAPI, report, nil, report.lines())
	}

	name, toolName, action := "", "", "tools"
	explicitTool := false
	if len(args) > 0 {
		name, args = args[0], args[1:]
		switch {
		case name == "call":
			if len(args) == 0 {
				fmt.Fprintln(stdout, "Usage: mediax-cli call <tool> [flags] [--json]")
				if help {
					return 0
				}
				return 1
			}
			explicitTool = true
			toolName, action, args = args[0], args[0], args[1:]
		case (name == "accounts" || name == "tasks") && len(args) > 0 && !strings.HasPrefix(args[0], "-") && legacyCommands[name+" "+args[0]] != "":
			name, args = name+" "+args[0], args[1:]
		}
		if !explicitTool && name != "tools" {
			toolName = name
			action = strings.ReplaceAll(name, " ", ".")
		}
	}

	if name == "tools" && help {
		fmt.Fprintln(stdout, "Usage: mediax-cli tools [options]\n\nRead the local tool cache.\n\nOptions:\n  --refresh  Fetch the current tool list before displaying it\n  --json  Output JSON\n  -h, --help  Show help")
		return 0
	}
	if name != "" && !help {
		notifyUpdate(stderr)
	}
	resolved := resolveMCP()
	if resolved.config == nil {
		message := resolved.parseError
		if message == "" {
			message = "找不到 MCP 配置。请启动 MediaX Desktop，再运行 mediax-cli doctor。"
		}
		if name == "" {
			printHelp(stdout, nil)
			fmt.Fprintln(stdout, "\n"+message)
			return 0
		}
		return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: message}, nil)
	}
	settings, err := readCLISettings()
	if err != nil {
		return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: err.Error()}, nil)
	}
	config := *resolved.config
	var cache toolCache
	if name == "tools" && len(args) > 0 {
		if len(args) != 1 || args[0] != "--refresh" {
			return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: "Usage: mediax-cli tools [--refresh] [--json]"}, nil)
		}
		cache, err = refreshToolCache(config, settings, refreshNow)
		if err != nil {
			return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: err.Error()}, nil)
		}
	} else {
		cache = readToolCache(toolCachePath(config))
		scheduleToolRefresh(cache, settings)
	}
	tools := cache.Tools
	if name == "" {
		printHelp(stdout, tools)
		if tools == nil {
			fmt.Fprintln(stdout, "\n"+missingToolCache)
		}
		return 0
	}
	if tools == nil {
		return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: missingToolCache}, nil)
	}
	if name == "tools" {
		return writeResult(stdout, action, asJSON, true, tools, nil, toolListLines(tools))
	}

	tool, found := findTool(tools, toolName)
	usedLegacy := false
	if alias := legacyCommands[name]; !explicitTool && !found && alias != "" {
		tool, found = findTool(tools, alias)
		usedLegacy = found
	}
	if !found && !explicitTool && len(args) == 0 && (name == "accounts" || name == "tasks") {
		var group []mcpTool
		for alias, canonical := range legacyCommands {
			if !strings.HasPrefix(alias, name+" ") {
				continue
			}
			if available, ok := findTool(tools, canonical); ok {
				available.Name = alias
				group = append(group, available)
			}
		}
		if len(group) > 0 {
			sort.Slice(group, func(i, j int) bool { return group[i].Name < group[j].Name })
			return writeResult(stdout, action, asJSON, true, group, nil, toolListLines(group))
		}
	}
	if !found {
		return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: "Unknown cached MCP tool: " + toolName + ". Run mediax-cli tools --refresh to update."}, nil)
	}
	if help {
		display := name
		if name == "call" {
			display += " " + toolName
		}
		writeToolHelp(stdout, display, tool)
		return 0
	}
	var aliases map[string]string
	if usedLegacy && name == "tasks reschedule" {
		aliases = map[string]string{"at": "scheduled-at"}
	}
	params, err := toolArguments(tool, args, aliases)
	if err != nil {
		return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: err.Error()}, nil)
	}
	data, err := executeMCPTool(config, settings, tool.Name, params)
	if err != nil {
		return writeResult(stdout, action, asJSON, false, nil, &resultError{Message: err.Error()}, nil)
	}
	return writeResult(stdout, action, asJSON, true, data, nil, []string{action + " 完成", prettyJSON(data)})
}

func executeMCPTool(config mcpConfig, settings cliSettings, name string, params map[string]json.RawMessage) (any, error) {
	client := newMCPClient(config, settings)
	defer client.close()
	initCtx, cancelInit := context.WithTimeout(context.Background(), settings.ConnectionTimeout)
	err := client.initialize(initCtx)
	cancelInit()
	if err != nil {
		return nil, err
	}

	ctx := context.Background()
	if settings.ToolCallTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, settings.ToolCallTimeout)
		defer cancel()
	}
	return client.callTool(ctx, name, params)
}

func discoverTools(ctx context.Context, client *mcpClient) ([]mcpTool, error) {
	if err := client.initialize(ctx); err != nil {
		return nil, err
	}
	return client.listTools(ctx)
}

func findTool(tools []mcpTool, name string) (mcpTool, bool) {
	var match mcpTool
	matches := 0
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
		if flagName(tool.Name) == name {
			match = tool
			matches++
		}
	}
	return match, matches == 1
}

func printHelp(w io.Writer, tools []mcpTool) {
	fmt.Fprintf(w, "MediaX Agent CLI v%s\n\n", version)
	fmt.Fprintln(w, "Usage: mediax-cli <command> [options]")
	fmt.Fprintln(w, "\nCommands:")
	fmt.Fprintln(w, "  doctor                 Check the local MediaX MCP connection")
	fmt.Fprintln(w, "  tools                  List cached tools from MediaX Desktop")
	fmt.Fprintln(w, "  call                   Invoke a tool by its MCP name")
	for _, line := range toolListLines(tools) {
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w, "\nOptions:")
	fmt.Fprintln(w, "  --json                 Output JSON")
	fmt.Fprintln(w, "  -h, --help             Show help")
	fmt.Fprintln(w, "  -v, --version          Show version")
	fmt.Fprintln(w, "\nUse mediax-cli <tool> --help for its current arguments.")
}

func toolListLines(tools []mcpTool) []string {
	lines := make([]string, 0, len(tools))
	for _, tool := range tools {
		description, _, _ := strings.Cut(tool.Description, "\n")
		lines = append(lines, fmt.Sprintf("  %-22s %s", tool.Name, description))
	}
	sort.Strings(lines)
	return lines
}

func writeResult(stdout io.Writer, action string, asJSON, ok bool, data any, failure *resultError, lines []string) int {
	if asJSON {
		fmt.Fprintln(stdout, prettyJSON(result{OK: ok, Action: action, Version: version, Data: data, Error: failure}))
	} else if failure != nil {
		fmt.Fprintln(stdout, failure.Message)
	} else {
		for _, line := range lines {
			fmt.Fprintln(stdout, line)
		}
	}
	if ok {
		return 0
	}
	return 1
}

func prettyJSON(value any) string {
	var out strings.Builder
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
	return strings.TrimSuffix(out.String(), "\n")
}
