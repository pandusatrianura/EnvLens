package dotenv

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

// Adapter reads local .env and .env.example files via a FileReader.
type Adapter struct {
	reader provider.FileReader
}

// NewAdapter constructs a dotenv Adapter using the provided FileReader.
// If reader is nil, provider.OSFileReader is used.
func NewAdapter(reader provider.FileReader) *Adapter {
	if reader == nil {
		reader = provider.OSFileReader{}
	}
	return &Adapter{reader: reader}
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "dotenv"
}

// Fetch reads and parses the .env file referenced by ref into a SourceSnapshot.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	data, err := a.reader.ReadFile(ctx, ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("fetching dotenv %s: %w", ref.Location, err)
	}

	vars, err := ParseBytes(ref.Location, data)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

// ParseBytes parses raw .env file bytes into a map of VarEntry keyed by variable name.
func ParseBytes(path string, data []byte) (map[string]contract.VarEntry, error) {
	return parseDotenv(path, data)
}

func parseDotenv(path string, data []byte) (map[string]contract.VarEntry, error) {
	vars := make(map[string]contract.VarEntry)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(strings.TrimSuffix(scanner.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "export\t") {
			line = strings.TrimSpace(line[len("export"):])
		}

		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 {
			return nil, fmt.Errorf("dotenv %s line %d: expected KEY=VALUE format", path, lineNum)
		}

		key := strings.TrimSpace(line[:eqIdx])
		if key == "" {
			return nil, fmt.Errorf("dotenv %s line %d: empty variable name", path, lineNum)
		}

		rawVal := strings.TrimSpace(line[eqIdx+1:])
		parsedVal := parseValue(rawVal)

		vars[key] = contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(parsedVal),
			HasValue:   true,
			SourcePath: path,
			Line:       lineNum,
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanning dotenv %s: %w", path, err)
	}

	return vars, nil
}

func parseValue(raw string) string {
	if raw == "" {
		return ""
	}

	if strings.HasPrefix(raw, `'`) {
		if end := strings.IndexByte(raw[1:], '\''); end >= 0 {
			return raw[1 : 1+end]
		}
		return raw[1:]
	}

	if strings.HasPrefix(raw, `"`) {
		return parseDoubleQuoted(raw[1:])
	}

	// Unquoted values strip inline comments only when '#' is preceded by whitespace.
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && (i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t') {
			return strings.TrimSpace(raw[:i])
		}
	}
	return raw
}

func parseDoubleQuoted(s string) string {
	var b strings.Builder
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			switch ch {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(ch)
			}
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			return b.String()
		}
		b.WriteByte(ch)
	}
	return b.String()
}
