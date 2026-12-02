package report

import (
	"encoding/json"
	"io"
)

// JSONFormatter renders Report as indented JSON.
type JSONFormatter struct{}

// Render encodes rep as formatted JSON to w.
func (JSONFormatter) Render(w io.Writer, rep Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
