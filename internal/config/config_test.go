package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaultsAndNormalization(t *testing.T) {
	c, err := Load(write(t, `
[chatnets.twitch]
nick = "MyNick"
autoconnect = true
channels = ["Foo", "#bar"]
`))
	if err != nil {
		t.Fatal(err)
	}
	n := c.Chatnets["twitch"]
	if n.Nick != "mynick" || n.Address != DefaultAddress || !n.UseTLS() || !n.Autoconnect {
		t.Fatalf("%+v", n)
	}
	if strings.Join(n.Channels, ",") != "#foo,#bar" {
		t.Fatal(n.Channels)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil || len(c.Chatnets) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(write(t, "[chatnets.x]\naddress = \"a:1\"\n")); err == nil {
		t.Fatal("expected nick error")
	}
	if _, err := Load(write(t, "[chatnets.x]\nnick = \"a\"\nbogus = 1\n")); err == nil {
		t.Fatal("expected unknown key error")
	}
}

func TestResolveToken(t *testing.T) {
	t.Setenv("MY_TOK", "abc")
	if got := (Chatnet{TokenEnv: "MY_TOK"}).ResolveToken(); got != "oauth:abc" {
		t.Fatal(got)
	}
	if got := (Chatnet{Token: "oauth:z", TokenEnv: "MY_TOK"}).ResolveToken(); got != "oauth:z" {
		t.Fatal(got)
	}
}
