package store

import (
	"encoding/json"
	"fmt"
)

// jsonOf reads a jsonb column into the Go value it points to.
type jsonOf struct{ v any }

// Scan implements sql.Scanner for pgx.
func (j *jsonOf) Scan(src any) error {
	switch b := src.(type) {
	case nil:
		return nil
	case []byte:
		return json.Unmarshal(b, j.v)
	case string:
		return json.Unmarshal([]byte(b), j.v)
	}
	return fmt.Errorf("store: cannot read %T as json", src)
}

// jsonArg is v as the JSON document a jsonb parameter takes.
func jsonArg(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("null") // values here are plain structs of numbers and strings; the column's check refuses null
	}
	return b
}
