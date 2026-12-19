package core

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/irc"
)

func feed(t *testing.T, h func(*irc.Message), lines ...string) {
	t.Helper()
	for _, l := range lines {
		m, err := irc.Parse(l)
		if err != nil {
			t.Fatal(err)
		}
		h(m)
	}
}

func TestNicksFollowNamesJoinPartAndChat(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Channels: []string{"#a"}}}}, Options{})
	ch := WindowID{"twitch", "#a"}
	h := c.handler("twitch", "me")

	feed(t, h,
		":me.tmi.twitch.tv 353 me = #a :me zoe bob",
		":me.tmi.twitch.tv 366 me #a :End of /NAMES list",
		":amy!amy@amy.tmi.twitch.tv JOIN #a",
		":bob!bob@bob.tmi.twitch.tv PART #a",
		"@display-name=Zoe;color=#fff :zoe!zoe@zoe.tmi.twitch.tv PRIVMSG #a :hi",
		"@display-name=Newbie :newbie!newbie@newbie.tmi.twitch.tv PRIVMSG #a :hello",
	)
	if got, want := c.Nicks(ch), []string{"amy", "me", "Newbie", "Zoe"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nicks = %v, want %v", got, want)
	}

	feed(t, h, ":tmi.twitch.tv 001 me :Welcome")
	if got := c.Nicks(ch); len(got) != 0 {
		t.Fatalf("nicks after reconnect = %v", got)
	}
}

func TestMembersCarryChatColors(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Channels: []string{"#a"}}}}, Options{})
	h := c.handler("twitch", "me")
	feed(t, h,
		":me.tmi.twitch.tv 353 me = #a :quiet",
		"@display-name=Zoe;color=#FF0000 :zoe!zoe@zoe.tmi.twitch.tv PRIVMSG #a :hi",
	)
	want := []Member{{"quiet", ""}, {"Zoe", "#FF0000"}}
	if got := c.Members(WindowID{"twitch", "#a"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("members = %v, want %v", got, want)
	}
}

func TestJoinAndPartPersistChannels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := &config.Config{Path: path, Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Channels: []string{"#a"}}}}
	c := New(cfg, Options{})
	id := WindowID{"twitch", StatusWindow}
	ctx := context.Background()

	channels := func() []string {
		saved, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return saved.Chatnets["twitch"].Channels
	}
	if err := c.Exec(ctx, id, "/join b"); err != nil {
		t.Fatal(err)
	}
	if got, want := channels(), []string{"#a", "#b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after join: %v, want %v", got, want)
	}
	if err := c.Exec(ctx, id, "/part #a"); err != nil {
		t.Fatal(err)
	}
	if got, want := channels(), []string{"#b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after part: %v, want %v", got, want)
	}
}
