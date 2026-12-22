package docprep

import "testing"

func TestLineCol(t *testing.T) {
	tests := []struct {
		name     string
		data     string
		offset   int64
		wantLine int
		wantCol  int
	}{
		{"first line bracket", `{ "a": ]`, 8, 1, 8},
		{"multiline second comma", "{\n  \"version\": 1,\n  \"title\": \"T\",,\n}", 34, 3, 16},
		{"offset one is start", "abc", 1, 1, 1},
		{"offset past end clamps", "ab\ncd", 100, 2, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line, col := lineCol([]byte(tt.data), tt.offset)
			if line != tt.wantLine || col != tt.wantCol {
				t.Fatalf("lineCol() = (%d, %d), want (%d, %d)", line, col, tt.wantLine, tt.wantCol)
			}
		})
	}
}
