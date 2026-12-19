package core

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rostrowicki/girsi/internal/config"
)

func TestModeratorActionsMarkLinesDeleted(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Channels: []string{"#a"}}}}, Options{})
	ch := WindowID{"twitch", "#a"}
	h := c.handler("twitch", "me")
	feed(t, h,
		"@display-name=Troll;id=m1 :troll!troll@troll.tmi.twitch.tv PRIVMSG #a :spam",
		"@display-name=Pal;id=m2 :pal!pal@pal.tmi.twitch.tv PRIVMSG #a :hello",
		"@display-name=Pal;id=m3 :pal!pal@pal.tmi.twitch.tv PRIVMSG #a :world",
		"@login=pal;target-msg-id=m2 :tmi.twitch.tv CLEARMSG #a :hello",
		"@room-id=1;target-user-id=9 :tmi.twitch.tv CLEARCHAT #a :troll",
	)
	deleted := map[string]bool{}
	for _, l := range c.Lines(ch) {
		if l.Kind == LineChat {
			deleted[l.ID] = l.Deleted
		}
	}
	if want := map[string]bool{"m1": true, "m2": true, "m3": false}; !reflect.DeepEqual(deleted, want) {
		t.Fatalf("deleted = %v, want %v", deleted, want)
	}
}

func TestRoleFollowsUserState(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Channels: []string{"#a", "#me"}}}}, Options{})
	h := c.handler("twitch", "me")
	feed(t, h,
		"@badges=moderator/1,subscriber/3;mod=1 :tmi.twitch.tv USERSTATE #a",
		"@badges=broadcaster/1;mod=0 :tmi.twitch.tv USERSTATE #me",
	)
	if r := c.Role(WindowID{"twitch", "#a"}); r != RoleMod {
		t.Fatalf("#a role = %q", r)
	}
	if r := c.Role(WindowID{"twitch", "#me"}); r != RoleBroadcaster {
		t.Fatalf("#me role = %q", r)
	}
	feed(t, h, "@badges=subscriber/3;mod=0 :tmi.twitch.tv USERSTATE #a")
	if r := c.Role(WindowID{"twitch", "#a"}); r != RoleNone {
		t.Fatalf("after unmod role = %q", r)
	}
	feed(t, h, ":tmi.twitch.tv 001 me :Welcome")
	if r := c.Role(WindowID{"twitch", "#me"}); r != RoleNone {
		t.Fatalf("role after reconnect = %q", r)
	}
}

func TestIgnoreHidesChatAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := &config.Config{Path: path, Chatnets: map[string]config.Chatnet{"twitch": {Nick: "me", Channels: []string{"#a"}}}}
	c := New(cfg, Options{})
	ch := WindowID{"twitch", "#a"}
	if err := c.exec(nil, ch, "/ignore @Troll"); err != nil {
		t.Fatal(err)
	}
	h := c.handler("twitch", "me")
	feed(t, h,
		"@display-name=Troll :troll!troll@troll.tmi.twitch.tv PRIVMSG #a :spam",
		"@display-name=Pal :pal!pal@pal.tmi.twitch.tv PRIVMSG #a :hi",
	)
	var chats []string
	for _, l := range c.Lines(ch) {
		if l.Kind == LineChat {
			chats = append(chats, l.Nick)
		}
	}
	if !reflect.DeepEqual(chats, []string{"Pal"}) {
		t.Fatalf("chat lines from %v", chats)
	}
	reloaded, err := config.Load(path)
	if err != nil || !reflect.DeepEqual(reloaded.Chatnets["twitch"].Ignore, []string{"troll"}) {
		t.Fatalf("saved ignore = %v, %v", reloaded.Chatnets["twitch"].Ignore, err)
	}
	if err := c.exec(nil, ch, "/unignore troll"); err != nil || len(c.Ignored("twitch")) != 0 {
		t.Fatalf("unignore: %v %v", err, c.Ignored("twitch"))
	}
}
