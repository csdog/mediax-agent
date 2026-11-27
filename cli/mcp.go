package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
)

const (
	protocolVersion = "2025-11-25"
	maxMCPResponse  = 16 << 20
)

type mcpClient struct {
	config   mcpConfig
	settings cliSettings
	http     *http.Client
	protocol string
	session  string
	nextID   int
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type mcpHTTPError int

func (status mcpHTTPError) Error() string {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return fmt.Sprintf("MediaX MCP 认证失败（HTTP %d），请检查 mcp.json 或重启 Desktop。", status)
	}
	return fmt.Sprintf("MediaX MCP 返回 HTTP %d。", status)
}

func newMCPClient(config mcpConfig, settings cliSettings) *mcpClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: settings.ConnectionTimeout}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		// Resolve the supported localhost alias without consulting DNS.
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}
	return &mcpClient{config: config, settings: settings, http: &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (client *mcpClient) request(ctx context.Context, method string, params any, result any) error {
	message := rpcMessage{JSONRPC: "2.0", Method: method, Params: params}
	if result != nil {
		client.nextID++
		message.ID = client.nextID
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	response, err := client.send(ctx, http.MethodPost, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return mcpHTTPError(response.StatusCode)
	}
	if result == nil {
		return nil
	}
	if method == "initialize" {
		client.session = response.Header.Get("Mcp-Session-Id")
	}

	reader := io.LimitReader(response.Body, maxMCPResponse)
	var reply rpcMessage
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaType == "text/event-stream" {
		reply, err = readRPCEvent(reader, message.ID)
	} else {
		err = json.NewDecoder(reader).Decode(&reply)
	}
	if ctx.Err() == context.DeadlineExceeded {
		return errors.New("连接 MediaX MCP 超时。")
	}
	if err != nil || reply.JSONRPC != "2.0" || reply.ID != message.ID {
		return errors.New("MediaX MCP returned an invalid JSON-RPC response")
	}
	if reply.Error != nil {
		return fmt.Errorf("MCP %s (%d): %s", method, reply.Error.Code, redact(reply.Error.Message, client.config.Token))
	}
	if len(reply.Result) == 0 || json.Unmarshal(reply.Result, result) != nil {
		return errors.New("MediaX MCP returned an invalid result")
	}
	return nil
}

func readRPCEvent(reader io.Reader, wantID int) (rpcMessage, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), maxMCPResponse)
	var data []string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			var reply rpcMessage
			if len(data) > 0 && json.Unmarshal([]byte(strings.Join(data, "\n")), &reply) == nil && reply.ID == wantID {
				return reply, nil
			}
			data = data[:0]
		} else if value, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(value, " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return rpcMessage{}, err
	}
	return rpcMessage{}, io.ErrUnexpectedEOF
}

func (client *mcpClient) send(ctx context.Context, method string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, client.config.URL, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("Invalid MediaX MCP URL")
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+client.config.Token)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if client.protocol != "" {
		req.Header.Set("MCP-Protocol-Version", client.protocol)
	}
	if client.session != "" {
		req.Header.Set("Mcp-Session-Id", client.session)
	}
	response, err := client.http.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errors.New("连接 MediaX MCP 超时。")
		}
		return nil, errors.New("无法连接 MediaX MCP。请确认 Desktop 正在运行。")
	}
	return response, nil
}

func (client *mcpClient) initialize(ctx context.Context) error {
	var response struct {
		Protocol     string `json:"protocolVersion"`
		Capabilities struct {
			Tools json.RawMessage `json:"tools"`
		} `json:"capabilities"`
	}
	params := map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "mediax-cli", "version": version},
	}
	if err := client.request(ctx, "initialize", params, &response); err != nil {
		return err
	}
	switch response.Protocol {
	case protocolVersion, "2025-06-18", "2025-03-26":
		client.protocol = response.Protocol
	default:
		return errors.New("MediaX MCP negotiated an unsupported protocol version")
	}
	if len(response.Capabilities.Tools) == 0 {
		return errors.New("MediaX MCP did not advertise tools")
	}
	return client.request(ctx, "notifications/initialized", nil, nil)
}

func (client *mcpClient) close() {
	defer client.http.CloseIdleConnections()
	if client.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), client.settings.SessionCloseTimeout)
	defer cancel()
	if response, err := client.send(ctx, http.MethodDelete, nil); err == nil {
		response.Body.Close()
	}
}

func (client *mcpClient) listTools(ctx context.Context) ([]mcpTool, error) {
	tools := []mcpTool{}
	cursors := make(map[string]bool)
	params := make(map[string]string)
	for {
		var page struct {
			Tools      []mcpTool `json:"tools"`
			NextCursor string    `json:"nextCursor"`
		}
		if err := client.request(ctx, "tools/list", params, &page); err != nil {
			return nil, err
		}
		tools = append(tools, page.Tools...)
		if page.NextCursor == "" {
			return tools, nil
		}
		if cursors[page.NextCursor] {
			return nil, errors.New("MediaX MCP repeated a tools/list cursor")
		}
		cursors[page.NextCursor] = true
		params["cursor"] = page.NextCursor
	}
}

func (client *mcpClient) callTool(ctx context.Context, name string, args map[string]json.RawMessage) (any, error) {
	var output struct {
		Structured json.RawMessage   `json:"structuredContent"`
		Content    []json.RawMessage `json:"content"`
		IsError    bool              `json:"isError"`
	}
	params := map[string]any{"name": name, "arguments": args}
	if err := client.request(ctx, "tools/call", params, &output); err != nil {
		return nil, err
	}

	var body struct {
		Data  json.RawMessage `json:"data"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(output.Structured, &body)
	if output.IsError {
		message := body.Error.Message
		for _, entry := range output.Content {
			if message != "" {
				break
			}
			var item struct {
				Type, Text string
			}
			if json.Unmarshal(entry, &item) == nil && item.Type == "text" {
				message = item.Text
			}
		}
		if message == "" {
			message = "MediaX MCP 工具执行失败。"
		}
		return nil, errors.New(redact(message, client.config.Token))
	}
	if len(body.Data) > 0 {
		return body.Data, nil
	}
	if len(output.Structured) > 0 {
		return output.Structured, nil
	}
	return output.Content, nil
}
