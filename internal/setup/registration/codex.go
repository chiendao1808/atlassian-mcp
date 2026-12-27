package registration

import (
	"bytes"
	"errors"
	"slices"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const (
	beginMarker = "# BEGIN atlassian-mcp managed block"
	endMarker   = "# END atlassian-mcp managed block"
)

var (
	errNotTOML = errors.New("This file is not valid TOML")
	errMarkers = errors.New(`This file has a damaged "atlassian-mcp managed block"`)
)

// editTOML puts the server into mcp_servers.atlassian. It removes the old table with its children,
// such as .env, and adds the new table at the end. All other text stays as it is.
func editTOML(data []byte, want server) (edit, error) {
	body := bytes.TrimPrefix(data, utf8BOM)
	bom := data[:len(data)-len(body)]
	old, err := decodeTOML(body)
	if err != nil {
		return edit{}, err
	}
	var existing map[string]any
	if section, ok := old["mcp_servers"]; ok {
		servers, ok := section.(map[string]any)
		if !ok {
			return edit{}, errLayout
		}
		if entry, ok := servers[serverName]; ok {
			existing, _ = entry.(map[string]any)
			if existing == nil {
				existing = map[string]any{}
			}
		}
	}
	// This also refuses damaged markers, even when the entry itself is already right.
	kept, marked, err := removeServer(body)
	if err != nil {
		return edit{}, err
	}
	if isCurrent(existing, want) {
		return edit{content: data, existing: existing}, nil
	}
	fields, err := toml.Marshal(want)
	if err != nil {
		return edit{}, err
	}
	table := append([]byte("[mcp_servers."+serverName+"]\n"), fields...)
	newline := []byte("\n")
	if bytes.Contains(body, []byte("\r\n")) {
		newline = []byte("\r\n")
		table = bytes.ReplaceAll(table, []byte("\n"), newline)
	}
	content := append(bytes.Clone(bom), kept...)
	if len(kept) > 0 {
		if !bytes.HasSuffix(kept, []byte("\n")) {
			content = append(content, newline...)
		}
		if !bytes.HasSuffix(kept, append(bytes.Clone(newline), newline...)) {
			content = append(content, newline...)
		}
	}
	content = append(content, table...)

	updated, err := decodeTOML(content[len(bom):])
	if err != nil || !onlyServerChanged(old, updated, "mcp_servers", want) {
		return edit{}, errLayout
	}
	return edit{content: content, existing: existing, marked: marked}, nil
}

func decodeTOML(data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if toml.Unmarshal(data, &doc) != nil {
		return nil, errNotTOML
	}
	return doc, nil
}

// statement is a table header, a setting or a comment line. It ends where the next one starts.
type statement struct {
	start   int
	owned   bool // part of mcp_servers.atlassian
	comment string
}

// removeServer also reports whether the whole old table is inside the block of the old installer.
func removeServer(body []byte) (kept []byte, marked bool, err error) {
	list, err := statements(body)
	if err != nil {
		return nil, false, err
	}
	drop := make([]bool, len(list))
	begin, end, markers := -1, -1, 0
	lastOwned := -1
	for i, s := range list {
		switch {
		case s.comment == beginMarker:
			begin = i
			markers++
		case s.comment == endMarker:
			end = i
			markers++
		case s.owned:
			drop[i] = true
			if lastOwned >= 0 && !slices.ContainsFunc(list[lastOwned+1:i], func(s statement) bool { return s.comment == "" }) {
				// Comments inside the old table go with it: they may hold old values.
				for j := lastOwned; j < i; j++ {
					drop[j] = true
				}
			}
		}
		if s.owned {
			lastOwned = i
		}
	}
	if markers > 0 {
		if markers != 2 || begin < 0 || end < begin {
			return nil, false, errMarkers
		}
		for i := begin; i <= end; i++ {
			if !list[i].owned && list[i].comment == "" {
				return nil, false, errMarkers // another setting would be lost
			}
			drop[i] = true
		}
		owned := func(s statement) bool { return s.owned }
		marked = !slices.ContainsFunc(list[:begin], owned) && !slices.ContainsFunc(list[end:], owned)
	}

	position := 0
	for i := 0; i < len(list); i++ {
		if !drop[i] {
			continue
		}
		kept = append(kept, body[position:list[i].start]...)
		for i+1 < len(list) && drop[i+1] {
			i++
		}
		position = len(body)
		if i+1 < len(list) {
			position = list[i+1].start
		}
	}
	return append(kept, body[position:]...), marked, nil
}

func statements(body []byte) ([]statement, error) {
	parser := unstable.Parser{KeepComments: true}
	parser.Reset(body)
	var list []statement
	var table []string
	for parser.NextExpression() {
		node := parser.Expression()
		first := node.Raw
		var s statement
		if node.Kind == unstable.Comment {
			s.comment = string(bytes.TrimSpace(node.Data))
		} else {
			var path []string
			if node.Kind == unstable.KeyValue {
				path = slices.Clone(table)
			}
			keys := node.Key()
			for i := 0; keys.Next(); i++ {
				if i == 0 {
					first = keys.Node().Raw
				}
				path = append(path, string(keys.Node().Data))
			}
			if node.Kind != unstable.KeyValue {
				table = path
			}
			s.owned = len(path) >= 2 && path[0] == "mcp_servers" && path[1] == serverName
		}
		s.start = bytes.LastIndexByte(body[:first.Offset], '\n') + 1
		list = append(list, s)
	}
	if parser.Error() != nil {
		return nil, errNotTOML
	}
	return list, nil
}
