package irc

import (
	"reflect"
	"testing"
)

func TestParseTwitchPrivmsg(t *testing.T) {
	line := `@badge-info=subscriber/8;color=#FF4500;display-name=Some\sOne;mod=1 :someone!someone@someone.tmi.twitch.tv PRIVMSG #chan :hello world :)` + "\r\n"
	m, err := Parse(line)
	if err != nil {
		t.Fatal(err)
	}
	if m.Command != "PRIVMSG" || m.Nick() != "someone" {
		t.Fatalf("bad command/nick: %+v", m)
	}
	if m.Tags["display-name"] != "Some One" || m.Tags["color"] != "#FF4500" || m.Tags["mod"] != "1" {
		t.Fatalf("bad tags: %+v", m.Tags)
	}
	if !reflect.DeepEqual(m.Params, []string{"#chan", "hello world :)"}) {
		t.Fatalf("bad params: %q", m.Params)
	}
}

func TestParseNoPrefixAndParams(t *testing.T) {
	m, err := Parse("PING :tmi.twitch.tv")
	if err != nil || m.Command != "PING" || m.Trailing() != "tmi.twitch.tv" {
		t.Fatalf("%+v %v", m, err)
	}
	m, err = Parse(":tmi.twitch.tv CLEARCHAT #chan")
	if err != nil || m.Command != "CLEARCHAT" || len(m.Params) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestParseErrors(t *testing.T) {
	for _, l := range []string{"", "\r\n", "@a=b", ":prefixonly"} {
		if _, err := Parse(l); err == nil {
			t.Errorf("expected error for %q", l)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	m := &Message{Command: "PRIVMSG", Params: []string{"#chan", "hi there"}}
	if got := m.String(); got != "PRIVMSG #chan :hi there" {
		t.Fatal(got)
	}
	m2, _ := Parse(m.String())
	if !reflect.DeepEqual(m, m2) {
		t.Fatalf("%+v != %+v", m, m2)
	}
	tagged := &Message{Tags: map[string]string{"k": "a b;c"}, Command: "X"}
	p, _ := Parse(tagged.String())
	if p.Tags["k"] != "a b;c" {
		t.Fatalf("%+v", p.Tags)
	}
}

func FuzzParse(f *testing.F) {
	f.Add("@a=b :n!u@h PRIVMSG #c :hi")
	f.Fuzz(func(t *testing.T, s string) { _, _ = Parse(s) })
}
