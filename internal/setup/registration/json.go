package registration

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"unicode/utf8"
)

// claudeMarker starts the "_comment" that the old installers put into a project's .mcp.json. The
// name of the script follows.
const claudeMarker = "atlassian-mcp managed by install-from-remote."

var utf8BOM = []byte("\xef\xbb\xbf")

var (
	errNotJSON = errors.New("This file is not valid JSON")
	errLayout  = errors.New("This file has an unexpected layout")
)

// editJSON puts the server at mcpServers.atlassian. It splices text instead of writing the decoded
// document again, so numbers, key order and formatting of everything else stay as they are.
func editJSON(data []byte, want server) (edit, error) {
	body := bytes.TrimPrefix(data, utf8BOM)
	bom := data[:len(data)-len(body)]
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}\n")
	}
	old, err := decodeJSON(body)
	if err != nil {
		return edit{}, err
	}
	start := bytes.IndexByte(body, '{')
	root, err := members(body, start)
	if err != nil {
		return edit{}, err
	}
	var content []byte
	var existing map[string]any
	servers, ok := find(root, "mcpServers")
	if !ok {
		content = insert(body, start, root, "", "mcpServers", map[string]any{serverName: want})
	} else {
		list, err := members(body, servers.start)
		if err != nil {
			return edit{}, err
		}
		if entry, ok := find(list, serverName); ok {
			dec := json.NewDecoder(bytes.NewReader(body[entry.start:entry.end]))
			dec.UseNumber() // a valid number may be too large for a float64
			if err := uniqueNames(dec); err != nil {
				return edit{}, err
			}
			existing, _ = old["mcpServers"].(map[string]any)[serverName].(map[string]any)
			if existing == nil {
				existing = map[string]any{}
			}
			value := encode(want, entry, unit(servers, entry))
			content = splice(body, entry.start, entry.end, value)
		} else {
			content = insert(body, servers.start, list, servers.indent, serverName, want)
		}
	}

	updated, err := decodeJSON(content)
	if err != nil || !onlyServerChanged(old, updated, "mcpServers", want) {
		return edit{}, errLayout
	}
	marked := old["_comment"] == claudeMarker+"sh" || old["_comment"] == claudeMarker+"ps1"
	return edit{content: append(bytes.Clone(bom), content...), existing: existing, marked: marked}, nil
}

// uniqueNames reads one value and refuses a name that an object in it has twice. Nobody can tell
// which of the two counts for the agent, so the entry cannot be classified.
func uniqueNames(dec *json.Decoder) error {
	open, err := dec.Token()
	if err != nil {
		return errNotJSON
	}
	if _, nested := open.(json.Delim); !nested {
		return nil
	}
	seen := map[string]bool{}
	for dec.More() {
		if open == json.Delim('{') {
			token, err := dec.Token()
			if err != nil {
				return errNotJSON
			}
			name, _ := token.(string)
			if seen[name] {
				return errLayout
			}
			seen[name] = true
		}
		if err := uniqueNames(dec); err != nil {
			return err
		}
	}
	_, err = dec.Token() // the closing bracket
	return err
}

func decodeJSON(data []byte) (map[string]any, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, errNotJSON
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc map[string]any
	if dec.Decode(&doc) != nil || doc == nil {
		return nil, errLayout
	}
	return doc, nil
}

// member is one name and value of an object. start and end delimit the value.
type member struct {
	name       string
	start, end int
	ownLine    bool
	indent     string // set only for a member on its own line
}

func members(data []byte, start int) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(data[start:]))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return nil, errLayout
	}
	var list []member
	seen := map[string]bool{}
	previous := start
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, errNotJSON
		}
		name, _ := token.(string)
		if seen[name] {
			// Agents disagree on which duplicate counts, so no edit is safe.
			return nil, errLayout
		}
		seen[name] = true
		line := bytes.LastIndexByte(data[:start+int(dec.InputOffset())], '\n') + 1
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return nil, errNotJSON
		}
		m := member{name: name, end: start + int(dec.InputOffset())}
		m.start = m.end - len(raw)
		if line > previous {
			m.ownLine = true
			text := data[line:m.start]
			m.indent = string(text[:len(text)-len(bytes.TrimLeft(text, " \t"))])
		}
		previous = m.end
		list = append(list, m)
	}
	return list, nil
}

func find(list []member, name string) (member, bool) {
	for _, m := range list {
		if m.name == name {
			return m, true
		}
	}
	return member{}, false
}

// unit returns the extra indentation of a child, or two spaces when it cannot be seen.
func unit(parent, child member) string {
	if extra, ok := strings.CutPrefix(child.indent, parent.indent); ok && extra != "" {
		return extra
	}
	return "  "
}

// insert adds a member at the end of the object that starts at start.
func insert(data []byte, start int, list []member, parentIndent, name string, value any) []byte {
	key := `"` + name + `": `
	if len(list) > 0 {
		last := list[len(list)-1]
		separator := ", "
		if last.ownLine {
			separator = ",\n" + last.indent
		}
		text := separator + key + string(encode(value, last, unit(member{indent: parentIndent}, last)))
		return splice(data, last.end, last.end, []byte(text))
	}
	child := member{ownLine: true, indent: parentIndent + "  "}
	text := "{\n" + child.indent + key + string(encode(value, child, "  ")) + "\n" + parentIndent + "}"
	end := start + bytes.IndexByte(data[start:], '}') + 1
	return splice(data, start, end, []byte(text))
}

// encode formats a value like its neighbor: indented when that has its own line, else compact.
func encode(value any, at member, unit string) []byte {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if at.ownLine {
		enc.SetIndent(at.indent, unit)
	}
	_ = enc.Encode(value) // only strings, a bool and maps of them: cannot fail
	return bytes.TrimSpace(out.Bytes())
}

func splice(data []byte, start, end int, text []byte) []byte {
	if bytes.Contains(data, []byte("\r\n")) {
		text = bytes.ReplaceAll(text, []byte("\n"), []byte("\r\n"))
	}
	return bytes.Join([][]byte{data[:start], text, data[end:]}, nil)
}

// onlyServerChanged proves that an edited document has the wanted entry and is otherwise equal.
// It removes the entry from both documents.
func onlyServerChanged(old, updated map[string]any, section string, want server) bool {
	servers, _ := updated[section].(map[string]any)
	entry, _ := servers[serverName].(map[string]any)
	if !isCurrent(entry, want) {
		return false
	}
	delete(servers, serverName)
	if oldServers, ok := old[section].(map[string]any); ok {
		delete(oldServers, serverName)
	} else if len(servers) == 0 {
		delete(updated, section)
	}
	return reflect.DeepEqual(old, updated)
}
