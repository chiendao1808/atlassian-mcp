package common

import (
	"reflect"
	"testing"
)

func TestExtractPageItemsSupportsKnownCollectionsAndActualReturnedCount(t *testing.T) {
	tests := []struct {
		name    string
		field   string
		items   []any
		startAt int
	}{
		{name: "values", field: "values", items: []any{"version-1", "version-2"}, startAt: 10},
		{name: "issues", field: "issues", items: []any{"PROJ-1", "PROJ-2", "PROJ-3"}, startAt: 20},
		{name: "comments", field: "comments", items: []any{"comment-1"}, startAt: 30},
		{name: "worklogs", field: "worklogs", items: []any{"worklog-1", "worklog-2", "worklog-3", "worklog-4"}, startAt: 40},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// total and isLast are intentionally absent: one page must remain usable
			// when Jira omits either optional metadata field.
			page := map[string]any{tt.field: tt.items, "maxResults": 50}
			got, nextStart := ExtractPageItems(page, tt.startAt)
			if !reflect.DeepEqual(got, tt.items) {
				t.Fatalf("items = %#v, want %#v", got, tt.items)
			}
			if nextStart != tt.startAt+len(tt.items) {
				t.Fatalf("nextStart = %d, want %d (actual item count %d)", nextStart, tt.startAt+len(tt.items), len(tt.items))
			}
		})
	}
}

func TestExtractPageItemsDoesNotRequirePaginationMetadataOrFetchPages(t *testing.T) {
	page := map[string]any{
		"issues": []any{"PROJ-1"},
		// There is intentionally no total or isLast field, and no client/context
		// is accepted by the helper: extraction is one-page and side-effect free.
	}

	got, nextStart := ExtractPageItems(page, 7)
	if !reflect.DeepEqual(got, []any{"PROJ-1"}) {
		t.Fatalf("items = %#v, want one returned issue", got)
	}
	if nextStart != 8 {
		t.Fatalf("nextStart = %d, want 8", nextStart)
	}
}

func TestExtractPageItemsLeavesOffsetUnchangedWhenNoKnownCollectionExists(t *testing.T) {
	got, nextStart := ExtractPageItems(map[string]any{"total": 12, "isLast": false}, 9)
	if got != nil {
		t.Fatalf("items = %#v, want nil", got)
	}
	if nextStart != 9 {
		t.Fatalf("nextStart = %d, want unchanged startAt 9", nextStart)
	}
}
