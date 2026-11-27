package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"
)

type mcpTool struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	Annotations  json.RawMessage `json:"annotations,omitempty"`
}

type inputSchema struct {
	Properties map[string]propertySchema `json:"properties"`
	Required   []string                  `json:"required"`
}

type propertySchema struct {
	Type        json.RawMessage   `json:"type"`
	Description string            `json:"description"`
	Enum        []json.RawMessage `json:"enum"`
	AnyOf       []propertySchema  `json:"anyOf"`
	OneOf       []propertySchema  `json:"oneOf"`
}

func (tool mcpTool) schema() inputSchema {
	var schema inputSchema
	_ = json.Unmarshal(tool.InputSchema, &schema)
	return schema
}

func flagName(name string) string {
	var result strings.Builder
	var previous rune
	for _, char := range name {
		if unicode.IsUpper(char) && (unicode.IsLower(previous) || unicode.IsDigit(previous)) {
			result.WriteByte('-')
		}
		if char == '_' {
			char = '-'
		}
		result.WriteRune(unicode.ToLower(char))
		previous = char
	}
	return result.String()
}

func (schema propertySchema) types() []string {
	var only string
	if json.Unmarshal(schema.Type, &only) == nil && only != "" {
		return []string{only}
	}
	var multiple []string
	_ = json.Unmarshal(schema.Type, &multiple)
	for _, variant := range append(schema.AnyOf, schema.OneOf...) {
		multiple = append(multiple, variant.types()...)
	}
	return multiple
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func (schema inputSchema) lookup(name string) (string, propertySchema, bool) {
	if property, ok := schema.Properties[name]; ok {
		return name, property, true
	}
	var match string
	for key := range schema.Properties {
		if flagName(key) == name {
			if match != "" {
				return "", propertySchema{}, false
			}
			match = key
		}
	}
	return match, schema.Properties[match], match != ""
}

func writeToolHelp(stdout io.Writer, command string, tool mcpTool) {
	fmt.Fprintf(stdout, "%s\n\nUsage: mediax-cli %s [options]\n\nOptions:\n", tool.Description, command)
	schema := tool.schema()
	keys := make([]string, 0, len(schema.Properties))
	for key := range schema.Properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		property := schema.Properties[key]
		types := strings.Join(property.types(), "|")
		if types == "" {
			types = "value"
		}
		required := ""
		if contains(schema.Required, key) {
			required = " (required)"
		}
		detail := property.Description
		if len(property.Enum) > 0 {
			values := make([]string, 0, len(property.Enum))
			for _, value := range property.Enum {
				values = append(values, string(value))
			}
			detail = strings.TrimSpace(detail + " Allowed: " + strings.Join(values, ", "))
		}
		fmt.Fprintf(stdout, "  --%s <%s>%s  %s\n", flagName(key), types, required, detail)
	}
	fmt.Fprintln(stdout, "  --file <path>          Read a JSON argument object from a file.")
	fmt.Fprintln(stdout, "  --args-json <object>   Pass a JSON argument object.")
	fmt.Fprintln(stdout, "  --json                 Output JSON")
	fmt.Fprintln(stdout, "  -h, --help             Show help")
}

func toolArguments(tool mcpTool, args []string, optionAliases map[string]string) (map[string]json.RawMessage, error) {
	schema := tool.schema()
	values := make(map[string]json.RawMessage)
	var positionals []string
	literal := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !literal && arg == "--" {
			literal = true
			continue
		}
		if literal || !strings.HasPrefix(arg, "--") {
			positionals = append(positionals, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if alias := optionAliases[name]; alias != "" {
			name = alias
		}
		key, property, known := schema.lookup(name)
		file, rawJSON := name == "file", name == "args-json"
		if !file && !rawJSON && !known {
			return nil, fmt.Errorf("Unknown tool option --%s. See %s --help.", name, tool.Name)
		}
		if !hasValue && i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			i++
			value, hasValue = args[i], true
		}
		if !hasValue {
			if !file && !rawJSON && contains(property.types(), "boolean") {
				value = "true"
			} else {
				return nil, fmt.Errorf("Missing value for --%s", name)
			}
		}
		if file || rawJSON {
			if err := mergeArguments(values, value, file); err != nil {
				return nil, err
			}
			continue
		}
		if err := putArgument(values, key, value, property); err != nil {
			return nil, err
		}
	}

	var missing []string
	for _, key := range schema.Required {
		if _, exists := values[key]; !exists {
			missing = append(missing, key)
		}
	}
	if len(positionals) == 1 && len(missing) == 1 {
		key := missing[0]
		return values, putArgument(values, key, positionals[0], schema.Properties[key])
	}
	if len(positionals) != 0 {
		return nil, errors.New("Use named flags for tool arguments. See the command's --help.")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("Missing required tool arguments: %s", strings.Join(missing, ", "))
	}
	return values, nil
}

func mergeArguments(values map[string]json.RawMessage, value string, file bool) error {
	data := []byte(value)
	if file {
		var err error
		data, err = os.ReadFile(value)
		if err != nil {
			return errors.New("无法读取参数文件，请检查文件路径。")
		}
	}
	var supplied map[string]json.RawMessage
	if json.Unmarshal(data, &supplied) != nil || supplied == nil {
		return errors.New("工具参数必须是 JSON 对象。")
	}
	for key, field := range supplied {
		if _, exists := values[key]; exists {
			return fmt.Errorf("Duplicate tool argument %s", key)
		}
		values[key] = field
	}
	return nil
}

func putArgument(values map[string]json.RawMessage, key, value string, property propertySchema) error {
	if _, exists := values[key]; exists {
		return fmt.Errorf("Duplicate tool argument %s", key)
	}
	types := property.types()
	raw := json.RawMessage(value)
	switch {
	case len(types) == 1 && types[0] == "string":
		raw, _ = json.Marshal(value)
	case json.Valid(raw) && (len(types) == 0 || matchesJSONType(types, strings.TrimSpace(value))):
	case len(types) == 0 || contains(types, "string"):
		raw, _ = json.Marshal(value)
	default:
		return fmt.Errorf("Invalid value for --%s. Expected %s.", flagName(key), strings.Join(types, " or "))
	}
	values[key] = raw
	return nil
}

func matchesJSONType(types []string, value string) bool {
	switch value[0] {
	case '{':
		return contains(types, "object")
	case '[':
		return contains(types, "array")
	case '"':
		return contains(types, "string")
	case 'n':
		return contains(types, "null")
	case 't', 'f':
		return contains(types, "boolean")
	default:
		return contains(types, "number") || contains(types, "integer")
	}
}
