package tfvars

import (
	"context"
	"fmt"
	"strings"

	"github.com/pandusatrianura/envlens/internal/features/contract"
	"github.com/pandusatrianura/envlens/internal/features/provider"
)

// Adapter extracts variable assignments from Terraform .tfvars files.
type Adapter struct {
	reader provider.FileReader
}

// NewAdapter constructs a tfvars Adapter using the provided FileReader.
// If reader is nil, provider.OSFileReader is used.
func NewAdapter(reader provider.FileReader) *Adapter {
	if reader == nil {
		reader = provider.OSFileReader{}
	}
	return &Adapter{reader: reader}
}

// Name returns the scheme identifier handled by this adapter.
func (a *Adapter) Name() string {
	return "tfvars"
}

// Fetch reads and parses the .tfvars file referenced by ref into a redacted SourceSnapshot.
func (a *Adapter) Fetch(ctx context.Context, ref provider.SourceRef) (contract.SourceSnapshot, error) {
	data, err := a.reader.ReadFile(ctx, ref.Location)
	if err != nil {
		return contract.SourceSnapshot{}, fmt.Errorf("fetching tfvars %s: %w", ref.Location, err)
	}

	vars, err := parseTfvars(ref.Location, data)
	if err != nil {
		return contract.SourceSnapshot{}, err
	}

	return contract.SourceSnapshot{
		Source:  ref.Raw,
		Adapter: a.Name(),
		Vars:    vars,
	}, nil
}

type scanner struct {
	path string
	src  string
	pos  int
	line int
}

func parseTfvars(path string, data []byte) (map[string]contract.VarEntry, error) {
	s := &scanner{
		path: path,
		src:  string(data),
		line: 1,
	}
	vars := make(map[string]contract.VarEntry)

	for {
		if err := s.skipTrivia(); err != nil {
			return nil, err
		}
		if s.eof() {
			break
		}

		keyLine := s.line
		key, err := s.readIdentifier()
		if err != nil {
			return nil, err
		}

		if err := s.skipTrivia(); err != nil {
			return nil, err
		}
		if s.eof() || s.src[s.pos] != '=' {
			return nil, fmt.Errorf("tfvars %s line %d: expected '=' after %q", s.path, keyLine, key)
		}
		s.advance()

		if err := s.skipTrivia(); err != nil {
			return nil, err
		}
		if s.eof() {
			return nil, fmt.Errorf("tfvars %s line %d: expected value for %q", s.path, keyLine, key)
		}

		entry, err := s.readEntry(key, keyLine)
		if err != nil {
			return nil, err
		}
		vars[key] = entry
	}

	return vars, nil
}

func (s *scanner) readEntry(key string, keyLine int) (contract.VarEntry, error) {
	ch := s.src[s.pos]
	if ch == '"' {
		val, err := s.readQuotedString(keyLine)
		if err != nil {
			return contract.VarEntry{}, err
		}
		return contract.VarEntry{
			Key:        key,
			Value:      contract.NewSecretValue(val),
			HasValue:   true,
			SourcePath: s.path,
			Line:       keyLine,
		}, nil
	}

	if ch == '{' || ch == '[' {
		if err := s.skipComposite(ch); err != nil {
			return contract.VarEntry{}, err
		}
		return contract.VarEntry{
			Key:        key,
			HasValue:   false,
			SourcePath: s.path,
			Line:       keyLine,
		}, nil
	}

	raw := s.readBareToken()
	if raw == "" {
		return contract.VarEntry{}, fmt.Errorf("tfvars %s line %d: empty value for %q", s.path, keyLine, key)
	}
	if raw == "null" {
		return contract.VarEntry{
			Key:        key,
			HasValue:   false,
			SourcePath: s.path,
			Line:       keyLine,
		}, nil
	}
	return contract.VarEntry{
		Key:        key,
		Value:      contract.NewSecretValue(raw),
		HasValue:   true,
		SourcePath: s.path,
		Line:       keyLine,
	}, nil
}

func (s *scanner) eof() bool {
	return s.pos >= len(s.src)
}

func (s *scanner) advance() {
	if s.pos < len(s.src) {
		if s.src[s.pos] == '\n' {
			s.line++
		}
		s.pos++
	}
}

func (s *scanner) skipTrivia() error {
	for !s.eof() {
		ch := s.src[s.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			s.advance()
			continue
		}
		if ch == '#' {
			s.skipLine()
			continue
		}
		if ch == '/' && s.pos+1 < len(s.src) {
			next := s.src[s.pos+1]
			if next == '/' {
				s.skipLine()
				continue
			}
			if next == '*' {
				if err := s.skipBlockComment(); err != nil {
					return err
				}
				continue
			}
		}
		break
	}
	return nil
}

func (s *scanner) skipLine() {
	for !s.eof() && s.src[s.pos] != '\n' {
		s.advance()
	}
}

func (s *scanner) skipBlockComment() error {
	startLine := s.line
	s.advance()
	s.advance()
	for !s.eof() {
		if s.src[s.pos] == '*' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '/' {
			s.advance()
			s.advance()
			return nil
		}
		s.advance()
	}
	return fmt.Errorf("tfvars %s line %d: unterminated block comment", s.path, startLine)
}

func (s *scanner) readIdentifier() (string, error) {
	start := s.pos
	for !s.eof() && isIdentChar(s.src[s.pos], s.pos == start) {
		s.advance()
	}
	if s.pos == start {
		return "", fmt.Errorf("tfvars %s line %d: expected variable identifier", s.path, s.line)
	}
	return s.src[start:s.pos], nil
}

func isIdentChar(ch byte, first bool) bool {
	if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
		return true
	}
	if first {
		return false
	}
	return (ch >= '0' && ch <= '9') || ch == '-'
}

func (s *scanner) readQuotedString(startLine int) (string, error) {
	s.advance() // consume opening '"'
	var b strings.Builder
	for !s.eof() {
		ch := s.src[s.pos]
		if ch == '"' {
			s.advance()
			return b.String(), nil
		}
		if ch == '\\' {
			s.advance()
			if s.eof() {
				return "", fmt.Errorf("tfvars %s line %d: unterminated escape sequence", s.path, startLine)
			}
			b.WriteByte(unescapeByte(s.src[s.pos]))
			s.advance()
			continue
		}
		b.WriteByte(ch)
		s.advance()
	}
	return "", fmt.Errorf("tfvars %s line %d: unterminated string literal", s.path, startLine)
}

func unescapeByte(ch byte) byte {
	switch ch {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	default:
		return ch
	}
}

func (s *scanner) skipComposite(openCh byte) error {
	closeCh := byte('}')
	if openCh == '[' {
		closeCh = ']'
	}
	startLine := s.line
	depth := 0

	for !s.eof() {
		ch := s.src[s.pos]
		if ch == '"' {
			if _, err := s.readQuotedString(s.line); err != nil {
				return err
			}
			continue
		}
		if ch == '#' || (ch == '/' && s.pos+1 < len(s.src) && (s.src[s.pos+1] == '/' || s.src[s.pos+1] == '*')) {
			if err := s.skipTrivia(); err != nil {
				return err
			}
			continue
		}
		if ch == openCh {
			depth++
		} else if ch == closeCh {
			depth--
			if depth == 0 {
				s.advance()
				return nil
			}
		}
		s.advance()
	}
	return fmt.Errorf("tfvars %s line %d: unterminated composite block", s.path, startLine)
}

func (s *scanner) readBareToken() string {
	start := s.pos
	for !s.eof() {
		ch := s.src[s.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '#' {
			break
		}
		if ch == '/' && s.pos+1 < len(s.src) && (s.src[s.pos+1] == '/' || s.src[s.pos+1] == '*') {
			break
		}
		s.advance()
	}
	return s.src[start:s.pos]
}
