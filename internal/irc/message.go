// Package irc implements parsing and serialization of IRC lines with IRCv3 message tags.
package irc

import (
	"errors"
	"sort"
	"strings"
)

// Message is a single parsed IRC line.
type Message struct {
	Tags    map[string]string
	Prefix  string
	Command string
	Params  []string
}

var ErrEmpty = errors.New("irc: empty message")

// Nick returns the nick part of a nick!user@host prefix.
func (m *Message) Nick() string {
	p := m.Prefix
	if i := strings.IndexAny(p, "!@"); i >= 0 {
		return p[:i]
	}
	return p
}

// Trailing returns the last parameter or "" if there are none.
func (m *Message) Trailing() string {
	if len(m.Params) == 0 {
		return ""
	}
	return m.Params[len(m.Params)-1]
}

// Parse parses one IRC line; trailing CR/LF is ignored.
func Parse(line string) (*Message, error) {
	line = strings.TrimRight(line, "\r\n")
	m := &Message{}

	if strings.HasPrefix(line, "@") {
		sp := strings.IndexByte(line, ' ')
		if sp < 0 {
			return nil, ErrEmpty
		}
		m.Tags = parseTags(line[1:sp])
		line = strings.TrimLeft(line[sp:], " ")
	}
	if strings.HasPrefix(line, ":") {
		sp := strings.IndexByte(line, ' ')
		if sp < 0 {
			return nil, ErrEmpty
		}
		m.Prefix = line[1:sp]
		line = strings.TrimLeft(line[sp:], " ")
	}

	for line != "" {
		if line[0] == ':' && m.Command != "" {
			m.Params = append(m.Params, line[1:])
			break
		}
		var word string
		if sp := strings.IndexByte(line, ' '); sp < 0 {
			word, line = line, ""
		} else {
			word, line = line[:sp], strings.TrimLeft(line[sp:], " ")
		}
		if m.Command == "" {
			m.Command = strings.ToUpper(word)
		} else {
			m.Params = append(m.Params, word)
		}
	}
	if m.Command == "" {
		return nil, ErrEmpty
	}
	return m, nil
}

// String serializes the message without CRLF. The last parameter is sent as
// trailing when it is empty, contains a space or starts with ':'.
func (m *Message) String() string {
	var b strings.Builder
	if len(m.Tags) > 0 {
		keys := make([]string, 0, len(m.Tags))
		for k := range m.Tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('@')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(';')
			}
			b.WriteString(k)
			if v := m.Tags[k]; v != "" {
				b.WriteByte('=')
				b.WriteString(tagEscaper.Replace(v))
			}
		}
		b.WriteByte(' ')
	}
	if m.Prefix != "" {
		b.WriteByte(':')
		b.WriteString(m.Prefix)
		b.WriteByte(' ')
	}
	b.WriteString(m.Command)
	for i, p := range m.Params {
		b.WriteByte(' ')
		if i == len(m.Params)-1 && (p == "" || strings.Contains(p, " ") || p[0] == ':') {
			b.WriteByte(':')
		}
		b.WriteString(p)
	}
	return b.String()
}

func parseTags(s string) map[string]string {
	tags := make(map[string]string)
	for _, kv := range strings.Split(s, ";") {
		if kv == "" {
			continue
		}
		k, v, _ := strings.Cut(kv, "=")
		tags[k] = tagUnescaper.Replace(v)
	}
	return tags
}

var (
	tagUnescaper = strings.NewReplacer(`\:`, ";", `\s`, " ", `\\`, `\`, `\r`, "\r", `\n`, "\n")
	tagEscaper   = strings.NewReplacer(";", `\:`, " ", `\s`, `\`, `\\`, "\r", `\r`, "\n", `\n`)
)
