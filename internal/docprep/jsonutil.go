package docprep

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ValidateRoundFlags checks that round is "", "current", or "new" and that
// roundTitle is only provided with round "new".
func ValidateRoundFlags(round, roundTitle string) error {
	switch round {
	case "", "current", "new":
	default:
		return errors.New(`--round must be "current" or "new"`)
	}
	if roundTitle != "" && round != "new" {
		return errors.New(`--round-title requires --round new`)
	}
	return nil
}

// JSONErrorAt appends the 1-based line and column of a json.SyntaxError in raw,
// returning other errors unchanged.
func JSONErrorAt(raw []byte, err error) error {
	var se *json.SyntaxError
	if !errors.As(err, &se) {
		return err
	}
	line, col := lineCol(raw, se.Offset)
	return fmt.Errorf("%w (line %d, column %d)", err, line, col)
}

func lineCol(data []byte, offset int64) (int, int) {
	if offset > int64(len(data)) {
		offset = int64(len(data))
	}
	pos := offset - 1
	if pos < 0 {
		pos = 0
	}
	line, col := 1, 1
	for _, b := range data[:pos] {
		if b == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}
