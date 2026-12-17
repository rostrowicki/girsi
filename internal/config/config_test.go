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
	if _, err := Load(write(t, "[chatnets.x]\nnick = \"a\"\nbogus = 1\n")); err == nil {
		t.Fatal("expected unknown key error")
	}
}

func TestEnsureFileSetSaveRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.toml")
	created, err := EnsureFile(p)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	if again, _ := EnsureFile(p); again {
		t.Fatal("must not recreate an existing file")
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Chatnets["twitch"].Nick != "" || !c.Chatnets["twitch"].Autoconnect {
		t.Fatalf("%+v", c.Chatnets["twitch"])
	}
	for k, v := range map[string]string{"twitch.nick": "Me", "twitch.token": "oauth:sekret", "twitch.channels": "A, #b", "log_dir": "C:/l"} {
		if err := c.Set(k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	n := c2.Chatnets["twitch"]
	if n.Nick != "me" || n.ResolveToken() != "oauth:sekret" || strings.Join(n.Channels, ",") != "#a,#b" || c2.LogDir != "C:/l" {
		t.Fatalf("%+v", c2)
	}
	if strings.Contains(strings.Join(c2.Describe(), "\n"), "sekret") {
		t.Fatal("Describe leaked the token")
	}
	for _, bad := range [][2]string{{"nope.nick", "x"}, {"twitch.bogus", "x"}, {"twitch.nick", "a b"}, {"twitch.tls", "maybe"}, {"twitch.token", "a b"}} {
		if err := c2.Set(bad[0], bad[1]); err == nil {
			t.Fatalf("Set(%v) should fail", bad)
		}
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
